package hub

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/nodessh"
)

// terminal.go is the browser side of the SSH terminal (docs/node-access.md,
// "Revision of 2026-12-02"): the one-time ticket, the WebSocket that carries
// the terminal bytes, the registry of live sessions with their limits, and
// the audit. The key and the SSH client are in internal/nodessh, the tunnel to
// the node in tunnel.go.

// terminalLimits are the limits of the terminal (docs/node-access.md,
// "Controls"). They are fields of the service, not constants, so that a test
// need not wait or open many.
type terminalLimits struct {
	Idle        time.Duration // no input
	MaxDuration time.Duration
	PerUser     int
	PerNode     int
	Total       int
	TicketTTL   time.Duration
}

func defaultTerminalLimits() terminalLimits {
	return terminalLimits{Idle: 15 * time.Minute, MaxDuration: 8 * time.Hour, PerUser: 3, PerNode: 4, Total: 20, TicketTTL: time.Minute}
}

const (
	// terminalFrameMax is the largest frame either way.
	terminalFrameMax = 32 << 10
	// terminalWriteTimeout is how long a browser may take to accept one frame
	// before the session is closed: the hub never queues more for a browser
	// that does not read.
	terminalWriteTimeout = 30 * time.Second
	// maxTickets bounds the tickets waiting to be used.
	maxTickets = 1024
)

// The reasons a session ends, sent to the browser as {"type":"closed",
// "reason":...} and written in the audit log.
const (
	closeClient       = "client_closed"     // the browser left
	closeShellExit    = "shell_exit"        // the shell ended
	closeIdle         = "idle"              // no input for the idle time
	closeMaxDuration  = "max_duration"      // the longest session passed
	closeSessionEnded = "session_ended"     // logout, account disabled, or the permission was lost
	closeNodeGone     = "node_disconnected" // the agent's connection ended
	closeNodeRevoked  = "node_revoked"      // the server was revoked
	closeSSHDisabled  = "ssh_disabled"      // the node turned SSH access off
	closeHubShutdown  = "hub_shutdown"      // the hub is stopping
	closeSlowClient   = "client_too_slow"   // the browser did not take the output
	closeBadFrame     = "bad_frame"         // the browser sent something that is not allowed
	closeHostKey      = "host_key_mismatch" // the node's host key is not the pinned one
	closeSSHRefused   = "ssh_refused"       // the node refused the key
	closeConnect      = "connect_failed"    // the tunnel or the SSH handshake failed
	closeUnsupported  = "agent_unsupported" // the agent is too old
	closeError        = "error"
)

// Codes of the answers of the terminal (hub.error.<code> in the dashboard).
const (
	codeTerminalUnavailable   = "terminal_unavailable"
	codeTerminalSSHOff        = "terminal_ssh_off"
	codeTerminalKeyMissing    = "terminal_ssh_key_missing"
	codeTerminalUnsupported   = "terminal_ssh_unsupported"
	codeTerminalNodeOffline   = "terminal_node_offline"
	codeTerminalTicketInvalid = "terminal_ticket_invalid"
	codeTerminalInsecure      = "terminal_insecure"
	codeTerminalLimitUser     = "terminal_limit_user"
	codeTerminalLimitNode     = "terminal_limit_node"
	codeTerminalLimitHub      = "terminal_limit_hub"
)

// terminalCodes lists the codes above, for the test of the catalogs.
func terminalCodes() []string {
	return []string{
		codeTerminalUnavailable, codeTerminalSSHOff, codeTerminalKeyMissing, codeTerminalUnsupported,
		codeTerminalNodeOffline, codeTerminalTicketInvalid, codeTerminalInsecure,
		codeTerminalLimitUser, codeTerminalLimitNode, codeTerminalLimitHub,
	}
}

// TerminalControl is what the HTTP API needs for the SSH terminal. The hub
// implements it (see Hub.Terminal); a nil one makes the routes answer 404.
type TerminalControl interface {
	// SSHStatus is the SSH state of a node, or ErrAgentNotFound.
	SSHStatus(ctx context.Context, agentID string) (SSHStatus, error)
	// Ticket is POST /api/agents/{id}/terminal/ticket.
	Ticket(w http.ResponseWriter, r *http.Request)
	// Serve is GET /api/agents/{id}/terminal, the WebSocket.
	Serve(w http.ResponseWriter, r *http.Request)
	// InsecureTransport reports whether this very request, were it a terminal
	// request, would be refused as plain HTTP: not HTTPS (directly or through a
	// trusted proxy), not from the hub machine, and the administrator has not
	// turned the rule off. The dashboard shows the terminal off up front with it.
	InsecureTransport(r *http.Request) bool
	// Denied records a refusal that happened before the handler ran (the
	// permission, the proof of the password) in the audit log.
	Denied(r *http.Request, reason string)
	// HasLiveSession reports whether this login session already has a live
	// terminal on agentID (or had one that disconnected briefly), so a
	// reconnect inside a live session does not ask for step-up again (#702).
	HasLiveSession(sessionID, agentID string) bool
}

// terminalReconnectGrace is how long a login session may reconnect a dropped
// terminal on the same node without repeating step-up (#702).
const terminalReconnectGrace = 2 * time.Minute

type recentTerminalKey struct {
	session string
	agentID string
}

type recentTerminalEntry struct {
	userID int64
	until  time.Time
}

// terminalService is the terminal of one hub.
type terminalService struct {
	hub     *Hub
	tickets *ticketStore

	mu         sync.Mutex
	lim        terminalLimits
	nextID     uint64
	sessions   map[uint64]*terminalSession
	recentLive map[recentTerminalKey]recentTerminalEntry
}

func newTerminalService(h *Hub) *terminalService {
	return &terminalService{
		hub:        h,
		tickets:    newTicketStore(),
		lim:        defaultTerminalLimits(),
		sessions:   map[uint64]*terminalSession{},
		recentLive: map[recentTerminalKey]recentTerminalEntry{},
	}
}

// limits returns the limits in force.
func (t *terminalService) limits() terminalLimits {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lim
}

// setLimits changes the limits (tests).
func (t *terminalService) setLimits(f func(*terminalLimits)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f(&t.lim)
}

// Terminal returns the terminal of the hub, for Deps.
func (h *Hub) Terminal() TerminalControl {
	if h.term == nil {
		return nil
	}
	return h.term
}

// SSHStatus implements TerminalControl.
func (t *terminalService) SSHStatus(ctx context.Context, agentID string) (SSHStatus, error) {
	if !t.hub.knownAgent(ctx, agentID) {
		return SSHStatus{}, ErrAgentNotFound
	}
	return t.hub.SSHStatus(ctx, agentID)
}

// ---- tickets ----

// ticketStore keeps the one-time tickets of the terminal. A ticket is made by
// a request that passed the permission and the proof of the password, lives
// the ticket TTL, and is bound to the user, the node and the login session that
// asked: the WebSocket must present it from the same session. Only the hash of
// a ticket is kept.
type ticketStore struct {
	mu      sync.Mutex
	tickets map[string]ticket
	now     func() time.Time
}

type ticket struct {
	userID  int64
	agentID string
	session string
	expires time.Time
}

func newTicketStore() *ticketStore {
	return &ticketStore{tickets: map[string]ticket{}, now: time.Now}
}

func ticketKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// issue makes a ticket, or reports false when too many wait.
func (s *ticketStore) issue(userID int64, agentID, session string, ttl time.Duration) (string, bool) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", false
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, t := range s.tickets {
		if now.After(t.expires) {
			delete(s.tickets, k)
		}
	}
	if len(s.tickets) >= maxTickets {
		return "", false
	}
	s.tickets[ticketKey(token)] = ticket{userID: userID, agentID: agentID, session: session, expires: now.Add(ttl)}
	return token, true
}

// redeem uses a ticket. It is spent whatever the answer: a ticket presented by
// the wrong user, node or session is burnt too.
func (s *ticketStore) redeem(token string, userID int64, agentID, session string) bool {
	if token == "" {
		return false
	}
	key := ticketKey(token)
	s.mu.Lock()
	t, ok := s.tickets[key]
	delete(s.tickets, key)
	s.mu.Unlock()
	return ok && !s.now().After(t.expires) && t.userID == userID && t.agentID == agentID && t.session == session
}

// ---- sessions ----

// terminalSession is one live terminal, from the moment it is admitted.
type terminalSession struct {
	id     uint64
	userID int64
	user   string
	// session is the login session the ticket was bound to (the token hash,
	// as auth.SessionID returns it), so a revocation can tell whether this
	// terminal still has a session and its permission.
	session string
	agentID string
	started time.Time

	lastInput atomic.Int64 // unix nanoseconds
	in, out   atomic.Int64 // bytes typed, bytes shown
	end       func(reason string)
}

type closeReason string

func (r closeReason) Error() string { return string(r) }

// admit registers a new session, or says which limit it is over.
func (t *terminalService) admit(s *terminalSession) (code string, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	user, node := 0, 0
	for _, o := range t.sessions {
		if o.userID == s.userID {
			user++
		}
		if o.agentID == s.agentID {
			node++
		}
	}
	switch {
	case user >= t.lim.PerUser:
		return codeTerminalLimitUser, false
	case node >= t.lim.PerNode:
		return codeTerminalLimitNode, false
	case len(t.sessions) >= t.lim.Total:
		return codeTerminalLimitHub, false
	}
	t.nextID++
	s.id = t.nextID
	t.sessions[s.id] = s
	return "", true
}

func (t *terminalService) remove(s *terminalSession) {
	t.mu.Lock()
	delete(t.sessions, s.id)
	if s.session != "" && s.agentID != "" {
		now := t.tickets.now()
		for k, v := range t.recentLive {
			if now.After(v.until) {
				delete(t.recentLive, k)
			}
		}
		t.recentLive[recentTerminalKey{session: s.session, agentID: s.agentID}] = recentTerminalEntry{
			userID: s.userID,
			until:  now.Add(terminalReconnectGrace),
		}
	}
	t.mu.Unlock()
}

// HasLiveSession implements TerminalControl: reports whether sessionID
// currently holds a live terminal on agentID or disconnected from one within
// terminalReconnectGrace (#702).
func (t *terminalService) HasLiveSession(sessionID, agentID string) bool {
	if t == nil || sessionID == "" || agentID == "" {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, s := range t.sessions {
		if s.session == sessionID && s.agentID == agentID {
			return true
		}
	}
	key := recentTerminalKey{session: sessionID, agentID: agentID}
	if entry, ok := t.recentLive[key]; ok {
		if !t.tickets.now().After(entry.until) {
			return true
		}
		delete(t.recentLive, key)
	}
	return false
}

// limitsFor reports the limit a new session of the user on the node would be
// over, without taking a place (the ticket asks early).
func (t *terminalService) limitsFor(userID int64, agentID string) (code string, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	user, node := 0, 0
	for _, o := range t.sessions {
		if o.userID == userID {
			user++
		}
		if o.agentID == agentID {
			node++
		}
	}
	switch {
	case user >= t.lim.PerUser:
		return codeTerminalLimitUser, false
	case node >= t.lim.PerNode:
		return codeTerminalLimitNode, false
	case len(t.sessions) >= t.lim.Total:
		return codeTerminalLimitHub, false
	}
	return "", true
}

// revoke ends the terminals whose login session ended or whose user may have
// lost terminal.open (logout, a disabled or deleted account, a changed
// password, a reset, an edited role). It asks the auth service for each
// session, because a live terminal outlives the request that opened it. A
// database error keeps the session open: the 30-second recheck is the
// backstop. It is called from the auth service, so it must not block.
func (t *terminalService) revoke(r auth.Revocation) {
	if t == nil {
		return
	}
	t.mu.Lock()
	for k, v := range t.recentLive {
		if r.UserID == 0 || v.userID == r.UserID {
			delete(t.recentLive, k)
		}
	}
	t.mu.Unlock()
	affected := t.matching(func(s *terminalSession) bool { return r.UserID == 0 || s.userID == r.UserID })
	if len(affected) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, s := range affected {
		if t.hub == nil || t.hub.auth == nil || !t.hub.auth.SessionAllows(ctx, s.session, auth.PermTerminalOpen) {
			s.end(closeSessionEnded)
		}
	}
}

// closeAgent ends the sessions on a node.
func (t *terminalService) closeAgent(agentID, reason string) {
	if t == nil {
		return
	}
	for _, s := range t.matching(func(s *terminalSession) bool { return s.agentID == agentID }) {
		s.end(reason)
	}
}

// closeAll ends every session.
func (t *terminalService) closeAll(reason string) {
	if t == nil {
		return
	}
	for _, s := range t.matching(func(*terminalSession) bool { return true }) {
		s.end(reason)
	}
}

func (t *terminalService) matching(f func(*terminalSession) bool) []*terminalSession {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []*terminalSession
	for _, s := range t.sessions {
		if f(s) {
			out = append(out, s)
		}
	}
	return out
}

// count is the number of live sessions (tests).
func (t *terminalService) count() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.sessions)
}

// ---- audit ----

func (t *terminalService) record(ctx context.Context, user, event, target, detail, code string, kv ...string) {
	t.hub.auth.RecordCode(ctx, user, event, target, detail, code, kv...)
}

func (t *terminalService) deny(r *http.Request, user, agentID, reason string) {
	t.record(r.Context(), user, auth.EventTerminalDenied, agentID, reason, auth.CodeTerminalDenied, "reason", reason)
}

// Denied implements TerminalControl.
func (t *terminalService) Denied(r *http.Request, reason string) {
	user, _ := auth.UserFrom(r.Context())
	t.deny(r, user.Username, r.PathValue("id"), reason)
}

// ---- checks shared by the ticket and the WebSocket ----

// InsecureTransport is the one rule of the transport, used by the checks below
// and by the SSH state the dashboard reads (#710).
func (t *terminalService) InsecureTransport(r *http.Request) bool {
	return !t.hub.auth.IsHTTPS(r) && !t.hub.auth.FromLoopback(r) && !t.hub.auth.TerminalOverHTTP()
}

// preflight is what both requests check first. It answers the request and
// returns false when it is refused.
func (t *terminalService) preflight(w http.ResponseWriter, r *http.Request) (user auth.User, sessionID, agentID string, ok bool) {
	agentID = r.PathValue("id")
	user, _ = auth.UserFrom(r.Context())
	sessionID, hasSession := auth.SessionID(r.Context())
	if !hasSession || user.ID == 0 {
		t.deny(r, user.Username, agentID, "no_session")
		writeJSONError(w, http.StatusForbidden, "a terminal needs a login session")
		return user, "", agentID, false
	}
	if !user.Can(auth.PermTerminalOpen) {
		t.deny(r, user.Username, agentID, "permission")
		writeJSONError(w, http.StatusForbidden, auth.ErrForbidden.Error())
		return user, "", agentID, false
	}
	// Terminal bytes, and the ticket that opens them, never cross plain HTTP,
	// except from the hub machine itself (docs/node-access.md, "Browser side"),
	// or when an administrator turned the rule off in Settings, Security.
	if t.InsecureTransport(r) {
		t.deny(r, user.Username, agentID, "insecure_transport")
		writeJSONErrorCode(w, http.StatusForbidden, "the terminal needs HTTPS: open the dashboard over HTTPS, or from the hub machine itself", codeTerminalInsecure)
		return user, "", agentID, false
	}
	return user, sessionID, agentID, true
}

// stateRefusal answers a node whose SSH state is not on, or that is not
// connected. It returns false when it answered.
func (t *terminalService) stateRefusal(w http.ResponseWriter, r *http.Request, user auth.User, agentID string) bool {
	if !t.hub.knownAgent(r.Context(), agentID) {
		writeJSONErrorCode(w, http.StatusNotFound, "agent not found", codeAgentNotFound)
		return false
	}
	st, err := t.hub.SSHStatus(r.Context(), agentID)
	if err != nil {
		writeInternal(w)
		return false
	}
	var code, msg string
	switch st.State {
	case SSHOn:
		if !t.hub.agents.connected(agentID) {
			t.deny(r, user.Username, agentID, "node_offline")
			writeJSONErrorCode(w, http.StatusConflict, "the server is not connected", codeTerminalNodeOffline)
			return false
		}
		return true
	case SSHKeyMissing:
		code, msg = codeTerminalKeyMissing, "the server says SSH access is on but the hub has no key for it yet: wait a moment, or turn it off and on again at the server"
	case SSHUnsupported:
		code, msg = codeTerminalUnsupported, "the agent of this server is too old for the terminal: update it"
	default:
		code, msg = codeTerminalSSHOff, "SSH access is off on this server: turn it on at the server with `regulus node-access enable`"
	}
	t.deny(r, user.Username, agentID, "ssh_"+st.State)
	writeJSONErrorCode(w, http.StatusConflict, msg, code)
	return false
}

func limitRefusal(w http.ResponseWriter, code string) {
	msg := map[string]string{
		codeTerminalLimitUser: "you already have the most terminals open: close one first",
		codeTerminalLimitNode: "this server already has the most terminals open: close one first",
		codeTerminalLimitHub:  "the hub already has the most terminals open: try again later",
	}[code]
	w.Header().Set("Retry-After", "30")
	writeJSONErrorCode(w, http.StatusTooManyRequests, msg, code)
}

// Ticket implements TerminalControl: POST /api/agents/{id}/terminal/ticket.
// The route has checked the permission and the proof of the password; the
// answer is a ticket that opens one terminal on this node within a minute.
func (t *terminalService) Ticket(w http.ResponseWriter, r *http.Request) {
	user, sessionID, agentID, ok := t.preflight(w, r)
	if !ok {
		return
	}
	if !t.stateRefusal(w, r, user, agentID) {
		return
	}
	if code, ok := t.limitsFor(user.ID, agentID); !ok {
		t.deny(r, user.Username, agentID, "limit")
		limitRefusal(w, code)
		return
	}
	ttl := t.limits().TicketTTL
	token, ok := t.tickets.issue(user.ID, agentID, sessionID, ttl)
	if !ok {
		w.Header().Set("Retry-After", "30")
		writeJSONErrorCode(w, http.StatusTooManyRequests, "too many terminals are being opened: try again in a moment", codeTerminalLimitHub)
		return
	}
	writeJSONBody(w, http.StatusOK, map[string]any{"ticket": token, "expires_in": int(ttl.Seconds())})
}

// Serve implements TerminalControl: GET /api/agents/{id}/terminal?ticket=&cols=&rows=.
//
// Binary frames carry the terminal bytes both ways; a text frame from the
// browser is JSON {"type":"resize","cols":N,"rows":N}; the hub sends
// {"type":"closed","reason":"<code>"} before it closes. Every frame is at most
// 32 KiB. The upgrade refuses a page from another origin, and the session is
// checked again every sessionRecheck.
func (t *terminalService) Serve(w http.ResponseWriter, r *http.Request) {
	user, sessionID, agentID, ok := t.preflight(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	if !t.tickets.redeem(q.Get("ticket"), user.ID, agentID, sessionID) {
		t.deny(r, user.Username, agentID, "ticket")
		writeJSONErrorCode(w, http.StatusForbidden, "the ticket is invalid, expired or already used: ask for a new one", codeTerminalTicketInvalid)
		return
	}
	if !t.stateRefusal(w, r, user, agentID) {
		return
	}
	ctx, cancel := context.WithCancelCause(context.WithoutCancel(r.Context()))
	defer cancel(nil)
	sess := &terminalSession{userID: user.ID, user: user.Username, session: sessionID, agentID: agentID, started: time.Now()}
	var once sync.Once
	sess.end = func(reason string) { once.Do(func() { cancel(closeReason(reason)) }) }
	sess.lastInput.Store(time.Now().UnixNano())
	if code, ok := t.admit(sess); !ok {
		t.deny(r, user.Username, agentID, "limit")
		limitRefusal(w, code)
		return
	}
	defer t.remove(sess)

	conn, err := websocket.Accept(w, r, nil) // refuses a cross-origin page
	if err != nil {
		return // Accept has answered
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(terminalFrameMax)
	shell, reason := t.open(ctx, r, sess)
	if shell == nil {
		t.remove(sess)
		t.finish(ctx, r, conn, sess, reason, false)
		return
	}
	t.record(r.Context(), user.Username, auth.EventTerminalOpened, agentID, "account "+nodessh.Username, auth.CodeTerminalOpened, "account", nodessh.Username)
	defer func() { _ = shell.Close() }()

	reason = t.relay(ctx, r, conn, shell, sess)
	// The tunnel and the place in the limits are freed before the socket is
	// closed: the close handshake can wait for a browser that does not answer.
	_ = shell.Close()
	t.remove(sess)
	t.finish(ctx, r, conn, sess, reason, true)
}

// open logs in to the node: the stored key, a tunnel through the agent, the SSH
// handshake. It returns the shell, or the reason it could not (and has
// recorded the refusal).
func (t *terminalService) open(ctx context.Context, r *http.Request, sess *terminalSession) (*nodessh.Session, string) {
	cols, _ := strconv.Atoi(r.URL.Query().Get("cols"))
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	fail := func(reason, audit string, err error) (*nodessh.Session, string) {
		if err != nil && !errors.Is(err, context.Canceled) {
			t.hub.log.Warn("could not open a terminal", "agent", sess.agentID, "reason", reason, "err", err)
		}
		if c := context.Cause(ctx); c != nil && !errors.Is(c, context.Canceled) {
			reason = c.Error() // ended from outside while connecting: logout, revoke...
		} else {
			t.record(r.Context(), sess.user, auth.EventTerminalDenied, sess.agentID, audit, auth.CodeTerminalDenied, "reason", audit)
		}
		return nil, reason
	}
	key, err := t.hub.nodessh.Get(ctx, sess.agentID)
	if err != nil {
		return fail(closeSSHDisabled, "ssh_key_missing", err)
	}
	conn, err := t.hub.agents.openTunnel(ctx, sess.agentID)
	switch {
	case errors.Is(err, ErrTunnelUnsupported):
		return fail(closeUnsupported, "ssh_unsupported", err)
	case errors.Is(err, ErrAgentNotFound), errors.Is(err, ErrAgentDisconnected):
		return fail(closeNodeGone, "node_offline", err)
	case err != nil:
		return fail(closeConnect, "connect_failed", err)
	}
	shell, err := nodessh.Connect(ctx, conn, key, cols, rows)
	switch {
	case errors.Is(err, nodessh.ErrHostKeyMismatch):
		t.hub.log.Warn("refusing a terminal: the host key of the node is not the pinned one", "agent", sess.agentID)
		return fail(closeHostKey, "host_key_mismatch", err)
	case errors.Is(err, nodessh.ErrAuth):
		return fail(closeSSHRefused, "ssh_refused", err)
	case err != nil:
		return fail(closeConnect, "connect_failed", err)
	}
	return shell, ""
}

// shellExitWait is how long the hub waits for the exit status of a shell whose
// output has ended, before it falls back to asking whether the node is still
// connected.
const shellExitWait = 2 * time.Second

// endOfOutput says why a shell's output ended. A shell that exits reports an
// exit status; a connection that dies does not, and the hub may see that
// before it has noticed that the agent is gone, so asking only whether the
// agent is connected gave "shell_exit" for a node that had disconnected.
func (t *terminalService) endOfOutput(shell *nodessh.Session, agentID string) string {
	done := make(chan error, 1)
	go func() { done <- shell.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return closeNodeGone // no exit status: the transport ended, not the shell
		}
	case <-time.After(shellExitWait):
	}
	if !t.hub.agents.connected(agentID) {
		return closeNodeGone
	}
	return closeShellExit
}

// relay moves the bytes until the session ends, and returns why.
func (t *terminalService) relay(ctx context.Context, r *http.Request, conn *websocket.Conn, shell *nodessh.Session, sess *terminalSession) string {
	// A WebSocket call whose context ends closes the connection at once, with
	// no close frame, so the calls below do not use ctx: when a session ends
	// the browser must still be told why (finish).
	wsCtx := context.WithoutCancel(ctx)
	// Shell to browser.
	go func() {
		buf := make([]byte, terminalFrameMax)
		for {
			n, err := shell.Read(buf)
			if n > 0 {
				wctx, cancel := context.WithTimeout(wsCtx, terminalWriteTimeout)
				werr := conn.Write(wctx, websocket.MessageBinary, buf[:n])
				cancel()
				if werr != nil {
					if ctx.Err() == nil {
						sess.end(closeSlowClient)
					}
					return
				}
				sess.out.Add(int64(n))
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					sess.end(t.endOfOutput(shell, sess.agentID))
				} else {
					sess.end(closeNodeGone)
				}
				return
			}
		}
	}()
	// Browser to shell.
	go func() {
		for {
			typ, data, err := conn.Read(wsCtx)
			if err != nil {
				if ctx.Err() == nil {
					// The library closes the socket itself, with status 1009,
					// for a frame over the read limit.
					if strings.Contains(err.Error(), "read limited") {
						sess.end(closeBadFrame)
					} else {
						sess.end(closeClient)
					}
				}
				return
			}
			switch typ {
			case websocket.MessageBinary:
				if len(data) == 0 {
					continue
				}
				sess.lastInput.Store(time.Now().UnixNano())
				if _, err := shell.Write(data); err != nil {
					sess.end(closeNodeGone)
					return
				}
				sess.in.Add(int64(len(data)))
			case websocket.MessageText:
				var msg struct {
					Type string `json:"type"`
					Cols int    `json:"cols"`
					Rows int    `json:"rows"`
				}
				if json.Unmarshal(data, &msg) != nil || msg.Type != "resize" || msg.Cols <= 0 || msg.Rows <= 0 {
					continue // an unknown message is ignored
				}
				_ = shell.Resize(msg.Cols, msg.Rows)
			}
		}
	}()

	var allowed func(context.Context) bool
	if t.hub.auth != nil {
		allowed = t.hub.auth.SessionCheck(r, auth.PermTerminalOpen)
	}
	recheck := time.NewTicker(sessionRecheck)
	defer recheck.Stop()
	lim := t.limits()
	idleTick := time.NewTicker(max(10*time.Millisecond, min(lim.Idle/4, 10*time.Second)))
	defer idleTick.Stop()
	maxLife := time.NewTimer(lim.MaxDuration)
	defer maxLife.Stop()
	ping := time.NewTicker(pingInterval)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			if c := context.Cause(ctx); c != nil && !errors.Is(c, context.Canceled) {
				return c.Error()
			}
			return closeClient
		case <-recheck.C:
			if allowed != nil && !allowed(ctx) {
				sess.end(closeSessionEnded)
			}
		case <-idleTick.C:
			if time.Since(time.Unix(0, sess.lastInput.Load())) >= lim.Idle {
				sess.end(closeIdle)
			}
		case <-maxLife.C:
			sess.end(closeMaxDuration)
		case <-ping.C:
			pctx, cancel := context.WithTimeout(wsCtx, writeTimeout)
			err := conn.Ping(pctx)
			cancel()
			if err != nil && ctx.Err() == nil {
				sess.end(closeClient)
			}
		}
	}
}

// finish tells the browser why the session ended, closes the socket and
// records it.
func (t *terminalService) finish(ctx context.Context, r *http.Request, conn *websocket.Conn, sess *terminalSession, reason string, opened bool) {
	if reason == "" {
		reason = closeError
	}
	msg, _ := json.Marshal(map[string]string{"type": "closed", "reason": reason})
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	_ = conn.Write(wctx, websocket.MessageText, msg)
	status := websocket.StatusNormalClosure
	if reason != closeShellExit && reason != closeClient {
		status = websocket.StatusPolicyViolation
	}
	_ = conn.Close(status, reasonText(reason))
	if !opened {
		return
	}
	secs := strconv.FormatInt(int64(time.Since(sess.started).Seconds()), 10)
	in, out := strconv.FormatInt(sess.in.Load(), 10), strconv.FormatInt(sess.out.Load(), 10)
	t.record(context.WithoutCancel(r.Context()), sess.user, auth.EventTerminalClosed, sess.agentID,
		reason+", "+secs+" s, "+in+" B typed, "+out+" B shown", auth.CodeTerminalClosed,
		"reason", reason, "seconds", secs, "bytes_in", in, "bytes_out", out)
}

// reasonText is the close reason of the WebSocket (at most 123 bytes).
func reasonText(reason string) string { return strings.ReplaceAll(reason, "_", " ") }
