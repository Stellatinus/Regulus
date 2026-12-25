package hub

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/notify"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	defaultRelayRateLimit  = 20
	defaultRelayRateWindow = time.Minute
	maxRelaySourceTracked  = 1024 // ENG-6
	maxRelayInputBytes     = 16 << 10
)

// RelayRequest describes one notification published through the hub relay (#729).
type RelayRequest struct {
	SourceType string // "app" or "node"
	SourceID   string // e.g. "node-1/radarr" or "node-1"
	Title      string
	Body       string
	Severity   string
	Category   string
}

// RelayResult reports whether a relayed notification was accepted or dropped.
type RelayResult struct {
	Accepted  bool   `json:"accepted"`
	Reason    string `json:"reason,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

// RelayStats counts delivered and dropped relay notifications (#729).
type RelayStats struct {
	Delivered     int64 `json:"delivered"`
	DroppedRate   int64 `json:"dropped_rate"`
	DroppedSize   int64 `json:"dropped_size"`
	DroppedDenied int64 `json:"dropped_denied"`
}

// NotificationRelay checks permissions, source identity, rate limits, and size
// limits, routes notifications to per-source channels (or EventRelay channels)
// without exposing channel tokens to apps or nodes, and audits drops (#729).
type NotificationRelay struct {
	Dispatcher     *notify.Dispatcher
	RateLimit      int
	RateWindow     time.Duration
	Now            func() time.Time
	SourceAllowed  func(sourceType, sourceID string) bool
	SourceChannels map[string][]string
	OnDrop         func(ctx context.Context, sourceType, sourceID, reason string)

	mu    sync.Mutex
	rates map[string][]time.Time

	delivered     atomic.Int64
	droppedRate   atomic.Int64
	droppedSize   atomic.Int64
	droppedDenied atomic.Int64
}

// NewNotificationRelay creates a NotificationRelay backed by dispatcher.
func NewNotificationRelay(dispatcher *notify.Dispatcher) *NotificationRelay {
	return &NotificationRelay{
		Dispatcher:     dispatcher,
		RateLimit:      defaultRelayRateLimit,
		RateWindow:     defaultRelayRateWindow,
		Now:            func() time.Time { return time.Now().UTC() },
		SourceChannels: map[string][]string{},
		rates:          map[string][]time.Time{},
	}
}

// Stats returns a snapshot of delivered and dropped counts.
func (r *NotificationRelay) Stats() RelayStats {
	return RelayStats{
		Delivered:     r.delivered.Load(),
		DroppedRate:   r.droppedRate.Load(),
		DroppedSize:   r.droppedSize.Load(),
		DroppedDenied: r.droppedDenied.Load(),
	}
}

// Publish validates, rate-limits, and delivers req through the hub's
// notification dispatcher (#729).
func (r *NotificationRelay) Publish(ctx context.Context, req RelayRequest) (RelayResult, error) {
	if r == nil || r.Dispatcher == nil {
		return RelayResult{Accepted: false, Reason: "unavailable"}, errors.New("notification relay not configured")
	}
	if req.SourceID == "" || (req.SourceType != "app" && req.SourceType != "node") {
		r.droppedDenied.Add(1)
		r.auditDrop(ctx, req.SourceType, req.SourceID, "denied")
		return RelayResult{Accepted: false, Reason: "denied"}, errors.New("invalid notification source")
	}
	if r.SourceAllowed != nil && !r.SourceAllowed(req.SourceType, req.SourceID) {
		r.droppedDenied.Add(1)
		r.auditDrop(ctx, req.SourceType, req.SourceID, "denied")
		return RelayResult{Accepted: false, Reason: "denied"}, errors.New("notification source not permitted")
	}
	if len(req.Title)+len(req.Body) > maxRelayInputBytes {
		r.droppedSize.Add(1)
		r.auditDrop(ctx, req.SourceType, req.SourceID, "size_limit")
		return RelayResult{Accepted: false, Reason: "size_limit"}, errors.New("notification exceeds maximum size")
	}
	if !r.allowRate(req.SourceType + ":" + req.SourceID) {
		r.droppedRate.Add(1)
		r.auditDrop(ctx, req.SourceType, req.SourceID, "rate_limit")
		return RelayResult{Accepted: false, Reason: "rate_limit"}, errors.New("notification rate limit exceeded")
	}

	title, cutTitle := truncateUTF8(req.Title, appMaxTitle)
	body, cutBody := truncateUTF8(req.Body, appMaxNotifyBody)
	sev := req.Severity
	if sev == "" {
		sev = "info"
	}

	msg := notify.Message{
		Event: notify.EventRelay,
		Kind:  "relay." + req.SourceType,
		Texts: map[string]notify.Text{
			notify.LangEN: {Subject: fmt.Sprintf("[%s] %s", req.SourceID, title), Body: body},
			notify.LangIT: {Subject: fmt.Sprintf("[%s] %s", req.SourceID, title), Body: body},
		},
		Payload: map[string]any{
			"source_type": req.SourceType,
			"source_id":   req.SourceID,
			"severity":    sev,
			"category":    req.Category,
		},
	}

	r.mu.Lock()
	chIDs := append([]string(nil), r.SourceChannels[req.SourceType+":"+req.SourceID]...)
	r.mu.Unlock()

	if err := r.Dispatcher.SendToChannels(ctx, chIDs, msg); err != nil {
		return RelayResult{Accepted: false, Reason: "unavailable"}, err
	}
	r.delivered.Add(1)
	return RelayResult{Accepted: true, Truncated: cutTitle || cutBody}, nil
}

func (r *NotificationRelay) allowRate(key string) bool {
	now := r.Now()
	limit := r.RateLimit
	if limit <= 0 {
		limit = defaultRelayRateLimit
	}
	win := r.RateWindow
	if win <= 0 {
		win = defaultRelayRateWindow
	}
	cutoff := now.Add(-win)

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rates == nil {
		r.rates = map[string][]time.Time{}
	}
	if _, exists := r.rates[key]; !exists && len(r.rates) >= maxRelaySourceTracked {
		return false
	}
	prev := r.rates[key]
	kept := prev[:0]
	for _, t := range prev {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= limit {
		r.rates[key] = kept
		return false
	}
	r.rates[key] = append(kept, now)
	return true
}

func (r *NotificationRelay) auditDrop(ctx context.Context, sourceType, sourceID, reason string) {
	if r.OnDrop != nil {
		r.OnDrop(ctx, sourceType, sourceID, reason)
	}
}

// PublishNotification handles the node mTLS notification relay RPC (#729).
func (s *agentServer) PublishNotification(ctx context.Context, req *agentv1.PublishNotificationRequest) (*agentv1.PublishNotificationResponse, error) {
	who, ok := identityFrom(ctx)
	if !ok || who.ID == "" {
		return nil, status.Error(codes.Unauthenticated, "node identity required")
	}
	return s.publishNodeNotification(ctx, who.ID, req), nil
}

func (s *agentServer) publishNodeNotification(ctx context.Context, nodeID string, req *agentv1.PublishNotificationRequest) *agentv1.PublishNotificationResponse {
	if s.notifyRelay == nil {
		return &agentv1.PublishNotificationResponse{Accepted: false, Reason: "unavailable"}
	}
	res, _ := s.notifyRelay.Publish(ctx, RelayRequest{
		SourceType: "node",
		SourceID:   nodeID,
		Title:      req.GetTitle(),
		Body:       req.GetBody(),
		Severity:   req.GetSeverity(),
		Category:   req.GetCategory(),
	})
	return &agentv1.PublishNotificationResponse{
		Accepted:  res.Accepted,
		Reason:    res.Reason,
		Truncated: res.Truncated,
	}
}
