package hub

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// Audit event names for the hub promotion flow (#105, SEC-12).
// Only action names, node IDs, and changed field names are recorded — never tokens.
const (
	EventHubPromoteRequested = "hub_promote_requested"
	EventHubPromoteApproved  = "hub_promote_approved"
	EventHubPromoteCancelled = "hub_promote_cancelled"
	EventHubPromoteFailed    = "hub_promote_failed"
	EventHubDemoted          = "hub_demoted"
)

// MaxPromotionTTL is the maximum lifetime of a pending promotion request (#105).
const MaxPromotionTTL = 6 * time.Hour

// Promotion targets for an approved candidate (#105, 0104 T3/T4).
const (
	PromoteTargetRedundant = "hub-redundant"
	PromoteTargetActive    = "hub"
)

var (
	ErrPromotionBusy         = errors.New("another promotion request is already pending in this group")
	ErrPromotionNotFound     = errors.New("no matching pending promotion request")
	ErrPromotionBadInput     = errors.New("invalid promotion request")
	ErrPromotionTokenInvalid = errors.New("invalid or expired promotion token")
	ErrPromotionRateLimited  = errors.New("too many failed promotion token attempts")
	ErrDemoteRefused         = errors.New("cannot demote node")
	// ErrPromotionUnavailable answers every promotion action while no role
	// transition is wired (PromoteHooks.ApplyRole is nil).
	ErrPromotionUnavailable = errors.New("promotion and demotion of hubs are not available yet")
)

// NewPromotionToken generates a 192-bit single-use promotion token and its
// lower-case hex SHA-256 digest (#105, SEC-6).
func NewPromotionToken() (raw string, hashHex string, err error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", fmt.Errorf("promotion token: %w", err)
	}
	raw = base64.RawURLEncoding.EncodeToString(b[:])
	sum := sha256.Sum256([]byte(raw))
	return raw, hex.EncodeToString(sum[:]), nil
}

// HashPromotionToken returns the lower-case hex SHA-256 digest of a raw token.
func HashPromotionToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// PendingPromotion records the single active promotion request in the group (#105, ENG-6).
type PendingPromotion struct {
	AgentID     string    `json:"agent_id"`
	AgentName   string    `json:"agent_name"`
	TokenHash   string    `json:"-"` // never exposed in API responses or logs (SEC-6)
	RequestedAt time.Time `json:"requested_at"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// PendingPromotionView is the public view of a pending promotion request.
type PendingPromotionView struct {
	AgentID       string    `json:"agent_id"`
	AgentName     string    `json:"agent_name"`
	RequestedAt   time.Time `json:"requested_at"`
	ExpiresAt     time.Time `json:"expires_at"`
	Autonomous    bool      `json:"autonomous"`
	RequiresToken bool      `json:"requires_token"`
}

// PromotionStatus is returned by GET /api/redundancy/promote.
type PromotionStatus struct {
	Pending         *PendingPromotionView `json:"pending,omitempty"`
	AutonomousNodes map[string]bool       `json:"autonomous_nodes"`
}

// PromoteApproveRequest is the payload for POST /api/redundancy/promote/approve.
type PromoteApproveRequest struct {
	AgentID      string `json:"agent_id"`
	Token        string `json:"token,omitempty"`
	Target       string `json:"target"`                  // "hub-redundant" or "hub"
	TransferData *bool  `json:"transfer_data,omitempty"` // default true when target == "hub"
	OldHubRole   string `json:"old_hub_role,omitempty"`  // "hub-redundant" (default) or "agent" when target == "hub"
	ConfirmName  string `json:"confirm_name"`            // UX-7: typed node name
}

// PromoteResult is returned after a successful promotion approval.
type PromoteResult struct {
	AgentID      string        `json:"agent_id"`
	Target       noderole.Role `json:"target"`
	TransferData bool          `json:"transfer_data,omitempty"`
	OldHubRole   string        `json:"old_hub_role,omitempty"`
	Transition   string        `json:"transition"`
}

// DemoteRequest is the payload for POST /api/redundancy/demote.
type DemoteRequest struct {
	AgentID     string `json:"agent_id"`
	ConfirmName string `json:"confirm_name"` // UX-7: typed node name
}

// DemoteResult is returned after a successful demotion.
type DemoteResult struct {
	AgentID    string        `json:"agent_id"`
	Role       noderole.Role `json:"role"`
	Transition string        `json:"transition"`
}

// PromoteHooks integrates the promotion flow with the node registry, auth rate
// limiter, and role transition executor.
type PromoteHooks struct {
	Now        func() time.Time
	DB         *storage.HubDB
	Auth       *auth.Service
	LookupNode func(agentID string) (name string, role noderole.Role, online bool, ok bool)
	CountHubs  func() int
	ApplyRole  func(ctx context.Context, agentID string, target noderole.Role, transferData bool, oldHubRole string) error
	Audit      func(ctx context.Context, actor, event, target, detail string)
}

// PromoteManager coordinates node promotion requests, constant-time token
// verification, autonomous opt-in facts, and demotions (#105).
// Pending requests are stored in the shared hub database when DB is set (NODE-6).
type PromoteManager struct {
	mu         sync.Mutex
	hooks      PromoteHooks
	pending    *PendingPromotion
	autonomous map[string]bool
	localFail  map[string][]time.Time // fallback limiter when Auth is nil in unit tests
}

// NewPromoteManager constructs a PromoteManager with the given hooks.
func NewPromoteManager(hooks PromoteHooks) *PromoteManager {
	if hooks.Now == nil {
		hooks.Now = time.Now
	}
	return &PromoteManager{
		hooks:      hooks,
		autonomous: make(map[string]bool),
		localFail:  make(map[string][]time.Time),
	}
}

// Available reports whether a promotion or demotion can actually be applied.
func (m *PromoteManager) Available() bool {
	return m.hooks.ApplyRole != nil
}

func (m *PromoteManager) now() time.Time {
	return m.hooks.Now()
}

func (m *PromoteManager) loadPendingLocked(ctx context.Context) *PendingPromotion {
	if m.hooks.DB == nil || m.hooks.DB.Read == nil {
		return m.pending
	}
	var p PendingPromotion
	var reqAt, expAt string
	err := m.hooks.DB.Read.QueryRowContext(ctx,
		`SELECT agent_id, agent_name, token_hash, requested_at, expires_at FROM promotion_requests WHERE id = 1`,
	).Scan(&p.AgentID, &p.AgentName, &p.TokenHash, &reqAt, &expAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			m.pending = nil
		}
		return m.pending
	}
	if t, err := time.Parse(time.RFC3339Nano, reqAt); err == nil {
		p.RequestedAt = t
	}
	if t, err := time.Parse(time.RFC3339Nano, expAt); err == nil {
		p.ExpiresAt = t
	}
	m.pending = &p
	return m.pending
}

func (m *PromoteManager) savePendingLocked(ctx context.Context, p PendingPromotion) error {
	if m.hooks.DB == nil || m.hooks.DB.Write == nil {
		m.pending = &p
		return nil
	}
	tx, err := m.hooks.DB.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO promotion_requests (id, agent_id, agent_name, token_hash, requested_at, expires_at)
		VALUES (1, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			agent_id = excluded.agent_id,
			agent_name = excluded.agent_name,
			token_hash = excluded.token_hash,
			requested_at = excluded.requested_at,
			expires_at = excluded.expires_at
	`, p.AgentID, p.AgentName, p.TokenHash, p.RequestedAt.UTC().Format(time.RFC3339Nano), p.ExpiresAt.UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: m.now().UTC()}, "promotion_requests", map[string]any{"id": 1}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	m.pending = &p
	return nil
}

func (m *PromoteManager) clearPendingLocked(ctx context.Context) error {
	m.pending = nil
	if m.hooks.DB == nil || m.hooks.DB.Write == nil {
		return nil
	}
	tx, err := m.hooks.DB.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM promotion_requests WHERE id = 1`); err != nil {
		return err
	}
	if err := storage.RecordRowDelete(ctx, tx, storage.RecordOptions{Now: m.now().UTC()}, "promotion_requests", map[string]any{"id": 1}); err != nil {
		return err
	}
	return tx.Commit()
}

func (m *PromoteManager) expireLocked(ctx context.Context, now time.Time) {
	p := m.loadPendingLocked(ctx)
	if p != nil && !now.Before(p.ExpiresAt) {
		_ = m.clearPendingLocked(ctx)
	}
}

// NoteAutonomous records the node-reported accept_promotion_autonomously fact
// from Heartbeat (NODE-3, SEC-2). The hub never writes this setting.
func (m *PromoteManager) NoteAutonomous(agentID string, autonomous bool) {
	if agentID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if autonomous {
		m.autonomous[agentID] = true
	} else {
		delete(m.autonomous, agentID)
	}
}

// IsAutonomous reports whether the node last reported accept_promotion_autonomously.
func (m *PromoteManager) IsAutonomous(agentID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.autonomous[agentID]
}

// Request registers a candidate's pending promotion request (#105). Only one
// pending request is allowed per group (ENG-6).
func (m *PromoteManager) Request(ctx context.Context, agentID, agentName, tokenHash string, expiresAt time.Time) (PendingPromotion, error) {
	if !m.Available() {
		return PendingPromotion{}, ErrPromotionUnavailable
	}
	if agentID == "" || !isValidSHA256Hex(tokenHash) {
		return PendingPromotion{}, fmt.Errorf("%w: agent_id and valid sha256 token_hash are required", ErrPromotionBadInput)
	}
	now := m.now()
	if expiresAt.IsZero() {
		expiresAt = now.Add(MaxPromotionTTL)
	}
	if !expiresAt.After(now) {
		return PendingPromotion{}, fmt.Errorf("%w: expiry must be in the future", ErrPromotionBadInput)
	}
	if maxExp := now.Add(MaxPromotionTTL); expiresAt.After(maxExp) {
		expiresAt = maxExp
	}

	m.mu.Lock()
	m.expireLocked(ctx, now)
	if m.pending != nil && m.pending.AgentID != agentID {
		m.mu.Unlock()
		return PendingPromotion{}, ErrPromotionBusy
	}
	if agentName == "" && m.hooks.LookupNode != nil {
		if name, _, _, ok := m.hooks.LookupNode(agentID); ok {
			agentName = name
		}
	}
	if agentName == "" {
		agentName = agentID
	}
	p := PendingPromotion{
		AgentID:     agentID,
		AgentName:   agentName,
		TokenHash:   strings.ToLower(tokenHash),
		RequestedAt: now,
		ExpiresAt:   expiresAt,
	}
	if err := m.savePendingLocked(ctx, p); err != nil {
		m.mu.Unlock()
		return PendingPromotion{}, err
	}
	m.mu.Unlock()

	m.recordAudit(ctx, agentID, EventHubPromoteRequested, agentID, "fields: agent_id, expires_at")
	return p, nil
}

// CancelByAgent cancels a pending promotion request initiated by the agent itself.
func (m *PromoteManager) CancelByAgent(ctx context.Context, agentID string) bool {
	m.mu.Lock()
	m.expireLocked(ctx, m.now())
	if m.pending == nil || m.pending.AgentID != agentID {
		m.mu.Unlock()
		return false
	}
	_ = m.clearPendingLocked(ctx)
	m.mu.Unlock()
	m.recordAudit(ctx, agentID, EventHubPromoteCancelled, agentID, "fields: agent_id, by_candidate")
	return true
}

// Status returns the current pending request (if any) without exposing the token hash.
func (m *PromoteManager) Status() PromotionStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expireLocked(context.Background(), m.now())
	autoCopy := make(map[string]bool, len(m.autonomous))
	for k, v := range m.autonomous {
		autoCopy[k] = v
	}
	var view *PendingPromotionView
	if m.pending != nil {
		auto := m.autonomous[m.pending.AgentID]
		view = &PendingPromotionView{
			AgentID:       m.pending.AgentID,
			AgentName:     m.pending.AgentName,
			RequestedAt:   m.pending.RequestedAt,
			ExpiresAt:     m.pending.ExpiresAt,
			Autonomous:    auto,
			RequiresToken: !auto,
		}
	}
	return PromotionStatus{
		Pending:         view,
		AutonomousNodes: autoCopy,
	}
}

func (m *PromoteManager) beginAttempt(actor, remoteAddr string) (*auth.Attempt, string, bool) {
	if m.hooks.Auth != nil {
		key := "promote:" + actor
		if remoteAddr != "" {
			key += "|" + remoteAddr
		}
		att, ok := m.hooks.Auth.BeginAttempt(key)
		return att, key, ok
	}
	// Fallback bounded check for unit tests without auth.Service.
	const limit = 10
	const window = 15 * time.Minute
	key := actor + "|" + remoteAddr
	now := m.now()
	kept := m.localFail[key][:0]
	for _, ts := range m.localFail[key] {
		if now.Sub(ts) <= window {
			kept = append(kept, ts)
		}
	}
	m.localFail[key] = kept
	return nil, key, len(kept) < limit
}

// Approve validates confirmation, token (unless autonomous), executes the chosen
// promotion transition (T3 or T4), and audits the outcome (#105).
func (m *PromoteManager) Approve(ctx context.Context, actor, remoteAddr string, req PromoteApproveRequest) (PromoteResult, error) {
	if !m.Available() {
		return PromoteResult{}, ErrPromotionUnavailable
	}
	if req.AgentID == "" {
		return PromoteResult{}, fmt.Errorf("%w: agent_id is required", ErrPromotionBadInput)
	}
	var targetRole noderole.Role
	var transition string
	switch req.Target {
	case PromoteTargetRedundant:
		targetRole = noderole.RoleHubRedundant
		transition = string(noderole.T3)
	case PromoteTargetActive:
		targetRole = noderole.RoleHub
		transition = string(noderole.T4)
	default:
		return PromoteResult{}, fmt.Errorf("%w: target must be %q or %q", ErrPromotionBadInput, PromoteTargetRedundant, PromoteTargetActive)
	}

	transferData := true
	if req.TransferData != nil {
		transferData = *req.TransferData
	}
	oldHubRole := req.OldHubRole
	if targetRole == noderole.RoleHub {
		if oldHubRole == "" {
			oldHubRole = OldHubRoleRedundant
		}
		if oldHubRole != OldHubRoleRedundant && oldHubRole != OldHubRoleAgent {
			return PromoteResult{}, fmt.Errorf("%w: old_hub_role must be %q or %q", ErrPromotionBadInput, OldHubRoleRedundant, OldHubRoleAgent)
		}
	}

	nodeName := req.AgentID
	if m.hooks.LookupNode != nil {
		name, role, _, ok := m.hooks.LookupNode(req.AgentID)
		if !ok {
			return PromoteResult{}, fmt.Errorf("%w: unknown node %s", ErrPromotionBadInput, req.AgentID)
		}
		if role != "" && role != noderole.RoleAgent {
			return PromoteResult{}, fmt.Errorf("%w: node %s has role %s", ErrPromotionBadInput, req.AgentID, role)
		}
		if name != "" {
			nodeName = name
		}
	}
	if strings.TrimSpace(req.ConfirmName) != nodeName {
		return PromoteResult{}, fmt.Errorf("%w: confirm_name must match node name %q", ErrPromotionBadInput, nodeName)
	}

	m.mu.Lock()
	m.expireLocked(ctx, m.now())
	autonomous := m.autonomous[req.AgentID]
	pending := m.pending

	if !autonomous {
		att, key, ok := m.beginAttempt(actor, remoteAddr)
		if !ok {
			m.mu.Unlock()
			m.recordAudit(ctx, actor, EventHubPromoteFailed, req.AgentID, "reason: rate_limited")
			return PromoteResult{}, ErrPromotionRateLimited
		}
		if pending == nil || pending.AgentID != req.AgentID || req.Token == "" {
			if att != nil {
				att.Failed()
			} else {
				m.localFail[key] = append(m.localFail[key], m.now())
			}
			m.mu.Unlock()
			m.recordAudit(ctx, actor, EventHubPromoteFailed, req.AgentID, "reason: missing_or_expired_request")
			return PromoteResult{}, ErrPromotionTokenInvalid
		}
		gotHash := HashPromotionToken(req.Token)
		if subtle.ConstantTimeCompare([]byte(gotHash), []byte(pending.TokenHash)) != 1 {
			if att != nil {
				att.Failed()
			} else {
				m.localFail[key] = append(m.localFail[key], m.now())
			}
			m.mu.Unlock()
			m.recordAudit(ctx, actor, EventHubPromoteFailed, req.AgentID, "reason: invalid_token")
			return PromoteResult{}, ErrPromotionTokenInvalid
		}
		if att != nil {
			att.Succeeded()
		} else {
			delete(m.localFail, key)
		}
	}

	// Single-use: consume the pending request immediately.
	if m.pending != nil && m.pending.AgentID == req.AgentID {
		_ = m.clearPendingLocked(ctx)
	}
	m.mu.Unlock()

	if err := m.hooks.ApplyRole(ctx, req.AgentID, targetRole, transferData, oldHubRole); err != nil {
		m.recordAudit(ctx, actor, EventHubPromoteFailed, req.AgentID, "fields: target, apply_error")
		return PromoteResult{}, err
	}

	m.recordAudit(ctx, actor, EventHubPromoteApproved, req.AgentID, fmt.Sprintf("fields: target=%s, transition=%s, autonomous=%t", targetRole, transition, autonomous))
	return PromoteResult{
		AgentID:      req.AgentID,
		Target:       targetRole,
		TransferData: transferData,
		OldHubRole:   oldHubRole,
		Transition:   transition,
	}, nil
}

// Cancel cancels a pending promotion request from the hub side (#105).
func (m *PromoteManager) Cancel(ctx context.Context, actor, agentID string) error {
	if !m.Available() {
		return ErrPromotionUnavailable
	}
	m.mu.Lock()
	m.expireLocked(ctx, m.now())
	if m.pending == nil || (agentID != "" && m.pending.AgentID != agentID) {
		m.mu.Unlock()
		return ErrPromotionNotFound
	}
	target := m.pending.AgentID
	_ = m.clearPendingLocked(ctx)
	m.mu.Unlock()
	m.recordAudit(ctx, actor, EventHubPromoteCancelled, target, "fields: agent_id, by_admin")
	return nil
}

// Demote demotes a redundant hub (T8) or active hub (T6) back to a plain agent (#105).
func (m *PromoteManager) Demote(ctx context.Context, actor string, req DemoteRequest) (DemoteResult, error) {
	if !m.Available() {
		return DemoteResult{}, ErrPromotionUnavailable
	}
	if req.AgentID == "" {
		return DemoteResult{}, fmt.Errorf("%w: agent_id is required", ErrPromotionBadInput)
	}
	nodeName := req.AgentID
	curRole := noderole.RoleHubRedundant
	if m.hooks.LookupNode != nil {
		name, role, _, ok := m.hooks.LookupNode(req.AgentID)
		if !ok {
			return DemoteResult{}, fmt.Errorf("%w: unknown node %s", ErrPromotionBadInput, req.AgentID)
		}
		if name != "" {
			nodeName = name
		}
		curRole = role
	}
	if strings.TrimSpace(req.ConfirmName) != nodeName {
		return DemoteResult{}, fmt.Errorf("%w: confirm_name must match node name %q", ErrPromotionBadInput, nodeName)
	}
	if curRole == noderole.RoleAgent {
		return DemoteResult{}, fmt.Errorf("%w: node is already an agent", ErrDemoteRefused)
	}
	transition := string(noderole.T8)
	if curRole == noderole.RoleHub {
		transition = string(noderole.T6)
		if m.hooks.CountHubs != nil && m.hooks.CountHubs() <= 1 {
			return DemoteResult{}, fmt.Errorf("%w: cannot demote the last active hub", ErrDemoteRefused)
		}
	}
	if err := m.hooks.ApplyRole(ctx, req.AgentID, noderole.RoleAgent, false, ""); err != nil {
		return DemoteResult{}, err
	}
	m.recordAudit(ctx, actor, EventHubDemoted, req.AgentID, fmt.Sprintf("fields: from=%s, transition=%s", curRole, transition))
	return DemoteResult{
		AgentID:    req.AgentID,
		Role:       noderole.RoleAgent,
		Transition: transition,
	}, nil
}

func (m *PromoteManager) recordAudit(ctx context.Context, actor, event, target, detail string) {
	if m.hooks.Audit != nil {
		m.hooks.Audit(ctx, actor, event, target, detail)
	}
}

func isValidSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

func promoteStatusHandler(m *PromoteManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m == nil {
			writeJSONError(w, http.StatusNotFound, "promotion is not available")
			return
		}
		if !m.Available() {
			writeJSONError(w, http.StatusNotImplemented, ErrPromotionUnavailable.Error())
			return
		}
		writeJSONBody(w, http.StatusOK, m.Status())
	}
}

func promoteApproveHandler(m *PromoteManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m == nil {
			writeJSONError(w, http.StatusNotFound, "promotion is not available")
			return
		}
		var req PromoteApproveRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		user, _ := auth.UserFrom(r.Context())
		res, err := m.Approve(r.Context(), user.Username, r.RemoteAddr, req)
		switch {
		case err == nil:
			writeJSONBody(w, http.StatusOK, res)
		case errors.Is(err, ErrPromotionRateLimited):
			writeJSONError(w, http.StatusTooManyRequests, err.Error())
		case errors.Is(err, ErrPromotionTokenInvalid):
			writeJSONError(w, http.StatusUnauthorized, err.Error())
		case errors.Is(err, ErrPromotionBadInput):
			writeJSONError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, ErrPromotionUnavailable):
			writeJSONError(w, http.StatusNotImplemented, err.Error())
		default:
			writeJSONError(w, http.StatusInternalServerError, "cannot approve promotion")
		}
	}
}

func promoteCancelHandler(m *PromoteManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m == nil {
			writeJSONError(w, http.StatusNotFound, "promotion is not available")
			return
		}
		var req struct {
			AgentID string `json:"agent_id"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		user, _ := auth.UserFrom(r.Context())
		err := m.Cancel(r.Context(), user.Username, req.AgentID)
		switch {
		case err == nil:
			writeJSONBody(w, http.StatusOK, map[string]string{"status": "cancelled"})
		case errors.Is(err, ErrPromotionNotFound):
			writeJSONError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, ErrPromotionUnavailable):
			writeJSONError(w, http.StatusNotImplemented, err.Error())
		default:
			writeJSONError(w, http.StatusInternalServerError, "cannot cancel promotion")
		}
	}
}

func promoteDemoteHandler(m *PromoteManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m == nil {
			writeJSONError(w, http.StatusNotFound, "demotion is not available")
			return
		}
		var req DemoteRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		user, _ := auth.UserFrom(r.Context())
		res, err := m.Demote(r.Context(), user.Username, req)
		switch {
		case err == nil:
			writeJSONBody(w, http.StatusOK, res)
		case errors.Is(err, ErrPromotionBadInput):
			writeJSONError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, ErrDemoteRefused):
			writeJSONError(w, http.StatusConflict, err.Error())
		case errors.Is(err, ErrPromotionUnavailable):
			writeJSONError(w, http.StatusNotImplemented, err.Error())
		default:
			writeJSONError(w, http.StatusInternalServerError, "cannot demote node")
		}
	}
}
