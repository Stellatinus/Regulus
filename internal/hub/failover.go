package hub

// The activation rule of the redundant hub, policy B (#1088,
// docs/decisions/redundancy/failover/0108-failure-detection-terms-and-split-brain.md).
//
// The hub builds a FailoverDetector when the node has a stable hub identity
// (failover_wiring.go), but detection is NOT wired: nothing in production calls
// RecordReplicationPing or FailoverReportVerifier, and the agent protocol has no
// report yet. Whoever wires it must call RecordAgentReport only with the agent
// id of the authenticated connection, for a report whose signature and
// freshness were verified (any higher term fences this hub for good), and have
// fencing (#1089) and the harness (#1090) in place first.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
)

// maxFailoverReports bounds the reports kept in memory (ENG-6). Over it a new
// reporter is refused, which can only keep the hub in standby.
const maxFailoverReports = 4096

// maxFailoverNonces bounds the replay-protection nonce cache in memory (ENG-6).
const maxFailoverNonces = 8192

// FailoverConfig configures failure detection and Policy B activation.
type FailoverConfig struct {
	OutageTime   time.Duration
	ReportWindow time.Duration
	HoldDown     time.Duration
	// Automatic is off in the zero value: only DefaultFailoverConfig turns it on.
	Automatic  bool
	FlapLimit  int
	FlapWindow time.Duration
}

// DefaultFailoverConfig returns the conservative defaults of decision 0108.
func DefaultFailoverConfig() FailoverConfig {
	return FailoverConfig{
		OutageTime:   60 * time.Second,
		ReportWindow: 30 * time.Second,
		HoldDown:     5 * time.Minute,
		Automatic:    true,
		FlapLimit:    3,
		FlapWindow:   time.Hour,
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
	if c.FlapLimit <= 0 {
		c.FlapLimit = d.FlapLimit
	}
	if c.FlapWindow <= 0 {
		c.FlapWindow = d.FlapWindow
	}
	return c
}

// FailoverState is what must survive a restart (NODE-6).
type FailoverState struct {
	Term        uint64      `json:"term"`
	ActiveHubID string      `json:"active_hub_id,omitempty"`
	HigherTerm  uint64      `json:"higher_term,omitempty"` // above Term: this hub is fenced
	LastChange  time.Time   `json:"last_change,omitzero"`  // starts the hold-down
	ChangeTimes []time.Time `json:"change_times,omitempty"`
	Unstable    bool        `json:"unstable,omitempty"`
}

// FailoverDecision is the outcome of one evaluation or manual override.
type FailoverDecision struct {
	Activated  bool      `json:"activated"`
	NewTerm    uint64    `json:"new_term"`
	Reason     string    `json:"reason"`
	At         time.Time `json:"at"`
	YesVotes   int       `json:"yes_votes"`
	TotalNodes int       `json:"total_nodes"`
}

// FailoverStatus is the observability snapshot of the detector (UX-2).
type FailoverStatus struct {
	Term               uint64            `json:"term"`
	ActiveHubID        string            `json:"active_hub_id,omitempty"`
	Fenced             bool              `json:"fenced"`
	Unstable           bool              `json:"unstable"`
	Automatic          bool              `json:"automatic"`
	SecondsSinceChange *int64            `json:"seconds_since_change,omitempty"` // nil: never changed
	ReportingAgents    int               `json:"reporting_agents"`
	Voters             int               `json:"voters"`
	RefusedLowerTerms  uint64            `json:"refused_lower_terms"`
	Conflicts          uint64            `json:"conflicts"`
	LastDecision       *FailoverDecision `json:"last_decision,omitempty"`
}

// FailoverDetector tracks the redundant hub's channel health, the agents'
// unreachable reports, the hold-down and the Policy B majority rule.
type FailoverDetector struct {
	mu    sync.Mutex
	cfg   FailoverConfig
	hubID string
	st    FailoverState
	save  func(FailoverState) error
	// commit, if set, persists a term change instead of save.
	commit       func(prev, next FailoverState) error
	outageStart  time.Time
	reports      map[string]time.Time // agent id -> received at
	voters       int
	refusedLower uint64
	conflicts    uint64
	lastDecision *FailoverDecision
	// conflictAudited keeps one audit entry per term (ENG-6).
	conflictAudited bool

	onAudit  func(ctx context.Context, actor, event, detail string)
	onNotify func(reason string, term uint64, yes, total int)
}

// NewFailoverDetector creates a detector for hubID from the persisted state.
// save writes the state durably; without it the detector never activates.
func NewFailoverDetector(hubID string, st FailoverState, cfg FailoverConfig, save func(FailoverState) error) *FailoverDetector {
	return &FailoverDetector{
		cfg:     cfg.withDefaults(),
		hubID:   hubID,
		st:      st,
		save:    save,
		reports: map[string]time.Time{},
	}
}

// SetHooks sets optional audit and notification callbacks on the detector.
func (d *FailoverDetector) SetHooks(onAudit func(ctx context.Context, actor, event, detail string), onNotify func(reason string, term uint64, yes, total int)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.onAudit = onAudit
	d.onNotify = onNotify
}

// RecordChannelHeartbeat marks the replication channel as healthy, clearing the
// outage timer and the agents' reports.
func (d *FailoverDetector) RecordChannelHeartbeat() {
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

// RecordAgentReport records that an agent cannot reach the active hub. A report
// with a lower term is refused and counted; one with a higher term fences this
// hub (NODE-2). One at this term that names another active hub is a conflict: it
// is recorded and the agent does not count (decision 0108, section 1). The
// caller authenticates and verifies the report first.
func (d *FailoverDetector) RecordAgentReport(agentID, observedHubID string, term uint64, now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if agentID == "" {
		return false
	}
	if term < d.st.Term {
		d.refusedLower++
		return false
	}
	if term > d.st.Term {
		d.fence(term)
		return false
	}
	if d.st.ActiveHubID != "" && observedHubID != d.st.ActiveHubID {
		d.conflicts++
		delete(d.reports, agentID)
		if !d.conflictAudited {
			d.conflictAudited = true
			d.audit("failover_conflict", fmt.Sprintf("term=%d agent=%s", term, agentID))
		}
		return false
	}
	if _, known := d.reports[agentID]; !known && len(d.reports) >= maxFailoverReports {
		d.dropStale(now)
		if len(d.reports) >= maxFailoverReports {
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
	if term > d.st.Term {
		d.fence(term)
	}
}

// fence takes effect at once, even if it cannot be saved: that only makes this
// hub do less. The caller holds mu.
func (d *FailoverDetector) fence(term uint64) {
	if term <= d.st.HigherTerm {
		return
	}
	d.st.HigherTerm = term
	err := errors.New("no term store")
	if d.save != nil {
		err = d.save(d.st)
	}
	detail := fmt.Sprintf("term=%d higher_term=%d", d.st.Term, term)
	if err != nil {
		detail += " not_saved"
	}
	d.audit("failover_fenced", detail)
}

func (d *FailoverDetector) fenced() bool { return d.st.HigherTerm > d.st.Term }

func (d *FailoverDetector) dropStale(now time.Time) {
	for id, at := range d.reports {
		if now.Sub(at) > d.cfg.ReportWindow {
			delete(d.reports, id)
		}
	}
}

// RecordConflict records a same-term, different-hub-id conflict (NODE-2).
func (d *FailoverDetector) RecordConflict() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.conflicts++
}

// Evaluate applies Policy B against registeredAgents (the ids of the agents not
// revoked in the replicated registry) at now.
func (d *FailoverDetector) Evaluate(now time.Time, registeredAgents []string) FailoverDecision {
	d.mu.Lock()
	defer d.mu.Unlock()

	// Voters are the registered agents and this hub, each counted once.
	voters := make(map[string]bool, len(registeredAgents))
	for _, id := range registeredAgents {
		if id != "" && id != d.hubID {
			voters[id] = true
		}
	}
	total := len(voters) + 1
	d.voters = total

	d.dropStale(now)
	agentYes := 0
	for id := range d.reports {
		if voters[id] {
			agentYes++
		}
	}
	var down time.Duration
	if !d.outageStart.IsZero() {
		down = now.Sub(d.outageStart)
	}
	ownFailed := !d.outageStart.IsZero() && down >= d.cfg.OutageTime
	yes := agentYes
	if ownFailed {
		yes++
	}

	var reason string
	switch {
	case d.fenced():
		reason = "fenced"
	case d.st.ActiveHubID == d.hubID:
		reason = "already_active"
	case !ownFailed:
		reason = "active_hub_reachable"
	case !d.cfg.Automatic:
		reason = "automatic_disabled"
	case d.st.Unstable:
		reason = "unstable"
	case !d.st.LastChange.IsZero() && now.Sub(d.st.LastChange) < d.cfg.HoldDown:
		reason = "hold_down"
	case down < d.cfg.OutageTime+d.cfg.ReportWindow:
		reason = "collecting_reports"
	case yes*2 == total:
		reason = "tie"
	// This hub's own view is never enough alone, even with no agent registered.
	case yes*2 < total || agentYes == 0:
		reason = "no_majority"
	case !d.raise(now):
		reason = "term_not_saved"
	default:
		reason = "majority"
	}

	dec := FailoverDecision{
		Activated:  reason == "majority",
		NewTerm:    d.st.Term,
		Reason:     reason,
		At:         now,
		YesVotes:   yes,
		TotalNodes: total,
	}
	// Audit and notify when the outcome changes, not on every evaluation (ENG-6).
	changed := d.lastDecision == nil || d.lastDecision.Reason != reason
	d.lastDecision = &dec
	if !changed {
		return dec
	}
	detail := fmt.Sprintf("reason=%s term=%d yes=%d total=%d", reason, d.st.Term, yes, total)
	if dec.Activated {
		d.audit("failover_activated", detail)
		d.notify("activated", d.st.Term, yes, total)
		return dec
	}
	d.audit("failover_standby", detail)
	if ownFailed && reason != "collecting_reports" {
		d.notify(reason, d.st.Term, yes, total)
	}
	return dec
}

// raise makes this hub the active one at the next term. The term is saved
// before anything changes (decision 0108, section 1). The caller holds mu.
func (d *FailoverDetector) raise(now time.Time) bool {
	if d.save == nil || d.st.Term == math.MaxUint64 {
		return false
	}
	next := d.st
	next.Term++
	next.ActiveHubID = d.hubID
	next.LastChange = now

	cutoff := now.Add(-d.cfg.FlapWindow)
	kept := make([]time.Time, 0, len(d.st.ChangeTimes)+1)
	for _, t := range d.st.ChangeTimes {
		if !t.Before(cutoff) {
			kept = append(kept, t)
		}
	}
	kept = append(kept, now)
	if maxKeep := d.cfg.FlapLimit + 1; maxKeep > 0 && len(kept) > maxKeep {
		kept = kept[len(kept)-maxKeep:]
	}
	next.ChangeTimes = kept
	wasUnstable := d.st.Unstable
	if len(kept) > d.cfg.FlapLimit {
		next.Unstable = true
	}

	var err error
	if d.commit != nil {
		err = d.commit(d.st, next)
	} else {
		err = d.save(next)
	}
	if err != nil {
		return false
	}
	d.st = next
	d.conflictAudited = false
	d.outageStart = time.Time{}
	clear(d.reports)
	if next.Unstable && !wasUnstable {
		d.audit("failover_unstable", fmt.Sprintf("term=%d changes=%d", next.Term, len(kept)))
		d.notify("unstable", next.Term, 0, d.voters)
	}
	return true
}

// audit records what the detector did by itself.
func (d *FailoverDetector) audit(event, detail string) {
	d.auditAs(context.Background(), auth.SystemActor, event, detail)
}

func (d *FailoverDetector) auditAs(ctx context.Context, actor, event, detail string) {
	if d.onAudit != nil {
		d.onAudit(ctx, actor, event, detail)
	}
}

func (d *FailoverDetector) notify(reason string, term uint64, yes, total int) {
	if d.onNotify != nil {
		d.onNotify(reason, term, yes, total)
	}
}

// ManualOverride activates by raising the term, ignoring hold-down and majority
// but never a higher term already seen (NODE-2). The caller does the step-up
// (SEC-4).
func (d *FailoverDetector) ManualOverride(ctx context.Context, now time.Time, actor string) (FailoverDecision, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var reason string
	switch {
	case d.fenced():
		reason = "fenced"
	case d.st.ActiveHubID == d.hubID:
		reason = "already_active"
	case !d.raise(now):
		reason = "term_not_saved"
	default:
		reason = "manual_override"
	}
	ok := reason == "manual_override"
	dec := FailoverDecision{Activated: ok, NewTerm: d.st.Term, Reason: reason, At: now}
	d.lastDecision = &dec
	event := "failover_override_refused"
	if ok {
		event = "failover_manual_override"
	}
	d.auditAs(ctx, actor, event, fmt.Sprintf("reason=%s term=%d", reason, d.st.Term))
	if ok {
		d.notify(reason, d.st.Term, 0, 0)
	}
	return dec, ok
}

// ClearUnstable clears the flapping-unstable flag so automatic failover can
// resume once the administrator has resolved the underlying fault.
func (d *FailoverDetector) ClearUnstable(ctx context.Context, now time.Time, actor string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.st.Unstable {
		return true
	}
	next := d.st
	next.Unstable = false
	next.ChangeTimes = nil
	if d.save == nil || d.save(next) != nil {
		return false
	}
	d.st = next
	d.auditAs(ctx, actor, "failover_unstable_cleared", fmt.Sprintf("term=%d at=%s", next.Term, now.UTC().Format(time.RFC3339)))
	return true
}

// State returns a copy of the detector's persisted state.
func (d *FailoverDetector) State() FailoverState {
	d.mu.Lock()
	defer d.mu.Unlock()
	cp := d.st
	if len(d.st.ChangeTimes) > 0 {
		cp.ChangeTimes = append([]time.Time(nil), d.st.ChangeTimes...)
	}
	return cp
}

// Status returns the current observability snapshot at now.
func (d *FailoverDetector) Status(now time.Time) FailoverStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.dropStale(now)
	s := FailoverStatus{
		Term:              d.st.Term,
		ActiveHubID:       d.st.ActiveHubID,
		Fenced:            d.fenced(),
		Unstable:          d.st.Unstable,
		Automatic:         d.cfg.Automatic,
		ReportingAgents:   len(d.reports),
		Voters:            d.voters,
		RefusedLowerTerms: d.refusedLower,
		Conflicts:         d.conflicts,
	}
	if !d.st.LastChange.IsZero() {
		since := int64(now.Sub(d.st.LastChange).Seconds())
		s.SecondsSinceChange = &since
	}
	if d.lastDecision != nil {
		cp := *d.lastDecision
		s.LastDecision = &cp
	}
	return s
}
