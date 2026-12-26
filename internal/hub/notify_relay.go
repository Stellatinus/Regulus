package hub

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/CodexCircle/Regulus/internal/auth"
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
	relayMaxCategory       = 64
)

// Why a notification was not delivered, for the caller to tell them apart.
var (
	errRelayDenied = errors.New("notification source not permitted")
	errRelaySize   = errors.New("notification exceeds maximum size")
	errRelayRate   = errors.New("notification rate limit exceeded")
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
	DroppedUndone int64 `json:"dropped_undeliverable"` // no channel, or no room
}

// NotificationRelay checks the source, its rate and the size, and hands the
// message to the channels an administrator turned on for relayed notifications
// (the event kind "relay", off by default: SEC-1), so that apps and nodes never
// hold a channel token. Drops are counted and audited (#729).
//
// SourceAllowed and SourceChannels narrow this per source. Nothing sets them
// yet: the hub has no stored per-source list.
type NotificationRelay struct {
	Dispatcher     *notify.Dispatcher
	RateLimit      int
	RateWindow     time.Duration
	Now            func() time.Time
	SourceAllowed  func(sourceType, sourceID string) bool
	SourceChannels map[string][]string
	// OnDrop is told of drops, at most once per source and reason in a
	// RateWindow (SEC-12); dropped is how many there were since the last time.
	OnDrop func(ctx context.Context, sourceType, sourceID, reason string, dropped int)

	mu      sync.Mutex
	rates   map[string][]time.Time
	audited map[string]*relayAudit

	delivered     atomic.Int64
	droppedRate   atomic.Int64
	droppedSize   atomic.Int64
	droppedDenied atomic.Int64
	droppedUndone atomic.Int64
}

// relayAudit is when a source and reason were last audited and what was
// dropped since.
type relayAudit struct {
	at      time.Time
	pending int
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
		DroppedUndone: r.droppedUndone.Load(),
	}
}

// Publish validates, rate-limits, and delivers req through the hub's
// notification dispatcher (#729).
func (r *NotificationRelay) Publish(ctx context.Context, req RelayRequest) (RelayResult, error) {
	if r == nil || r.Dispatcher == nil {
		return RelayResult{Accepted: false, Reason: "unavailable"}, errors.New("notification relay not configured")
	}
	if req.SourceID == "" || (req.SourceType != "app" && req.SourceType != "node" && req.SourceType != "plugin") ||
		(r.SourceAllowed != nil && !r.SourceAllowed(req.SourceType, req.SourceID)) {
		return r.drop(ctx, req, &r.droppedDenied, "denied", errRelayDenied)
	}
	if len(req.Title)+len(req.Body)+len(req.Category)+len(req.Severity) > maxRelayInputBytes {
		return r.drop(ctx, req, &r.droppedSize, "size_limit", errRelaySize)
	}
	key := req.SourceType + ":" + req.SourceID
	if !r.allowRate(key) {
		return r.drop(ctx, req, &r.droppedRate, "rate_limit", errRelayRate)
	}

	// What a source sends is data: one line for what goes in a title, a known
	// severity, and every field bounded.
	title, cutTitle := truncateUTF8(oneLine(req.Title), appMaxTitle)
	body, cutBody := truncateUTF8(req.Body, appMaxNotifyBody)
	category, cutCategory := truncateUTF8(oneLine(req.Category), relayMaxCategory)
	sev := req.Severity
	if sev != notify.LevelWarning && sev != notify.LevelCritical {
		sev = notify.LevelInfo
	}

	text := notify.Text{Subject: fmt.Sprintf("[%s] %s", req.SourceID, title), Body: body}
	msg := notify.Message{
		Event: notify.EventRelay,
		Kind:  "relay." + req.SourceType,
		Level: sev,
		Texts: map[string]notify.Text{notify.LangEN: text, notify.LangIT: text},
		Payload: map[string]any{
			"source_type": req.SourceType,
			"source_id":   req.SourceID,
			"title":       title,
			"body":        body,
			"severity":    sev,
			"category":    category,
		},
	}

	r.mu.Lock()
	chIDs := append([]string(nil), r.SourceChannels[key]...)
	r.mu.Unlock()

	switch err := r.Dispatcher.SendToChannels(ctx, chIDs, msg); {
	case errors.Is(err, notify.ErrNoChannel):
		return r.drop(ctx, req, &r.droppedUndone, "no_channel", err)
	case errors.Is(err, notify.ErrBusy):
		return r.drop(ctx, req, &r.droppedUndone, "unavailable", err)
	case err != nil:
		return RelayResult{Reason: "unavailable"}, err
	}
	r.delivered.Add(1)
	return RelayResult{Accepted: true, Truncated: cutTitle || cutBody || cutCategory}, nil
}

// oneLine replaces control characters, line breaks included, with spaces.
func oneLine(s string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		return c
	}, s)
}

func (r *NotificationRelay) drop(ctx context.Context, req RelayRequest, counter *atomic.Int64, reason string, err error) (RelayResult, error) {
	counter.Add(1)
	if n := r.dueAudit(req.SourceType + ":" + req.SourceID + ":" + reason); n > 0 && r.OnDrop != nil {
		r.OnDrop(context.WithoutCancel(ctx), req.SourceType, req.SourceID, reason, n)
	}
	return RelayResult{Reason: reason}, err
}

// dueAudit counts one drop under key and returns how many to audit now: zero
// when this key was audited less than a window ago, or when too many sources
// are dropping to track one more (ENG-6).
func (r *NotificationRelay) dueAudit(key string) int {
	now := r.Now()
	win := r.window()
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.audited[key]
	if e == nil {
		if r.audited == nil {
			r.audited = map[string]*relayAudit{}
		}
		if len(r.audited) >= maxRelaySourceTracked {
			for k, old := range r.audited {
				if now.Sub(old.at) >= win {
					delete(r.audited, k)
				}
			}
			if len(r.audited) >= maxRelaySourceTracked {
				return 0
			}
		}
		e = &relayAudit{}
		r.audited[key] = e
	}
	e.pending++
	if !e.at.IsZero() && now.Sub(e.at) < win {
		return 0
	}
	n := e.pending
	e.at, e.pending = now, 0
	return n
}

func (r *NotificationRelay) window() time.Duration {
	if r.RateWindow <= 0 {
		return defaultRelayRateWindow
	}
	return r.RateWindow
}

func (r *NotificationRelay) allowRate(key string) bool {
	now := r.Now()
	limit := r.RateLimit
	if limit <= 0 {
		limit = defaultRelayRateLimit
	}
	cutoff := now.Add(-r.window())

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rates == nil {
		r.rates = map[string][]time.Time{}
	}
	if _, exists := r.rates[key]; !exists && len(r.rates) >= maxRelaySourceTracked {
		// Expire the idle sources before refusing a newcomer.
		for k, times := range r.rates {
			if len(times) == 0 || !times[len(times)-1].After(cutoff) {
				delete(r.rates, k)
			}
		}
		if len(r.rates) >= maxRelaySourceTracked {
			return false
		}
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

// recordRelayDrop writes the audit event of dropped relay notifications: who
// and why, never what was said (SEC-12).
func (h *Hub) recordRelayDrop(ctx context.Context, sourceType, sourceID, reason string, dropped int) {
	if h.auth == nil {
		return
	}
	h.auth.RecordCode(ctx, sourceType+":"+sourceID, auth.EventNotifyRelayDropped, sourceID,
		fmt.Sprintf("%d notification(s) dropped: %s", dropped, reason),
		auth.CodeNotifyRelayDropped, "reason", reason, "count", strconv.Itoa(dropped))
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
