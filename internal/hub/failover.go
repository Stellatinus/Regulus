package hub

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
)

// FailoverConfig configures failure detection and Policy B activation on a
// redundant hub (docs/decisions/redundancy/failover/0108-failure-detection-terms-and-split-brain.md).
type FailoverConfig struct {
	OutageTime   time.Duration
	ReportWindow time.Duration
	HoldDown     time.Duration
	Automatic    bool
}

// DefaultFailoverConfig returns the conservative defaults of decision 0108.
func DefaultFailoverConfig() FailoverConfig {
	return FailoverConfig{
		OutageTime:   60 * time.Second,
		ReportWindow: 30 * time.Second,
		HoldDown:     5 * time.Minute,
		Automatic:    true,
	}
}

func (c FailoverConfig) withDefaults() FailoverConfig {
	d := DefaultFailoverConfig()
	if c.OutageTime <= 0 {
		c.OutageTime = d.OutageTime
	}
	if c.ReportWindow <= 0 {
		c.ReportWindow = d.ReportWindow
	}
	if c.HoldDown <= 0 {
		c.HoldDown = d.HoldDown
	}
	return c
}

// FailoverDecision is the outcome of one evaluation or manual override (#1088).
type FailoverDecision struct {
	Activated  bool      `json:"activated"`
	NewTerm    uint64    `json:"new_term"`
	Reason     string    `json:"reason"`
	At         time.Time `json:"at"`
	YesVotes   int       `json:"yes_votes"`
	TotalNodes int       `json:"total_nodes"`
}

// FailoverStatus is the observability snapshot of the detector (#1088, UX-2).
type FailoverStatus struct {
	Term               uint64            `json:"term"`
	ActiveHubID        string            `json:"active_hub_id,omitempty"`
	Fenced             bool              `json:"fenced"`
	SecondsSinceChange int64             `json:"seconds_since_change"`
	ReportingAgents    int               `json:"reporting_agents"`
	RefusedLowerTerms  uint64            `json:"refused_lower_terms"`
	Conflicts          uint64            `json:"conflicts"`
	LastDecision       *FailoverDecision `json:"last_decision,omitempty"`
}

// FailoverDetector tracks the redundant hub's channel health, signed agent
// unreachable reports, hold-down timer, and Policy B majority rule (#1088).
type FailoverDetector struct {
	mu           sync.Mutex
	cfg          FailoverConfig
	hubID        string
	activeHubID  string
	term         uint64
	higherTerm   uint64
	fenced       bool
	lastChange   time.Time
	outageStart  time.Time
	reports      map[string]time.Time // agentID -> reportedAt (bounded to registered nodes)
	refusedLower uint64
	conflicts    uint64
	lastDecision *FailoverDecision

	onAudit  func(event, detail string)
	onNotify func(reason string, term uint64, yes, total int)
}

// NewFailoverDetector creates a detector for hubID starting at term.
func NewFailoverDetector(hubID, activeHubID string, term uint64, cfg FailoverConfig) *FailoverDetector {
	return &FailoverDetector{
		cfg:         cfg.withDefaults(),
		hubID:       hubID,
		activeHubID: activeHubID,
		term:        term,
		reports:     map[string]time.Time{},
	}
}

// RecordChannelHeartbeat marks the replication channel as healthy at now,
// clearing any active outage timer and stale agent reports.
func (d *FailoverDetector) RecordChannelHeartbeat(now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.outageStart = time.Time{}
	clear(d.reports)
}

// RecordChannelFailure marks the replication channel as unreachable at now.
func (d *FailoverDetector) RecordChannelFailure(now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.outageStart.IsZero() {
		d.outageStart = now
	}
}

// RecordAgentReport records an agent's report that the active hub is
// unreachable. Reports with a lower term are refused and counted; reports with
// a higher term fence this hub (NODE-2).
func (d *FailoverDetector) RecordAgentReport(agentID string, term uint64, now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if agentID == "" {
		return false
	}
	if term < d.term {
		d.refusedLower++
		return false
	}
	if term > d.term {
		d.fenced = true
		if term > d.higherTerm {
			d.higherTerm = term
		}
		return false
	}
	if len(d.reports) >= 4096 {
		// Bound cardinality (ENG-6): only accept updates for known or unexpired.
		for k, at := range d.reports {
			if now.Sub(at) > d.cfg.ReportWindow {
				delete(d.reports, k)
			}
		}
		if len(d.reports) >= 4096 {
			return false
		}
	}
	d.reports[agentID] = now
	return true
}

// RecordHigherTerm fences this hub upon learning of a strictly higher term.
func (d *FailoverDetector) RecordHigherTerm(term uint64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if term > d.term {
		d.fenced = true
		if term > d.higherTerm {
			d.higherTerm = term
		}
	}
}

// RecordConflict records a same-term different-hub-id conflict (NODE-2).
func (d *FailoverDetector) RecordConflict() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.conflicts++
}

// Evaluate checks Policy B against registeredAgents (non-revoked agent IDs in
// the replicated registry) at now. It returns the decision and updates term if
// activated.
func (d *FailoverDetector) Evaluate(now time.Time, registeredAgents []string) FailoverDecision {
	d.mu.Lock()
	defer d.mu.Unlock()

	// Total voters = registered non-revoked agents + this redundant hub.
	total := len(registeredAgents) + 1
	regSet := make(map[string]bool, len(registeredAgents))
	for _, id := range registeredAgents {
		regSet[id] = true
	}

	// Count fresh reports within ReportWindow from registered agents.
	agentYes := 0
	for id, at := range d.reports {
		if !regSet[id] || now.Sub(at) > d.cfg.ReportWindow {
			delete(d.reports, id)
			continue
		}
		agentYes++
	}
	ownFailed := !d.outageStart.IsZero() && now.Sub(d.outageStart) >= d.cfg.OutageTime
	yes := agentYes
	if ownFailed {
		yes++
	}

	decide := func(activated bool, reason string) FailoverDecision {
		dec := FailoverDecision{
			Activated:  activated,
			NewTerm:    d.term,
			Reason:     reason,
			At:         now,
			YesVotes:   yes,
			TotalNodes: total,
		}
		d.lastDecision = &dec
		if d.onAudit != nil {
			ev := "failover_standby"
			if activated {
				ev = "failover_activated"
			}
			d.onAudit(ev, reason)
		}
		if !activated && d.onNotify != nil {
			d.onNotify(reason, d.term, yes, total)
		}
		return dec
	}

	if d.fenced {
		return decide(false, "fenced")
	}
	if !ownFailed {
		return decide(false, "active_hub_reachable")
	}
	if !d.cfg.Automatic {
		return decide(false, "automatic_disabled")
	}
	if !d.lastChange.IsZero() && now.Sub(d.lastChange) < d.cfg.HoldDown {
		return decide(false, "hold_down")
	}
	if yes*2 == total {
		return decide(false, "tie")
	}
	if yes*2 < total {
		return decide(false, "no_majority")
	}

	d.term++
	d.activeHubID = d.hubID
	d.lastChange = now
	return decide(true, "majority")
}

// ManualOverride forces activation by raising the term, ignoring hold-down and
// majority, but never ignoring a higher term already seen (NODE-2, SEC-4).
func (d *FailoverDetector) ManualOverride(now time.Time, actor string) (FailoverDecision, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fenced {
		dec := FailoverDecision{Activated: false, NewTerm: d.term, Reason: "fenced", At: now}
		d.lastDecision = &dec
		if d.onAudit != nil {
			d.onAudit("failover_override_refused", "fenced")
		}
		return dec, false
	}
	d.term++
	d.activeHubID = d.hubID
	d.lastChange = now
	dec := FailoverDecision{Activated: true, NewTerm: d.term, Reason: "manual_override", At: now}
	d.lastDecision = &dec
	if d.onAudit != nil {
		d.onAudit("failover_manual_override", "actor="+actor)
	}
	return dec, true
}

// Status returns the current observability snapshot at now.
func (d *FailoverDetector) Status(now time.Time) FailoverStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	var since int64
	if !d.lastChange.IsZero() {
		since = int64(now.Sub(d.lastChange).Seconds())
	}
	var last *FailoverDecision
	if d.lastDecision != nil {
		cp := *d.lastDecision
		last = &cp
	}
	return FailoverStatus{
		Term:               d.term,
		ActiveHubID:        d.activeHubID,
		Fenced:             d.fenced,
		SecondsSinceChange: since,
		ReportingAgents:    len(d.reports),
		RefusedLowerTerms:  d.refusedLower,
		Conflicts:          d.conflicts,
		LastDecision:       last,
	}
}

func (h *Hub) handleFailoverStatus(w http.ResponseWriter, r *http.Request) {
	if h.failover == nil {
		writeJSONBody(w, http.StatusOK, FailoverStatus{})
		return
	}
	writeJSONBody(w, http.StatusOK, h.failover.Status(time.Now()))
}

func (h *Hub) handleFailoverOverride(w http.ResponseWriter, r *http.Request) {
	if h.failover == nil {
		writeJSONErrorCode(w, http.StatusConflict, "failover detector is not configured", "failover_unavailable")
		return
	}
	user, _ := auth.UserFrom(r.Context())
	dec, ok := h.failover.ManualOverride(time.Now(), user.Username)
	if !ok {
		writeJSONErrorCode(w, http.StatusConflict, "a higher term has already been seen", "failover_fenced")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(dec)
}
