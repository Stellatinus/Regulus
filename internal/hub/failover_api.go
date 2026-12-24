package hub

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
)

// FailoverControl serves the failover status and manual override API (#1088).
type FailoverControl interface {
	FailoverStatus(now time.Time) (FailoverStatus, bool)
	FailoverManualOverride(now time.Time, actor string) (FailoverDecision, bool)
	FailoverClearUnstable(now time.Time, actor string) bool
}

// FailoverStatus returns the current failover detector snapshot.
func (h *Hub) FailoverStatus(now time.Time) (FailoverStatus, bool) {
	if h == nil || h.failover == nil {
		return FailoverStatus{}, false
	}
	return h.failover.Status(now), true
}

// FailoverManualOverride forces activation on this redundant hub after step-up.
func (h *Hub) FailoverManualOverride(now time.Time, actor string) (FailoverDecision, bool) {
	if h == nil || h.failover == nil {
		return FailoverDecision{Reason: "not_available", At: now}, false
	}
	dec, ok := h.failover.ManualOverride(now, actor)
	if ok {
		h.applyFailoverActivation(dec)
	}
	return dec, ok
}

// FailoverClearUnstable clears the unstable flapping state on this hub.
func (h *Hub) FailoverClearUnstable(now time.Time, actor string) bool {
	if h == nil || h.failover == nil {
		return false
	}
	return h.failover.ClearUnstable(now, actor)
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
	dec, ok := a.ctrl.FailoverManualOverride(time.Now().UTC(), actor)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if !ok {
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
	if !a.ctrl.FailoverClearUnstable(time.Now().UTC(), actor) {
		http.Error(w, "could not persist failover state", http.StatusInternalServerError)
		return
	}
	st, _ := a.ctrl.FailoverStatus(time.Now().UTC())
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(st)
}
