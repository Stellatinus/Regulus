package plugin

import (
	"context"
	"net"
	"sync"
	"time"

	"google.golang.org/grpc"

	pluginv1 "github.com/Stellatinus/Regulus/sdk/gen/regulus/plugin/v1"
)

// NotifyRelayFunc forwards an allowed plugin notification to the hub's
// notification relay (#717).
type NotifyRelayFunc func(ctx context.Context, pluginID, title, body, severity, category string) (accepted bool, reason string, truncated bool)

// NotifyDropAuditFunc records an audit entry when a plugin notification is
// dropped for breaking a limit or category allowlist (#717, SEC-12).
type NotifyDropAuditFunc func(ctx context.Context, pluginID, reason, category string)

// HostNotifyServer serves PluginHostService for one plugin, enforcing its
// manifest's declared categories and max_per_hour limit on the host side (#717).
//
// Nothing builds or serves it yet: no host socket is created, plugins do not get
// REGULUS_HOST_SOCKET and no notification is delivered. Wiring it must also
// check who connects to the socket (SEC-1).
type HostNotifyServer struct {
	pluginv1.UnimplementedPluginHostServiceServer

	pluginID   string
	spec       *NotificationsSpec
	now        func() time.Time
	relay      NotifyRelayFunc
	onDrop     NotifyDropAuditFunc
	onCall     func(ctx context.Context, pluginID, op string, allowed bool)
	onEffect   func(ctx context.Context, pluginID, op, targetID, inverseOp string)
	mu         sync.Mutex
	timestamps []time.Time
}

// NewHostNotifyServer creates a host-side notification enforcer for pluginID.
func NewHostNotifyServer(pluginID string, spec *NotificationsSpec, relay NotifyRelayFunc, onDrop NotifyDropAuditFunc) *HostNotifyServer {
	return &HostNotifyServer{
		pluginID: pluginID,
		spec:     spec,
		now:      time.Now,
		relay:    relay,
		onDrop:   onDrop,
	}
}

// SetMediationHooks attaches optional Host API call counter and effect-record
// callbacks (#1128). Neither callback receives notification titles or bodies (SEC-12).
func (s *HostNotifyServer) SetMediationHooks(
	onCall func(ctx context.Context, pluginID, op string, allowed bool),
	onEffect func(ctx context.Context, pluginID, op, targetID, inverseOp string),
) {
	s.onCall = onCall
	s.onEffect = onEffect
}

// ServeUnix listens on a Unix domain socket at sockPath and serves PluginHostService
// until ctx is cancelled.
func (s *HostNotifyServer) ServeUnix(ctx context.Context, sockPath string) error {
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return err
	}
	srv := grpc.NewServer()
	pluginv1.RegisterPluginHostServiceServer(srv, s)
	go func() {
		<-ctx.Done()
		srv.GracefulStop()
	}()
	return srv.Serve(ln)
}

// Notify validates the category allowlist and host-enforced hourly rate limit
// before forwarding to the hub relay (#717, #1128).
func (s *HostNotifyServer) Notify(ctx context.Context, req *pluginv1.HostNotifyRequest) (*pluginv1.HostNotifyResponse, error) {
	if s.spec == nil {
		s.recordCall(ctx, false)
		s.auditDrop(ctx, "denied", req.GetCategory())
		return &pluginv1.HostNotifyResponse{Accepted: false, Reason: "denied"}, nil
	}
	cat := req.GetCategory()
	allowed := false
	for _, c := range s.spec.Categories {
		if c == cat {
			allowed = true
			break
		}
	}
	if !allowed {
		s.recordCall(ctx, false)
		s.auditDrop(ctx, "denied", cat)
		return &pluginv1.HostNotifyResponse{Accepted: false, Reason: "denied"}, nil
	}

	limit := s.spec.MaxPerHour
	if limit <= 0 {
		limit = DefaultPluginNotifyPerHour
	}
	now := s.now()
	cutoff := now.Add(-time.Hour)

	s.mu.Lock()
	kept := s.timestamps[:0]
	for _, ts := range s.timestamps {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= limit {
		s.timestamps = kept
		s.mu.Unlock()
		s.recordCall(ctx, false)
		s.auditDrop(ctx, "rate_limit", cat)
		return &pluginv1.HostNotifyResponse{Accepted: false, Reason: "rate_limit"}, nil
	}
	s.timestamps = append(kept, now)
	s.mu.Unlock()

	if s.relay == nil {
		s.recordCall(ctx, false)
		return &pluginv1.HostNotifyResponse{Accepted: false, Reason: "unavailable"}, nil
	}
	s.recordCall(ctx, true)
	accepted, reason, truncated := s.relay(ctx, s.pluginID, req.GetTitle(), req.GetBody(), req.GetSeverity(), cat)
	if accepted {
		if s.onEffect != nil {
			s.onEffect(ctx, s.pluginID, "notify.send", cat, "")
		}
	} else if reason != "" {
		s.auditDrop(ctx, reason, cat)
	}
	return &pluginv1.HostNotifyResponse{
		Accepted:  accepted,
		Reason:    reason,
		Truncated: truncated,
	}, nil
}

func (s *HostNotifyServer) recordCall(ctx context.Context, allowed bool) {
	if s.onCall != nil {
		s.onCall(ctx, s.pluginID, "notify.send", allowed)
	}
}

func (s *HostNotifyServer) auditDrop(ctx context.Context, reason, category string) {
	if s.onDrop != nil {
		s.onDrop(ctx, s.pluginID, reason, category)
	}
}
