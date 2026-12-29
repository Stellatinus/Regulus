package hub

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"
)

var (
	failoverT0     = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	failoverAgents = []string{"a1", "a2", "a3"} // 4 voters with the redundant hub
)

// newTestDetector is a standby at term 1 whose saved states are kept in saved.
func newTestDetector(st FailoverState, saved *[]FailoverState) *FailoverDetector {
	return NewFailoverDetector("hub2", st, DefaultFailoverConfig(), func(s FailoverState) error {
		*saved = append(*saved, s)
		return nil
	})
}

func standbyState() FailoverState { return FailoverState{Term: 1, ActiveHubID: "hub1"} }

// outage fails the channel at failoverT0 and has the agents report at 80 s; the
// report window ends at 90 s.
func outage(d *FailoverDetector, term uint64, agents ...string) {
	d.RecordChannelFailure(failoverT0)
	for _, id := range agents {
		d.RecordAgentReport(id, "hub1", term, failoverT0.Add(80*time.Second))
	}
}

func at(seconds int) time.Time { return failoverT0.Add(time.Duration(seconds) * time.Second) }

func TestFailoverDetectorPolicyB(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		reporting []string
		agents    []string
		at        time.Time
		reason    string
		term      uint64
	}{
		{"before the outage time", []string{"a1", "a2"}, failoverAgents, at(59), "active_hub_reachable", 1},
		{"still collecting reports", []string{"a1", "a2"}, failoverAgents, at(89), "collecting_reports", 1},
		{"a tie stays standby", []string{"a1"}, failoverAgents, at(90), "tie", 1},
		{"a minority stays standby", nil, failoverAgents, at(90), "no_majority", 1},
		{"a strict majority activates", []string{"a1", "a2"}, failoverAgents, at(90), "majority", 2},
		{"stale reports expire", []string{"a1", "a2"}, failoverAgents, at(111), "no_majority", 1},
		{"own view alone, empty registry", nil, nil, at(90), "no_majority", 1},
		{"unregistered reporters do not count", []string{"x1", "x2", "x3"}, failoverAgents, at(90), "no_majority", 1},
		{"own id is not a second vote", []string{"hub2", "a1"}, []string{"hub2", "a1", "a2", "a3"}, at(90), "tie", 1},
		{"a repeated id is one voter", []string{"a1"}, []string{"a1", "a1"}, at(90), "majority", 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var saved []FailoverState
			d := newTestDetector(standbyState(), &saved)
			outage(d, 1, tc.reporting...)
			dec := d.Evaluate(tc.at, tc.agents)
			if dec.Reason != tc.reason || dec.NewTerm != tc.term || dec.Activated != (tc.reason == "majority") {
				t.Fatalf("unexpected decision: %+v", dec)
			}
			if !dec.Activated && len(saved) != 0 {
				t.Fatalf("a standby saved %+v", saved)
			}
		})
	}
}

func TestFailoverNeedsOwnContactFailure(t *testing.T) {
	t.Parallel()
	var saved []FailoverState
	d := newTestDetector(standbyState(), &saved)
	outage(d, 1, "a1", "a2", "a3")
	d.RecordChannelHeartbeat()
	for _, id := range failoverAgents {
		d.RecordAgentReport(id, "hub1", 1, at(80))
	}
	if dec := d.Evaluate(at(90), failoverAgents); dec.Activated || dec.Reason != "active_hub_reachable" {
		t.Fatalf("activated while the channel is healthy: %+v", dec)
	}
}

func TestFailoverRaisesOnce(t *testing.T) {
	t.Parallel()
	var saved []FailoverState
	d := newTestDetector(standbyState(), &saved)
	var audited []string
	d.onAudit = func(_ context.Context, _, ev, _ string) { audited = append(audited, ev) }
	outage(d, 1, "a1", "a2")
	d.Evaluate(at(90), failoverAgents)

	d.RecordChannelFailure(at(100))
	for _, s := range []int{600, 601} {
		d.RecordAgentReport("a1", "hub2", 2, at(s))
		d.RecordAgentReport("a2", "hub2", 2, at(s))
		if dec := d.Evaluate(at(s), failoverAgents); dec.Activated || dec.Reason != "already_active" || dec.NewTerm != 2 {
			t.Fatalf("an active hub raised the term again: %+v", dec)
		}
	}
	if _, ok := d.ManualOverride(context.Background(), at(602), "admin"); ok {
		t.Fatal("override on the active hub must be refused")
	}
	want := []string{"failover_activated", "failover_standby", "failover_override_refused"}
	if !slices.Equal(audited, want) {
		t.Fatalf("audit = %v, want %v", audited, want)
	}
	if len(saved) != 1 || saved[0].Term != 2 || saved[0].ActiveHubID != "hub2" {
		t.Fatalf("saved = %+v", saved)
	}
}

func TestFailoverHoldDownSurvivesRestart(t *testing.T) {
	t.Parallel()
	var saved []FailoverState
	st := standbyState()
	st.LastChange = at(-60)
	d := newTestDetector(st, &saved)
	outage(d, 1, "a1", "a2")
	var notified string
	d.onNotify = func(reason string, _ uint64, _, _ int) { notified = reason }
	if dec := d.Evaluate(at(90), failoverAgents); dec.Reason != "hold_down" || notified != "hold_down" {
		t.Fatalf("expected hold_down, got %+v (notified=%q)", dec, notified)
	}
	if dec, ok := d.ManualOverride(context.Background(), at(91), "admin"); !ok || dec.NewTerm != 2 {
		t.Fatalf("manual override ignores the hold-down: %+v", dec)
	}
}

func TestFailoverFencing(t *testing.T) {
	t.Parallel()
	var saved []FailoverState
	d := newTestDetector(standbyState(), &saved)
	outage(d, 1, "a1", "a2")
	d.RecordAgentReport("a3", "hub1", 5, at(80))
	if dec := d.Evaluate(at(90), failoverAgents); dec.Activated || dec.Reason != "fenced" {
		t.Fatalf("expected fenced, got %+v", dec)
	}
	if _, ok := d.ManualOverride(context.Background(), at(91), "admin"); ok {
		t.Fatal("manual override must be refused when fenced")
	}
	// A restart does not clear it.
	restarted := newTestDetector(saved[len(saved)-1], &saved)
	if _, ok := restarted.ManualOverride(context.Background(), at(92), "admin"); ok {
		t.Fatal("a restart cleared the fence")
	}
}

func TestFailoverNeverActivatesWithoutSavingTheTerm(t *testing.T) {
	t.Parallel()
	for name, save := range map[string]func(FailoverState) error{
		"no store":     nil,
		"failed write": func(FailoverState) error { return errors.New("disk full") },
	} {
		t.Run(name, func(t *testing.T) {
			d := NewFailoverDetector("hub2", standbyState(), DefaultFailoverConfig(), save)
			outage(d, 1, "a1", "a2")
			if dec := d.Evaluate(at(90), failoverAgents); dec.Activated || dec.Reason != "term_not_saved" || dec.NewTerm != 1 {
				t.Fatalf("activated without a saved term: %+v", dec)
			}
			if dec, ok := d.ManualOverride(context.Background(), at(91), "admin"); ok || dec.NewTerm != 1 {
				t.Fatalf("override without a saved term: %+v", dec)
			}
		})
	}
}

func TestFailoverReports(t *testing.T) {
	t.Parallel()
	var saved []FailoverState
	d := newTestDetector(FailoverState{Term: 3, ActiveHubID: "hub1"}, &saved)
	if d.RecordAgentReport("a1", "hub1", 2, failoverT0) {
		t.Fatal("a lower term report was accepted")
	}
	for i := range maxFailoverReports {
		if !d.RecordAgentReport("n"+strconv.Itoa(i), "hub1", 3, failoverT0) {
			t.Fatalf("report %d refused", i)
		}
	}
	if d.RecordAgentReport("one-too-many", "hub1", 3, failoverT0) {
		t.Fatal("over the cap")
	}
	if !d.RecordAgentReport("n0", "hub1", 3, at(1)) {
		t.Fatal("a known reporter must be able to renew at the cap")
	}
	if st := d.Status(at(1)); st.RefusedLowerTerms != 1 || st.ReportingAgents != maxFailoverReports || st.SecondsSinceChange != nil {
		t.Fatalf("status = %+v", st)
	}
	if st := d.Status(at(3600)); st.ReportingAgents != 0 {
		t.Fatalf("stale reports still counted: %d", st.ReportingAgents)
	}
}
