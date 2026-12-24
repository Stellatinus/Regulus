package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
)

// FailoverControl serves the failover status and manual override API (#1088).
type FailoverControl interface {
	FailoverStatus(now time.Time) (FailoverStatus, bool)
	FailoverManualOverride(ctx context.Context, now time.Time, actor string) (FailoverDecision, bool)
	FailoverClearUnstable(ctx context.Context, now time.Time, actor string) bool
}

// FailoverStatus returns the current failover detector snapshot.
func (h *Hub) FailoverStatus(now time.Time) (FailoverStatus, bool) {
	if h == nil || h.failover == nil {
		return FailoverStatus{}, false
	}
	return h.failover.Status(now), true
}

// FailoverManualOverride forces activation on this redundant hub after step-up.
// Any other role is refused (decision 0108, section 3).
func (h *Hub) FailoverManualOverride(ctx context.Context, now time.Time, actor string) (FailoverDecision, bool) {
	refuse := func(target, reason string, term uint64) (FailoverDecision, bool) {
		h.auditFailover(ctx, actor, "failover_override_refused", target, fmt.Sprintf("reason=%s term=%d", reason, term))
		return FailoverDecision{Reason: reason, NewTerm: term, At: now}, false
	}
	if h.failover == nil {
		return refuse("", "not_available", 0)
	}
	if !h.isRedundantHub() {
		return refuse(h.failover.hubID, "not_redundant_hub", h.failover.State().Term)
	}
	return h.failover.ManualOverride(ctx, now, actor)
}

// FailoverClearUnstable clears the unstable flapping state on this hub.
func (h *Hub) FailoverClearUnstable(ctx context.Context, now time.Time, actor string) bool {
	if h == nil || h.failover == nil {
		return false
	}
	return h.failover.ClearUnstable(ctx, now, actor)
}

type failoverAPI struct {
	ctrl FailoverControl
}

func (a failoverAPI) status(w http.ResponseWriter, r *http.Request) {
	if a.ctrl == nil {
		http.Error(w, "failover detector not available", http.StatusServiceUnavailable)
		return
	}
	st, ok := a.ctrl.FailoverStatus(time.Now().UTC())
	if !ok {
		http.Error(w, "failover detector not available", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(st)
}

func (a failoverAPI) override(w http.ResponseWriter, r *http.Request) {
	if a.ctrl == nil {
		http.Error(w, "failover detector not available", http.StatusServiceUnavailable)
		return
	}
	actor := ""
	if u, ok := auth.UserFrom(r.Context()); ok {
		actor = u.Username
	}
	dec, ok := a.ctrl.FailoverManualOverride(r.Context(), time.Now().UTC(), actor)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case ok:
	case dec.Reason == "term_not_saved":
		w.WriteHeader(http.StatusInternalServerError)
	default:
		w.WriteHeader(http.StatusConflict)
	}
	_ = json.NewEncoder(w).Encode(dec)
}

func (a failoverAPI) clearUnstable(w http.ResponseWriter, r *http.Request) {
	if a.ctrl == nil {
		http.Error(w, "failover detector not available", http.StatusServiceUnavailable)
		return
	}
	actor := ""
	if u, ok := auth.UserFrom(r.Context()); ok {
		actor = u.Username
	}
	if !a.ctrl.FailoverClearUnstable(r.Context(), time.Now().UTC(), actor) {
		http.Error(w, "could not persist failover state", http.StatusInternalServerError)
		return
	}
	st, _ := a.ctrl.FailoverStatus(time.Now().UTC())
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(st)
}
