package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"iter"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/CodexCircle/Regulus/internal/apps"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/notify"
)

const (
	appAPIMaxBodyBytes   = 16 << 10 // 16 KiB
	appAPIMaxLogLines    = 100
	appAPIMaxStoredLogs  = 500
	appAPIMaxStoredEvts  = 200
	appAPIMaxTrackedApps = 1024 // ENG-6
	appAPIRateWindow     = time.Minute
	appAPIRateLimit      = 60

	// What one call and one app may keep (ENG-6). Sizes are bytes.
	appMaxHealthMessage    = 512
	appMaxLogLine          = 1024
	appMaxStoredLogBytes   = 64 << 10
	appMaxKind             = 64
	appMaxEventMessage     = 1024
	appMaxStoredEventBytes = 64 << 10
	appMaxTitle            = 200
	appMaxNotifyBody       = 2048
	appMaxCardMetrics      = 6  // ENG-6
	appMaxMetricField      = 64 // ENG-6
)

// AppTokenVerifier verifies per-app bearer tokens (#1103).
type AppTokenVerifier interface {
	Verify(ctx context.Context, bearer string) (apps.AppIdentity, bool)
}

// AppHealthReport is the latest health status reported by an app.
type AppHealthReport struct {
	AppID     string            `json:"app_id"`
	NodeID    string            `json:"node_id"`
	Status    string            `json:"status"` // ok, degraded, unhealthy
	Message   string            `json:"message,omitempty"`
	Metrics   []apps.CardMetric `json:"metrics,omitempty"`
	UpdatedAt time.Time         `json:"updated_at"`
	Truncated bool              `json:"truncated,omitempty"` // the message or metrics were cut
}

// AppEvent is an event reported by an app.
type AppEvent struct {
	AppID     string    `json:"app_id"`
	NodeID    string    `json:"node_id"`
	Kind      string    `json:"kind"`
	Message   string    `json:"message,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	Truncated bool      `json:"truncated,omitempty"` // the message was cut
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
// It is this hub's memory only: a restart or a failover starts it empty.
type appAPIState struct {
	mu       sync.Mutex
	health   map[apps.AppIdentity]AppHealthReport
	logs     map[apps.AppIdentity]appRing[string]
	events   map[apps.AppIdentity]appRing[AppEvent]
	rates    map[apps.AppIdentity][]time.Time
	onNotify func(ctx context.Context, n AppNotification) error // nil: no delivery
	now      func() time.Time
}

// appRing is the newest entries of one app, bounded by count and bytes.
type appRing[T any] struct {
	items []T
	bytes int
}

// add appends and drops the oldest entries over a bound, returning how many.
func (r *appRing[T]) add(size func(T) int, maxItems, maxBytes int, items ...T) (dropped int) {
	for _, it := range items {
		r.items = append(r.items, it)
		r.bytes += size(it)
	}
	for dropped < len(r.items) && (len(r.items)-dropped > maxItems || r.bytes > maxBytes) {
		r.bytes -= size(r.items[dropped])
		dropped++
	}
	if dropped > 0 {
		r.items = slices.Clone(r.items[dropped:]) // let the dropped ones go
	}
	return dropped
}

func newAppAPIState() *appAPIState {
	return &appAPIState{
		health: make(map[apps.AppIdentity]AppHealthReport),
		logs:   make(map[apps.AppIdentity]appRing[string]),
		events: make(map[apps.AppIdentity]appRing[AppEvent]),
		rates:  make(map[apps.AppIdentity][]time.Time),
		now:    time.Now,
	}
}

// purge forgets what was kept for one app, when its token changes.
func (s *appAPIState) purge(id apps.AppIdentity) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeLocked(id)
}

func (s *appAPIState) purgeLocked(id apps.AppIdentity) {
	delete(s.health, id)
	delete(s.logs, id)
	delete(s.events, id)
	delete(s.rates, id)
}

// purgeNode forgets what was kept for the apps of a revoked or forgotten node.
func (s *appAPIState) purgeNode(nodeID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// An idle rate entry expires, so look at every map.
	for _, keys := range []iter.Seq[apps.AppIdentity]{maps.Keys(s.health), maps.Keys(s.logs), maps.Keys(s.events), maps.Keys(s.rates)} {
		for id := range keys {
			if id.NodeID == nodeID {
				s.purgeLocked(id)
			}
		}
	}
}

func (s *appAPIState) allowRateLocked(id apps.AppIdentity, now time.Time) bool {
	cutoff := now.Add(-appAPIRateWindow)
	if _, ok := s.rates[id]; !ok && len(s.rates) >= appAPIMaxTrackedApps {
		// Expire the idle entries before refusing a newcomer.
		for other, times := range s.rates {
			if len(times) == 0 || times[len(times)-1].Before(cutoff) {
				delete(s.rates, other)
			}
		}
		if len(s.rates) >= appAPIMaxTrackedApps {
			return false
		}
	}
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

func (s *appAPIState) recordHealth(id apps.AppIdentity, st, msg string, metrics ...apps.CardMetric) (AppHealthReport, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	if !s.allowRateLocked(id, now) {
		return AppHealthReport{}, false
	}
	if _, ok := s.health[id]; !ok && len(s.health) >= appAPIMaxTrackedApps {
		return AppHealthReport{}, false
	}
	msg, cut := truncateUTF8(msg, appMaxHealthMessage)
	var kept []apps.CardMetric
	if len(metrics) > 0 {
		if len(metrics) > appMaxCardMetrics {
			metrics = metrics[:appMaxCardMetrics]
			cut = true
		}
		kept = make([]apps.CardMetric, 0, len(metrics))
		for _, m := range metrics {
			k, c1 := truncateUTF8(strings.TrimSpace(m.Key), appMaxMetricField)
			val, c2 := truncateUTF8(strings.TrimSpace(m.Value), appMaxMetricField)
			if k == "" || val == "" {
				continue
			}
			en, c3 := truncateUTF8(strings.TrimSpace(m.LabelEN), appMaxMetricField)
			it, c4 := truncateUTF8(strings.TrimSpace(m.LabelIT), appMaxMetricField)
			unit, c5 := truncateUTF8(strings.TrimSpace(m.Unit), appMaxMetricField)
			if c1 || c2 || c3 || c4 || c5 {
				cut = true
			}
			kept = append(kept, apps.CardMetric{Key: k, LabelEN: en, LabelIT: it, Value: val, Unit: unit})
		}
	}
	rep := AppHealthReport{AppID: id.AppID, NodeID: id.NodeID, Status: st, Message: msg, Metrics: kept, UpdatedAt: now}
	s.health[id] = rep
	rep.Truncated = cut
	return rep, true
}

// HealthFor returns the latest AppHealthReport for (node, appID) (#1468).
func (s *appAPIState) HealthFor(node, appID string) (AppHealthReport, bool) {
	if s == nil {
		return AppHealthReport{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rep, ok := s.health[apps.AppIdentity{NodeID: node, AppID: appID}]
	return rep, ok
}

// recordLogs keeps the lines and says how many it cut and how many older
// lines it discarded to stay within the bounds.
func (s *appAPIState) recordLogs(id apps.AppIdentity, lines []string) (truncated, discarded int, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.allowRateLocked(id, s.now().UTC()) {
		return 0, 0, false
	}
	if _, known := s.logs[id]; !known && len(s.logs) >= appAPIMaxTrackedApps {
		return 0, 0, false
	}
	kept := make([]string, len(lines))
	for i, l := range lines {
		l, cut := truncateUTF8(l, appMaxLogLine)
		if cut {
			truncated++
		}
		kept[i] = l
	}
	ring := s.logs[id]
	discarded = ring.add(func(l string) int { return len(l) }, appAPIMaxStoredLogs, appMaxStoredLogBytes, kept...)
	s.logs[id] = ring
	return truncated, discarded, true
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
	msg, cut := truncateUTF8(msg, appMaxEventMessage)
	ev := AppEvent{AppID: id.AppID, NodeID: id.NodeID, Kind: kind, Message: msg, CreatedAt: now}
	ring := s.events[id]
	ring.add(func(e AppEvent) int { return len(e.Kind) + len(e.Message) }, appAPIMaxStoredEvts, appMaxStoredEventBytes, ev)
	s.events[id] = ring
	ev.Truncated = cut
	return ev, true
}

func (s *appAPIState) checkRate(id apps.AppIdentity) bool {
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

// truncateUTF8 cuts s to at most max bytes on a rune boundary.
func truncateUTF8(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max], true
}

// relayNodeKey carries, on a relayed request only, the id of the agent that
// relays it. A request from the network cannot set it.
type relayNodeKey struct{}

type appAPIHandler struct {
	verifier AppTokenVerifier
	state    *appAPIState
	demoted  func() bool
	secure   func(*http.Request) bool // TLS or loopback
}

// newAppAPIHandler serves /api/app/v1/*. secure says whether a request from the
// network came over TLS or from this machine; nil looks at the connection only,
// with no trusted proxy.
func newAppAPIHandler(verifier AppTokenVerifier, state *appAPIState, demoted func() bool, secure func(*http.Request) bool) http.Handler {
	if secure == nil {
		secure = directlySecure
	}
	h := appAPIHandler{verifier: verifier, state: state, demoted: demoted, secure: secure}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/app/v1/health", h.withAuth(h.handleHealth))
	mux.HandleFunc("POST /api/app/v1/logs", h.withAuth(h.handleLogs))
	mux.HandleFunc("POST /api/app/v1/notifications", h.withAuth(h.handleNotification))
	mux.HandleFunc("POST /api/app/v1/events", h.withAuth(h.handleEvent))
	return mux
}

func directlySecure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	a, err := netip.ParseAddr(host)
	return err == nil && a.Unmap().IsLoopback()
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
		// A relayed request came over the agent's mTLS connection.
		relayNode, relayed := r.Context().Value(relayNodeKey{}).(string)
		if !relayed && !h.secure(r) {
			http.Error(w, "the app API needs HTTPS", http.StatusForbidden)
			return
		}
		id, ok := h.verifier.Verify(r.Context(), bearerToken(r))
		// An agent relays for the apps of its own node only.
		if !ok || (relayed && id.NodeID != relayNode) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="regulus-app"`)
			http.Error(w, "invalid or revoked app token", http.StatusUnauthorized)
			return
		}
		next(w, r, id)
	}
}

func (h appAPIHandler) handleHealth(w http.ResponseWriter, r *http.Request, id apps.AppIdentity) {
	var req struct {
		Status  string            `json:"status"`
		Message string            `json:"message"`
		Metrics []apps.CardMetric `json:"metrics"`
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
	rep, ok := h.state.recordHealth(id, req.Status, req.Message, req.Metrics...)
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
	truncated, discarded, ok := h.state.recordLogs(id, req.Lines)
	if !ok {
		http.Error(w, "rate limit or capacity exceeded", http.StatusTooManyRequests)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int{"accepted": len(req.Lines), "truncated_lines": truncated, "discarded": discarded})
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
	switch req.Severity {
	case "", "info", "warning", "critical":
	default:
		http.Error(w, "severity must be info, warning, or critical", http.StatusBadRequest)
		return
	}
	if !h.state.checkRate(id) {
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}
	// Nothing delivers yet: never say accepted for what goes nowhere (UX-2).
	if h.state.onNotify == nil {
		http.Error(w, "notifications are not delivered by this hub", http.StatusServiceUnavailable)
		return
	}
	title, cutTitle := truncateUTF8(req.Title, appMaxTitle)
	body, cutBody := truncateUTF8(req.Body, appMaxNotifyBody)
	if err := h.state.onNotify(r.Context(), AppNotification{
		AppID: id.AppID, NodeID: id.NodeID, Title: title, Body: body, Severity: req.Severity,
	}); err != nil {
		switch {
		case errors.Is(err, errRelayRate):
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		case errors.Is(err, notify.ErrNoChannel):
			http.Error(w, "no channel takes relayed notifications", http.StatusServiceUnavailable)
		default:
			http.Error(w, "notification delivery failed", http.StatusBadGateway)
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "accepted", "truncated": cutTitle || cutBody})
}

func (h appAPIHandler) handleEvent(w http.ResponseWriter, r *http.Request, id apps.AppIdentity) {
	var req struct {
		Kind    string `json:"kind"`
		Message string `json:"message"`
	}
	if !decodeBoundedJSON(w, r, 4<<10, &req) {
		return
	}
	if strings.TrimSpace(req.Kind) == "" || len(req.Kind) > appMaxKind {
		http.Error(w, "kind is required, at most 64 bytes", http.StatusBadRequest)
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
	who, ok := identityFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "agent identity required")
	}
	if s.appRelay == nil {
		return nil, status.Error(codes.Unimplemented, "app API relay not configured")
	}
	if len(req.GetBody()) > appAPIMaxBodyBytes {
		return nil, status.Error(codes.InvalidArgument, "app relay body too large")
	}
	return s.appRelay(context.WithValue(ctx, relayNodeKey{}, who.ID), req)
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
