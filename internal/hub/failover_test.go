package hub

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFailoverDetectorPolicyB(t *testing.T) {
	t0 := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	cfg := FailoverConfig{
		OutageTime:   60 * time.Second,
		ReportWindow: 30 * time.Second,
		HoldDown:     5 * time.Minute,
		Automatic:    true,
	}
	agents := []string{"a1", "a2", "a3"} // total voters = 3 agents + 1 redundant hub = 4

	t.Run("does not activate before outage_time", func(t *testing.T) {
		d := NewFailoverDetector("hub2", "hub1", 1, cfg)
		d.RecordChannelFailure(t0)
		d.RecordAgentReport("a1", 1, t0.Add(40*time.Second))
		d.RecordAgentReport("a2", 1, t0.Add(40*time.Second))
		dec := d.Evaluate(t0.Add(59*time.Second), agents)
		if dec.Activated || dec.Reason != "active_hub_reachable" || dec.NewTerm != 1 {
			t.Fatalf("unexpected decision: %+v", dec)
		}
	})

	t.Run("tie stays standby and notifies", func(t *testing.T) {
		d := NewFailoverDetector("hub2", "hub1", 1, cfg)
		var notified string
		d.onNotify = func(reason string, _ uint64, _, _ int) { notified = reason }
		d.RecordChannelFailure(t0)
		// 1 agent + 1 redundant hub = 2 of 4 -> exact tie!
		d.RecordAgentReport("a1", 1, t0.Add(60*time.Second))
		dec := d.Evaluate(t0.Add(65*time.Second), agents)
		if dec.Activated || dec.Reason != "tie" || dec.YesVotes != 2 || dec.TotalNodes != 4 || notified != "tie" {
			t.Fatalf("expected tie standby, got %+v (notified=%q)", dec, notified)
		}
	})

	t.Run("strict majority raises term and activates", func(t *testing.T) {
		d := NewFailoverDetector("hub2", "hub1", 1, cfg)
		var audited []string
		d.onAudit = func(ev, reason string) { audited = append(audited, ev+":"+reason) }
		d.RecordChannelFailure(t0)
		// 2 agents + 1 redundant hub = 3 of 4 -> strict majority!
		d.RecordAgentReport("a1", 1, t0.Add(55*time.Second))
		d.RecordAgentReport("a2", 1, t0.Add(58*time.Second))
		dec := d.Evaluate(t0.Add(65*time.Second), agents)
		if !dec.Activated || dec.NewTerm != 2 || dec.Reason != "majority" || dec.YesVotes != 3 {
			t.Fatalf("expected activation, got %+v", dec)
		}
		if len(audited) != 1 || audited[0] != "failover_activated:majority" {
			t.Fatalf("unexpected audit: %v", audited)
		}
	})

	t.Run("hold_down blocks automatic activation but manual override succeeds", func(t *testing.T) {
		d := NewFailoverDetector("hub2", "hub1", 1, cfg)
		d.RecordChannelFailure(t0)
		d.RecordAgentReport("a1", 1, t0.Add(60*time.Second))
		d.RecordAgentReport("a2", 1, t0.Add(60*time.Second))
		// First activation at t0+65s raises term to 2.
		dec := d.Evaluate(t0.Add(65*time.Second), agents)
		if !dec.Activated || dec.NewTerm != 2 {
			t.Fatalf("first activation failed: %+v", dec)
		}
		// Another failure 1 minute later is blocked by 5m hold-down.
		d.RecordChannelFailure(t0.Add(70 * time.Second))
		d.RecordAgentReport("a1", 2, t0.Add(130*time.Second))
		d.RecordAgentReport("a2", 2, t0.Add(130*time.Second))
		dec2 := d.Evaluate(t0.Add(135*time.Second), agents)
		if dec2.Activated || dec2.Reason != "hold_down" {
			t.Fatalf("expected hold_down, got %+v", dec2)
		}
		// Manual override ignores hold_down.
		ov, ok := d.ManualOverride(t0.Add(136*time.Second), "admin")
		if !ok || !ov.Activated || ov.NewTerm != 3 || ov.Reason != "manual_override" {
			t.Fatalf("manual override failed: %+v (ok=%v)", ov, ok)
		}
	})

	t.Run("higher term fences both automatic activation and manual override", func(t *testing.T) {
		d := NewFailoverDetector("hub2", "hub1", 1, cfg)
		d.RecordChannelFailure(t0)
		d.RecordAgentReport("a1", 5, t0.Add(60*time.Second))
		dec := d.Evaluate(t0.Add(65*time.Second), agents)
		if dec.Activated || dec.Reason != "fenced" {
			t.Fatalf("expected fenced, got %+v", dec)
		}
		if _, ok := d.ManualOverride(t0.Add(66*time.Second), "admin"); ok {
			t.Fatal("manual override must be refused when fenced")
		}
	})

	t.Run("lower term report is refused and counted", func(t *testing.T) {
		d := NewFailoverDetector("hub2", "hub1", 3, cfg)
		if d.RecordAgentReport("a1", 2, t0) {
			t.Fatal("expected lower term report to be rejected")
		}
		if st := d.Status(t0); st.RefusedLowerTerms != 1 {
			t.Fatalf("expected RefusedLowerTerms=1, got %d", st.RefusedLowerTerms)
		}
	})
}

func TestFailoverHTTPHandlers(t *testing.T) {
	h := &Hub{failover: NewFailoverDetector("hub2", "hub1", 1, DefaultFailoverConfig())}
	req := httptest.NewRequest(http.MethodGet, "/api/failover/status", nil)
	w := httptest.NewRecorder()
	h.handleFailoverStatus(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status code = %d", w.Code)
	}
	var st FailoverStatus
	if err := json.NewDecoder(w.Body).Decode(&st); err != nil || st.Term != 1 {
		t.Fatalf("unexpected status: %+v (%v)", st, err)
	}

	req2 := httptest.NewRequest(http.MethodPost, "/api/failover/override", nil)
	w2 := httptest.NewRecorder()
	h.handleFailoverOverride(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("override code = %d", w2.Code)
	}
	var dec FailoverDecision
	if err := json.NewDecoder(w2.Body).Decode(&dec); err != nil || !dec.Activated || dec.NewTerm != 2 {
		t.Fatalf("unexpected override decision: %+v (%v)", dec, err)
	}
}
