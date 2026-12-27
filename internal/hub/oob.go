package hub

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// Audit event names for out-of-band commands (#1151, SEC-12).
// Never record TOTP codes or chat text.
const (
	EventOOBAccountLinked   = "oob_account_linked"
	EventOOBAccountUnlinked = "oob_account_unlinked"
	EventOOBCommandAccepted = "oob_command_accepted"
	EventOOBCommandRefused  = "oob_command_refused"
)

const (
	oobLinkTTL         = 10 * time.Minute
	oobConfirmTTL      = 5 * time.Minute
	maxOOBSeenCommands = 4096
)

var (
	ErrOOBRateLimited   = errors.New("too many failed out-of-band attempts")
	ErrOOBUnauthorized  = errors.New("out-of-band command unauthorized")
	ErrOOBWrongTerm     = errors.New("wrong hub id or term")
	ErrOOBInvalidTOTP   = errors.New("invalid or replayed TOTP code")
	ErrOOBConfirmNeeded = errors.New("second TOTP confirmation required")
	// ErrOOBUnavailable answers everything while no transport, hub identity,
	// term or command execution is wired.
	ErrOOBUnavailable = errors.New("the out-of-band channel is not available yet")
)

type oobPendingLink struct {
	UserID   int64
	Username string
	CodeHash string
	Expires  time.Time
}

type oobPendingConfirm struct {
	Command   string
	HubID     string
	Term      uint64
	FirstStep int64
	Expires   time.Time
}

type oobLinkedAccount struct {
	UserID   int64
	Username string
	SenderID string
	LinkedAt time.Time
}

// OOBHooks connects OOBManager to auth, hub identity/term, and command execution.
type OOBHooks struct {
	Now     func() time.Time
	DB      *storage.HubDB
	Auth    *auth.Service
	HubID   func() string
	Term    func() uint64
	Execute func(ctx context.Context, actor, cmd, hubID string, term uint64) (string, error)
	Audit   func(ctx context.Context, actor, event, target, detail string)
}

// OOBResult is returned by HandleMessage for tests and transport adapters.
type OOBResult struct {
	Ignored       bool   `json:"ignored,omitempty"`
	Linked        bool   `json:"linked,omitempty"`
	Accepted      bool   `json:"accepted,omitempty"`
	NeedsConfirm  bool   `json:"needs_confirm,omitempty"`
	Reply         string `json:"reply,omitempty"`
	RefusalReason string `json:"refusal_reason,omitempty"`
}

// OOBManager handles Telegram out-of-band account linking, allowlisting,
// replay-protected TOTP verification, second confirmation, and audit (#1151).
// Linked accounts are stored in the replicated oob_links table when DB is set (NODE-6).
type OOBManager struct {
	mu              sync.Mutex
	hooks           OOBHooks
	pendingLinks    map[int64]*oobPendingLink
	bySender        map[string]*oobLinkedAccount
	byUser          map[int64]*oobLinkedAccount
	pendingConfirms map[string]*oobPendingConfirm
	seenCommands    map[string]time.Time
	unlinkedDropped atomic.Int64
	unknownCommands atomic.Int64
}

// NewOOBManager creates a new OOBManager.
func NewOOBManager(hooks OOBHooks) *OOBManager {
	if hooks.Now == nil {
		hooks.Now = time.Now
	}
	m := &OOBManager{
		hooks:           hooks,
		pendingLinks:    make(map[int64]*oobPendingLink),
		bySender:        make(map[string]*oobLinkedAccount),
		byUser:          make(map[int64]*oobLinkedAccount),
		pendingConfirms: make(map[string]*oobPendingConfirm),
		seenCommands:    make(map[string]time.Time),
	}
	if hooks.DB != nil && hooks.DB.Read != nil {
		if rows, err := hooks.DB.Read.Query(`SELECT user_id, username, sender_id, linked_at FROM oob_links`); err == nil {
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var acc oobLinkedAccount
				var linkedAt string
				if err := rows.Scan(&acc.UserID, &acc.Username, &acc.SenderID, &linkedAt); err == nil {
					if t, err := time.Parse(time.RFC3339Nano, linkedAt); err == nil {
						acc.LinkedAt = t
					}
					cp := acc
					m.byUser[cp.UserID] = &cp
					m.bySender[cp.SenderID] = &cp
				}
			}
		}
	}
	return m
}

func (m *OOBManager) now() time.Time { return m.hooks.Now() }

// Available reports whether commands can be checked and executed.
func (m *OOBManager) Available() bool {
	return m.hooks.HubID != nil && m.hooks.Term != nil && m.hooks.Execute != nil
}

func (m *OOBManager) UnlinkedDropped() int64 { return m.unlinkedDropped.Load() }
func (m *OOBManager) UnknownCommands() int64 { return m.unknownCommands.Load() }

// StartLink generates a one-time linking code for user (requires step-up at HTTP layer).
func (m *OOBManager) StartLink(user auth.User) (string, time.Time, error) {
	if !m.Available() {
		return "", time.Time{}, ErrOOBUnavailable
	}
	var b [10]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", time.Time{}, err
	}
	code := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:])
	sum := sha256.Sum256([]byte(code))
	exp := m.now().Add(oobLinkTTL)

	m.mu.Lock()
	m.pendingLinks[user.ID] = &oobPendingLink{
		UserID:   user.ID,
		Username: user.Username,
		CodeHash: hex.EncodeToString(sum[:]),
		Expires:  exp,
	}
	m.mu.Unlock()
	return code, exp, nil
}

// LinkStatus returns whether user has a linked Telegram sender ID.
func (m *OOBManager) LinkStatus(userID int64) (linked bool, senderID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if acc, ok := m.byUser[userID]; ok {
		return true, acc.SenderID
	}
	return false, ""
}

// Unlink removes a user's linked Telegram account and optionally revokes all
// sessions (lost-phone recovery, #1151).
func (m *OOBManager) Unlink(ctx context.Context, user auth.User, revokeSessions bool) error {
	m.mu.Lock()
	acc, ok := m.byUser[user.ID]
	if ok {
		delete(m.byUser, user.ID)
		delete(m.bySender, acc.SenderID)
		delete(m.pendingConfirms, acc.SenderID)
	}
	delete(m.pendingLinks, user.ID)
	m.mu.Unlock()

	if ok && m.hooks.DB != nil && m.hooks.DB.Write != nil {
		if tx, err := m.hooks.DB.Write.BeginTx(ctx, nil); err == nil {
			if _, err := tx.ExecContext(ctx, `DELETE FROM oob_links WHERE user_id = ?`, user.ID); err == nil {
				_ = storage.RecordRowDelete(ctx, tx, storage.RecordOptions{Now: m.now().UTC()}, "oob_links", map[string]any{"user_id": user.ID})
				_ = tx.Commit()
			} else {
				_ = tx.Rollback()
			}
		}
	}

	if revokeSessions && m.hooks.Auth != nil {
		if err := m.hooks.Auth.RevokeAllUserSessions(ctx, user.ID); err != nil {
			return err
		}
	}
	if ok {
		m.recordAudit(ctx, user.Username, EventOOBAccountUnlinked, user.Username, fmt.Sprintf("fields: revoke_sessions=%t", revokeSessions))
	}
	return nil
}

// HandleMessage processes an incoming Telegram message with verified numeric senderID.
func (m *OOBManager) HandleMessage(ctx context.Context, senderID, text string) OOBResult {
	if !m.Available() {
		return OOBResult{Ignored: true, RefusalReason: ErrOOBUnavailable.Error()}
	}
	senderID = strings.TrimSpace(senderID)
	if !isNumericSenderID(senderID) {
		m.unlinkedDropped.Add(1)
		return OOBResult{Ignored: true}
	}

	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		m.unlinkedDropped.Add(1)
		return OOBResult{Ignored: true}
	}

	// Check `/link <code>` from an unlinked or relinking user.
	if fields[0] == "/link" && len(fields) == 2 {
		if m.tryCompleteLink(ctx, senderID, fields[1]) {
			return OOBResult{Linked: true, Reply: "Account linked."}
		}
		m.unlinkedDropped.Add(1)
		return OOBResult{Ignored: true}
	}

	m.mu.Lock()
	acc := m.bySender[senderID]
	m.mu.Unlock()
	if acc == nil {
		// Unlinked sender: silent ignore and count only (SEC-1, SEC-12).
		m.unlinkedDropped.Add(1)
		return OOBResult{Ignored: true}
	}

	// Rate-limit per sender and per account using auth's bounded limiter.
	var att *auth.Attempt
	if m.hooks.Auth != nil {
		var ok bool
		att, ok = m.hooks.Auth.BeginAttempt("oob_sender:"+senderID, "oob_user:"+acc.Username)
		if !ok {
			m.recordAudit(ctx, acc.Username, EventOOBCommandRefused, acc.Username, "reason: rate_limited")
			return OOBResult{RefusalReason: ErrOOBRateLimited.Error()}
		}
	}

	cmd := strings.ToLower(fields[0])
	switch cmd {
	case "status", "ack", "override", "failback", "cancel-promotion", "fence":
	default:
		if att != nil {
			att.Failed()
		}
		m.unknownCommands.Add(1)
		m.recordAudit(ctx, acc.Username, EventOOBCommandRefused, acc.Username, "reason: unknown_command")
		return OOBResult{RefusalReason: "unknown command"}
	}

	if len(fields) < 4 {
		if att != nil {
			att.Failed()
		}
		m.recordAudit(ctx, acc.Username, EventOOBCommandRefused, cmd, "reason: syntax")
		return OOBResult{RefusalReason: "usage: <command> <hub_id> <term> <totp>"}
	}
	hubID := fields[1]
	term, err := strconv.ParseUint(fields[2], 10, 64)
	if err != nil {
		if att != nil {
			att.Failed()
		}
		m.recordAudit(ctx, acc.Username, EventOOBCommandRefused, cmd, "reason: invalid_term")
		return OOBResult{RefusalReason: ErrOOBWrongTerm.Error()}
	}
	totpCode := fields[3]

	// Permission check intersected with current user rights (SEC-5).
	if m.hooks.Auth != nil {
		if !m.hooks.Auth.UserActive(ctx, acc.Username) || !m.hooks.Auth.UserAllows(ctx, acc.Username, auth.PermHubFailover) {
			if att != nil {
				att.Failed()
			}
			m.recordAudit(ctx, acc.Username, EventOOBCommandRefused, cmd, "reason: missing_permission")
			return OOBResult{RefusalReason: ErrOOBUnauthorized.Error()}
		}
	}

	// Hub ID and term check.
	curHubID := m.hooks.HubID()
	curTerm := m.hooks.Term()
	if (curHubID != "" && hubID != curHubID) || term != curTerm {
		if att != nil {
			att.Failed()
		}
		m.recordAudit(ctx, acc.Username, EventOOBCommandRefused, cmd, "reason: wrong_hub_or_term")
		return OOBResult{RefusalReason: ErrOOBWrongTerm.Error()}
	}

	// Replay-protected TOTP check (recovery codes rejected).
	var step int64
	if m.hooks.Auth != nil {
		var ok bool
		var verr error
		step, ok, verr = m.hooks.Auth.VerifyTOTPOnly(ctx, acc.UserID, totpCode)
		if verr != nil || !ok {
			if att != nil {
				att.Failed()
			}
			m.recordAudit(ctx, acc.Username, EventOOBCommandRefused, cmd, "reason: invalid_totp")
			return OOBResult{RefusalReason: ErrOOBInvalidTOTP.Error()}
		}
	}

	// Prevent replaying the exact same command tuple.
	replayKey := fmt.Sprintf("%s|%s|%s|%d|%d", senderID, cmd, hubID, term, step)
	m.mu.Lock()
	if _, seen := m.seenCommands[replayKey]; seen {
		m.mu.Unlock()
		if att != nil {
			att.Failed()
		}
		m.recordAudit(ctx, acc.Username, EventOOBCommandRefused, cmd, "reason: replayed_command")
		return OOBResult{RefusalReason: ErrOOBInvalidTOTP.Error()}
	}
	if len(m.seenCommands) >= maxOOBSeenCommands {
		clear(m.seenCommands)
	}
	m.seenCommands[replayKey] = m.now()

	// Active-hub-changing commands require a second confirmation with a new TOTP step (SEC-4).
	needsSecondStep := cmd == "override" || cmd == "failback" || cmd == "fence"
	if needsSecondStep {
		pc := m.pendingConfirms[senderID]
		now := m.now()
		if pc == nil || !now.Before(pc.Expires) || pc.Command != cmd || pc.HubID != hubID || pc.Term != term || step <= pc.FirstStep {
			m.pendingConfirms[senderID] = &oobPendingConfirm{
				Command:   cmd,
				HubID:     hubID,
				Term:      term,
				FirstStep: step,
				Expires:   now.Add(oobConfirmTTL),
			}
			m.mu.Unlock()
			if att != nil {
				att.Succeeded()
			}
			return OOBResult{
				NeedsConfirm: true,
				Reply:        "Confirmation required: repeat command with a new TOTP code.",
			}
		}
		delete(m.pendingConfirms, senderID)
	}
	m.mu.Unlock()

	if att != nil {
		att.Succeeded()
	}

	reply, execErr := m.hooks.Execute(ctx, acc.Username, cmd, hubID, term)
	if execErr != nil {
		m.recordAudit(ctx, acc.Username, EventOOBCommandRefused, cmd, "reason: execute_failed")
		return OOBResult{RefusalReason: execErr.Error()}
	}

	m.recordAudit(ctx, acc.Username, EventOOBCommandAccepted, cmd, fmt.Sprintf("fields: hub_id=%s, term=%d", hubID, term))
	return OOBResult{Accepted: true, Reply: reply}
}

func (m *OOBManager) tryCompleteLink(ctx context.Context, senderID, code string) bool {
	sum := sha256.Sum256([]byte(strings.TrimSpace(code)))
	gotHex := hex.EncodeToString(sum[:])
	now := m.now()

	m.mu.Lock()
	var matched *oobPendingLink
	for uid, pl := range m.pendingLinks {
		if !now.Before(pl.Expires) {
			delete(m.pendingLinks, uid)
			continue
		}
		if subtle.ConstantTimeCompare([]byte(gotHex), []byte(pl.CodeHash)) == 1 {
			matched = pl
			delete(m.pendingLinks, uid)
			break
		}
	}
	if matched == nil {
		m.mu.Unlock()
		return false
	}
	if old, ok := m.byUser[matched.UserID]; ok {
		delete(m.bySender, old.SenderID)
	}
	acc := &oobLinkedAccount{
		UserID:   matched.UserID,
		Username: matched.Username,
		SenderID: senderID,
		LinkedAt: now,
	}
	m.byUser[matched.UserID] = acc
	m.bySender[senderID] = acc
	m.mu.Unlock()

	if m.hooks.DB != nil && m.hooks.DB.Write != nil {
		if tx, err := m.hooks.DB.Write.BeginTx(ctx, nil); err == nil {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO oob_links (user_id, username, sender_id, linked_at)
				VALUES (?, ?, ?, ?)
				ON CONFLICT (user_id) DO UPDATE SET
					username = excluded.username,
					sender_id = excluded.sender_id,
					linked_at = excluded.linked_at
			`, acc.UserID, acc.Username, acc.SenderID, acc.LinkedAt.UTC().Format(time.RFC3339Nano)); err == nil {
				_ = storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now.UTC()}, "oob_links", map[string]any{"user_id": acc.UserID})
				_ = tx.Commit()
			} else {
				_ = tx.Rollback()
			}
		}
	}

	m.recordAudit(ctx, matched.Username, EventOOBAccountLinked, matched.Username, "fields: sender_linked")
	return true
}

func (m *OOBManager) recordAudit(ctx context.Context, actor, event, target, detail string) {
	if m.hooks.Audit != nil {
		m.hooks.Audit(ctx, actor, event, target, detail)
	}
}

func isNumericSenderID(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != "0"
}

func oobLinkStatusHandler(m *OOBManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m == nil {
			writeJSONError(w, http.StatusNotFound, "out-of-band linking is not available")
			return
		}
		if !m.Available() {
			writeJSONError(w, http.StatusNotImplemented, ErrOOBUnavailable.Error())
			return
		}
		user, _ := auth.UserFrom(r.Context())
		linked, senderID := m.LinkStatus(user.ID)
		writeJSONBody(w, http.StatusOK, map[string]any{
			"linked":    linked,
			"sender_id": senderID,
		})
	}
}

func oobLinkStartHandler(m *OOBManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m == nil {
			writeJSONError(w, http.StatusNotFound, "out-of-band linking is not available")
			return
		}
		if !m.Available() {
			writeJSONError(w, http.StatusNotImplemented, ErrOOBUnavailable.Error())
			return
		}
		user, _ := auth.UserFrom(r.Context())
		code, exp, err := m.StartLink(user)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "cannot start account linking")
			return
		}
		writeJSONBody(w, http.StatusOK, map[string]any{
			"code":       code,
			"expires_at": exp.UTC().Format(time.RFC3339),
		})
	}
}

func oobUnlinkHandler(m *OOBManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m == nil {
			writeJSONError(w, http.StatusNotFound, "out-of-band linking is not available")
			return
		}
		if !m.Available() {
			writeJSONError(w, http.StatusNotImplemented, ErrOOBUnavailable.Error())
			return
		}
		var req struct {
			RevokeSessions bool `json:"revoke_sessions"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req)
		user, _ := auth.UserFrom(r.Context())
		if err := m.Unlink(r.Context(), user, req.RevokeSessions); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "cannot unlink account")
			return
		}
		writeJSONBody(w, http.StatusOK, map[string]string{"status": "unlinked"})
	}
}
