package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/CodexCircle/Regulus/internal/apps"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

const (
	appAPIMaxBodyBytes   = 16 << 10 // 16 KiB
	appAPIMaxLogLines    = 100
	appAPIMaxStoredLogs  = 500
	appAPIMaxStoredEvts  = 200
	appAPIMaxTrackedApps = 1024 // ENG-6
	appAPIRateWindow     = time.Minute
	appAPIRateLimit      = 60
)

// AppTokenVerifier verifies per-app bearer tokens (#1103).
type AppTokenVerifier interface {
	Verify(ctx context.Context, bearer string) (apps.AppIdentity, bool)
}

// AppHealthReport is the latest health status reported by an app.
type AppHealthReport struct {
	AppID     string    `json:"app_id"`
	NodeID    string    `json:"node_id"`
	Status    string    `json:"status"` // ok, degraded, unhealthy
	Message   string    `json:"message,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// AppEvent is an event reported by an app.
type AppEvent struct {
	AppID     string    `json:"app_id"`
	NodeID    string    `json:"node_id"`
	Kind      string    `json:"kind"`
	Message   string    `json:"message,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// AppNotification is a notification request submitted by an app (#1103, #729).
type AppNotification struct {
	AppID    string `json:"app_id"`
	NodeID   string `json:"node_id"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Severity string `json:"severity,omitempty"`
}

// appAPIState stores bounded per-app health, logs, events, and rate limits.
type appAPIState struct {
	mu       sync.Mutex
	health   map[apps.AppIdentity]AppHealthReport
	logs     map[apps.AppIdentity][]string
	events   map[apps.AppIdentity][]AppEvent
	rates    map[apps.AppIdentity][]time.Time
	onNotify func(ctx context.Context, n AppNotification) error
	now      func() time.Time
}

func newAppAPIState() *appAPIState {
	return &appAPIState{
		health: make(map[apps.AppIdentity]AppHealthReport),
		logs:   make(map[apps.AppIdentity][]string),
		events: make(map[apps.AppIdentity][]AppEvent),
		rates:  make(map[apps.AppIdentity][]time.Time),
		now:    time.Now,
	}
}

func (s *appAPIState) allowRateLocked(id apps.AppIdentity, now time.Time) bool {
	if _, ok := s.rates[id]; !ok && len(s.rates) >= appAPIMaxTrackedApps {
		return false
	}
	cutoff := now.Add(-appAPIRateWindow)
	prev := s.rates[id]
	kept := prev[:0]
	for _, t := range prev {
		if !t.Before(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= appAPIRateLimit {
		s.rates[id] = kept
		return false
	}
	s.rates[id] = append(kept, now)
	return true
}

func (s *appAPIState) recordHealth(id apps.AppIdentity, st, msg string) (AppHealthReport, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	if !s.allowRateLocked(id, now) {
		return AppHealthReport{}, false
	}
	if _, ok := s.health[id]; !ok && len(s.health) >= appAPIMaxTrackedApps {
		return AppHealthReport{}, false
	}
	rep := AppHealthReport{AppID: id.AppID, NodeID: id.NodeID, Status: st, Message: msg, UpdatedAt: now}
	s.health[id] = rep
	return rep, true
}

func (s *appAPIState) recordLogs(id apps.AppIdentity, lines []string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	if !s.allowRateLocked(id, now) {
		return false
	}
	if _, ok := s.logs[id]; !ok && len(s.logs) >= appAPIMaxTrackedApps {
		return false
	}
	buf := append(s.logs[id], lines...)
	if len(buf) > appAPIMaxStoredLogs {
		buf = buf[len(buf)-appAPIMaxStoredLogs:]
	}
	s.logs[id] = buf
	return true
}

func (s *appAPIState) recordEvent(id apps.AppIdentity, kind, msg string) (AppEvent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	if !s.allowRateLocked(id, now) {
		return AppEvent{}, false
	}
	if _, ok := s.events[id]; !ok && len(s.events) >= appAPIMaxTrackedApps {
		return AppEvent{}, false
	}
	ev := AppEvent{AppID: id.AppID, NodeID: id.NodeID, Kind: kind, Message: msg, CreatedAt: now}
	buf := append(s.events[id], ev)
	if len(buf) > appAPIMaxStoredEvts {
		buf = buf[len(buf)-appAPIMaxStoredEvts:]
	}
	s.events[id] = buf
	return ev, true
}

func (s *appAPIState) checkNotifyRate(id apps.AppIdentity) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.allowRateLocked(id, s.now().UTC())
}

// Health returns the last reported health for (appID, nodeID).
func (s *appAPIState) Health(appID, nodeID string) (AppHealthReport, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.health[apps.AppIdentity{AppID: appID, NodeID: nodeID}]
	return r, ok
}

type appAPIHandler struct {
	verifier AppTokenVerifier
	state    *appAPIState
	demoted  func() bool
}

func newAppAPIHandler(verifier AppTokenVerifier, state *appAPIState, demoted func() bool) http.Handler {
	h := appAPIHandler{verifier: verifier, state: state, demoted: demoted}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/app/v1/health", h.withAuth(h.handleHealth))
	mux.HandleFunc("POST /api/app/v1/logs", h.withAuth(h.handleLogs))
	mux.HandleFunc("POST /api/app/v1/notifications", h.withAuth(h.handleNotification))
	mux.HandleFunc("POST /api/app/v1/events", h.withAuth(h.handleEvent))
	return mux
}

func (h appAPIHandler) withAuth(next func(http.ResponseWriter, *http.Request, apps.AppIdentity)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.demoted != nil && h.demoted() {
			http.Error(w, "standby hub is read-only", http.StatusServiceUnavailable)
			return
		}
		if h.verifier == nil || h.state == nil {
			http.Error(w, "app API not available", http.StatusServiceUnavailable)
			return
		}
		tok := bearerToken(r)
		id, ok := h.verifier.Verify(r.Context(), tok)
		if !ok {
			w.Header().Set("WWW-Authenticate", `Bearer realm="regulus-app"`)
			http.Error(w, "invalid or revoked app token", http.StatusUnauthorized)
			return
		}
		next(w, r, id)
	}
}

func (h appAPIHandler) handleHealth(w http.ResponseWriter, r *http.Request, id apps.AppIdentity) {
	var req struct {
		Status  string `json:"status"`
		Message string `json:"message"`
	}
	if !decodeBoundedJSON(w, r, 4<<10, &req) {
		return
	}
	switch req.Status {
	case "ok", "degraded", "unhealthy":
	default:
		http.Error(w, "status must be ok, degraded, or unhealthy", http.StatusBadRequest)
		return
	}
	if len(req.Message) > 512 {
		req.Message = req.Message[:512]
	}
	rep, ok := h.state.recordHealth(id, req.Status, req.Message)
	if !ok {
		http.Error(w, "rate limit or capacity exceeded", http.StatusTooManyRequests)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(rep)
}

func (h appAPIHandler) handleLogs(w http.ResponseWriter, r *http.Request, id apps.AppIdentity) {
	var req struct {
		Lines []string `json:"lines"`
	}
	if !decodeBoundedJSON(w, r, appAPIMaxBodyBytes, &req) {
		return
	}
	if len(req.Lines) == 0 || len(req.Lines) > appAPIMaxLogLines {
		http.Error(w, "lines must contain 1..100 entries", http.StatusBadRequest)
		return
	}
	if !h.state.recordLogs(id, req.Lines) {
		http.Error(w, "rate limit or capacity exceeded", http.StatusTooManyRequests)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int{"accepted": len(req.Lines)})
}

func (h appAPIHandler) handleNotification(w http.ResponseWriter, r *http.Request, id apps.AppIdentity) {
	var req struct {
		Title    string `json:"title"`
		Body     string `json:"body"`
		Severity string `json:"severity"`
	}
	if !decodeBoundedJSON(w, r, 4<<10, &req) {
		return
	}
	if strings.TrimSpace(req.Title) == "" || strings.TrimSpace(req.Body) == "" {
		http.Error(w, "title and body are required", http.StatusBadRequest)
		return
	}
	if !h.state.checkNotifyRate(id) {
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}
	if h.state.onNotify != nil {
		if err := h.state.onNotify(r.Context(), AppNotification{
			AppID: id.AppID, NodeID: id.NodeID, Title: req.Title, Body: req.Body, Severity: req.Severity,
		}); err != nil {
			http.Error(w, "notification delivery failed", http.StatusBadGateway)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "accepted"})
}

func (h appAPIHandler) handleEvent(w http.ResponseWriter, r *http.Request, id apps.AppIdentity) {
	var req struct {
		Kind    string `json:"kind"`
		Message string `json:"message"`
	}
	if !decodeBoundedJSON(w, r, 4<<10, &req) {
		return
	}
	if strings.TrimSpace(req.Kind) == "" {
		http.Error(w, "kind is required", http.StatusBadRequest)
		return
	}
	ev, ok := h.state.recordEvent(id, req.Kind, req.Message)
	if !ok {
		http.Error(w, "rate limit or capacity exceeded", http.StatusTooManyRequests)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(ev)
}

func decodeBoundedJSON(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) bool {
	data, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
	if err != nil {
		http.Error(w, "read body failed", http.StatusBadRequest)
		return false
	}
	if int64(len(data)) > maxBytes {
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		return false
	}
	if err := json.Unmarshal(data, dst); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return false
	}
	return true
}

// RelayAppCall allows an enrolled agent on a remote node to relay an app's
// App API request over the existing outbound mTLS AgentService connection
// without opening any inbound port on the managed node (ARCH-5, #1103).
func (s *agentServer) RelayAppCall(ctx context.Context, req *agentv1.AppRelayRequest) (*agentv1.AppRelayResponse, error) {
	if _, ok := identityFrom(ctx); !ok {
		return nil, status.Error(codes.Unauthenticated, "agent identity required")
	}
	if s.appRelay == nil {
		return nil, status.Error(codes.Unimplemented, "app API relay not configured")
	}
	if len(req.GetBody()) > appAPIMaxBodyBytes {
		return nil, status.Error(codes.InvalidArgument, "app relay body too large")
	}
	return s.appRelay(ctx, req)
}

func relayAppRequest(ctx context.Context, handler http.Handler, req *agentv1.AppRelayRequest) (*agentv1.AppRelayResponse, error) {
	var path string
	switch req.GetEndpoint() {
	case "health":
		path = "/api/app/v1/health"
	case "logs":
		path = "/api/app/v1/logs"
	case "notifications":
		path = "/api/app/v1/notifications"
	case "events":
		path = "/api/app/v1/events"
	default:
		return nil, status.Error(codes.InvalidArgument, "unsupported app relay endpoint")
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(req.GetBody()))
	if err != nil {
		return nil, status.Errorf(codes.Internal, "build relay request: %v", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if tok := req.GetBearerToken(); tok != "" {
		httpReq.Header.Set("Authorization", "Bearer "+tok)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httpReq)
	return &agentv1.AppRelayResponse{
		StatusCode: int32(rec.Code),
		Body:       rec.Body.Bytes(),
	}, nil
}
