package hub

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFailoverStatePersistence(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st := FailoverState{
		Term:        4,
		ActiveHubID: "hub-2",
		HigherTerm:  5,
		LastChange:  failoverT0,
		ChangeTimes: []time.Time{failoverT0.Add(-10 * time.Minute), failoverT0},
		Unstable:    true,
	}
	if err := SaveFailoverState(dir, st); err != nil {
		t.Fatalf("SaveFailoverState: %v", err)
	}
	got, err := LoadFailoverState(dir)
	if err != nil {
		t.Fatalf("LoadFailoverState: %v", err)
	}
	if got.Term != st.Term || got.ActiveHubID != st.ActiveHubID || got.HigherTerm != st.HigherTerm || !got.Unstable || len(got.ChangeTimes) != 2 {
		t.Fatalf("loaded state mismatch: %+v", got)
	}
}

func TestFailoverFlappingControl(t *testing.T) {
	t.Parallel()
	var saved []FailoverState
	cfg := DefaultFailoverConfig()
	cfg.FlapLimit = 2
	cfg.FlapWindow = time.Hour
	d := NewFailoverDetector("hub2", standbyState(), cfg, func(s FailoverState) error {
		saved = append(saved, s)
		return nil
	})
	var audited []string
	d.SetHooks(func(_ context.Context, _, ev, _ string) { audited = append(audited, ev) }, nil)

	// Trigger 3 term changes within FlapWindow (> FlapLimit=2).
	for i := 0; i < 3; i++ {
		d.mu.Lock()
		d.st.ActiveHubID = "hub1" // simulate another hub taking over between changes
		d.mu.Unlock()
		if _, ok := d.ManualOverride(context.Background(), failoverT0.Add(time.Duration(i)*time.Minute), "admin"); !ok {
			t.Fatalf("override %d refused", i)
		}
	}
	st := d.Status(failoverT0.Add(3 * time.Minute))
	if !st.Unstable {
		t.Fatal("expected Unstable=true after exceeding FlapLimit")
	}

	// Automatic evaluation must stay standby with reason "unstable".
	d.mu.Lock()
	d.st.ActiveHubID = "hub1"
	d.mu.Unlock()
	d.RecordChannelFailure(failoverT0.Add(10 * time.Minute))
	d.RecordAgentReport("a1", "hub1", d.State().Term, failoverT0.Add(11*time.Minute))
	d.RecordAgentReport("a2", "hub1", d.State().Term, failoverT0.Add(11*time.Minute))
	dec := d.Evaluate(failoverT0.Add(20*time.Minute), failoverAgents)
	if dec.Activated || dec.Reason != "unstable" {
		t.Fatalf("expected unstable standby, got %+v", dec)
	}

	// ClearUnstable allows automatic activation again.
	if !d.ClearUnstable(context.Background(), failoverT0.Add(21*time.Minute), "admin") {
		t.Fatal("ClearUnstable failed")
	}
	if d.Status(failoverT0.Add(21 * time.Minute)).Unstable {
		t.Fatal("expected Unstable=false after ClearUnstable")
	}
}

func TestSignedFailoverReportVerification(t *testing.T) {
	t.Parallel()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	otherKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate other key: %v", err)
	}

	var saved []FailoverState
	d := newTestDetector(standbyState(), &saved)
	v := NewFailoverReportVerifier()
	now := failoverT0

	rep := SignedFailoverReport{
		AgentID:       "a1",
		Term:          1,
		ObservedHubID: "hub1",
		TimestampUnix: now.Unix(),
		Nonce:         "nonce-1",
	}
	if err := SignFailoverReport(&rep, key); err != nil {
		t.Fatalf("SignFailoverReport: %v", err)
	}

	// Wrong authenticated agent id is refused.
	if err := v.VerifyAndRecord(d, "a2", &key.PublicKey, rep, now); err == nil {
		t.Fatal("expected agent id mismatch error")
	}
	// Wrong key is refused.
	if err := v.VerifyAndRecord(d, "a1", &otherKey.PublicKey, rep, now); err == nil {
		t.Fatal("expected invalid signature error")
	}
	// Stale timestamp is refused.
	if err := v.VerifyAndRecord(d, "a1", &key.PublicKey, rep, now.Add(10*time.Minute)); err == nil {
		t.Fatal("expected stale timestamp error")
	}
	// Valid report succeeds.
	if err := v.VerifyAndRecord(d, "a1", &key.PublicKey, rep, now); err != nil {
		t.Fatalf("VerifyAndRecord: %v", err)
	}
	// Replayed nonce is refused.
	if err := v.VerifyAndRecord(d, "a1", &key.PublicKey, rep, now); err == nil {
		t.Fatal("expected replay error")
	}
	if d.Status(now).ReportingAgents != 1 {
		t.Fatalf("expected 1 reporting agent, got %d", d.Status(now).ReportingAgents)
	}
}

func TestFailoverAPIAndMetrics(t *testing.T) {
	t.Parallel()
	var saved []FailoverState
	d := newTestDetector(standbyState(), &saved)
	ctrl := stubFailoverControl{d: d}
	h := NewHandler(Deps{Failover: ctrl, FailoverDetector: d, MetricsToken: "0123456789abcdef0123456789abcdef"})

	// GET /api/failover/status
	req := httptest.NewRequest(http.MethodGet, "/api/failover/status", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/failover/status = %d: %s", rec.Code, rec.Body.String())
	}
	var st FailoverStatus
	if err := json.NewDecoder(rec.Body).Decode(&st); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if st.Term != 1 || st.ActiveHubID != "hub1" {
		t.Fatalf("unexpected status: %+v", st)
	}

	// POST /api/failover/override
	req = httptest.NewRequest(http.MethodPost, "/api/failover/override", nil)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/failover/override = %d: %s", rec.Code, rec.Body.String())
	}
	var dec FailoverDecision
	if err := json.NewDecoder(rec.Body).Decode(&dec); err != nil {
		t.Fatalf("decode decision: %v", err)
	}
	if !dec.Activated || dec.NewTerm != 2 || dec.Reason != "manual_override" {
		t.Fatalf("unexpected override decision: %+v", dec)
	}

	// GET /metrics includes failover gauges and counters.
	req = httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer 0123456789abcdef0123456789abcdef")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, metric := range []string{"regulus_failover_term 2", "regulus_failover_fenced 0", "regulus_failover_unstable 0"} {
		if !strings.Contains(body, metric) {
			t.Fatalf("missing metric %q in:\n%s", metric, body)
		}
	}
}

type stubFailoverControl struct {
	d *FailoverDetector
}

func (s stubFailoverControl) FailoverStatus(now time.Time) (FailoverStatus, bool) {
	return s.d.Status(now), true
}

func (s stubFailoverControl) FailoverManualOverride(ctx context.Context, now time.Time, actor string) (FailoverDecision, bool) {
	return s.d.ManualOverride(ctx, now, actor)
}

func (s stubFailoverControl) FailoverClearUnstable(ctx context.Context, now time.Time, actor string) bool {
	return s.d.ClearUnstable(ctx, now, actor)
}
