package hub

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"testing/fstest"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/notify"
)

func saveNodeState(t *testing.T, dir string, st noderole.State) {
	t.Helper()
	if err := noderole.NewStore(dir).Save(st); err != nil {
		t.Fatal(err)
	}
}

func loadNodeState(t *testing.T, dir string) noderole.State {
	t.Helper()
	st, _, err := noderole.NewStore(dir).Load()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// idleHub is a hub that is not serving, so a test may set failover up again.
func idleHub(t *testing.T) *Hub {
	t.Helper()
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	useTestDatabase(t, &cfg)
	cfg.Updates.Check = false
	cfg.BuiltinAgent = false
	h, err := New(context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), fstest.MapFS{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	return h
}

// failoverHub is a hub whose node state is st, with failover set up
// again from it.
func failoverHub(t *testing.T, st noderole.State) *Hub {
	t.Helper()
	h := idleHub(t)
	saveNodeState(t, h.cfg.DataDir, st)
	h.failover, h.failoverVerifier = nil, nil
	if err := h.initFailover(); err != nil {
		t.Fatal(err)
	}
	return h
}

func standbyNode() noderole.State {
	return noderole.State{Role: noderole.RoleHubRedundant, SelfHubID: "standby-1", Term: 1, ActiveHubID: "hub"}
}

func TestFailoverDisabledWithoutStableIdentity(t *testing.T) {
	t.Parallel()
	for name, self := range map[string]string{"none": "", "the active hub's": "hub"} {
		t.Run(name, func(t *testing.T) {
			st := standbyNode()
			st.SelfHubID = self
			// Another hub in the list is not this hub.
			st.Hubs = []noderole.HubEndpoint{{ID: "hub", Address: "a:1"}, {ID: "other", Address: "b:1"}}
			h := failoverHub(t, st)
			if _, ok := h.FailoverStatus(time.Now()); ok {
				t.Fatal("failover enabled without an identity")
			}
			if dec, ok := h.FailoverManualOverride(context.Background(), time.Now(), "alice"); ok || dec.Reason != "not_available" {
				t.Fatalf("override: %+v %v", dec, ok)
			}
		})
	}
}

func TestFailoverRefusedUnlessRedundantHub(t *testing.T) {
	t.Parallel()
	for name, role := range map[string]noderole.Role{"standalone": "", "active hub": noderole.RoleHub, "agent": noderole.RoleAgent} {
		t.Run(name, func(t *testing.T) {
			st := standbyNode()
			st.Role = role
			h := failoverHub(t, st)
			h.failover.cfg.OutageTime, h.failover.cfg.ReportWindow = time.Nanosecond, time.Nanosecond
			dec, ok := h.FailoverManualOverride(context.Background(), time.Now(), "alice")
			if ok || dec.Activated || dec.Reason != "not_redundant_hub" {
				t.Fatalf("override: %+v %v", dec, ok)
			}
			h.RecordReplicationPing(context.Background(), false, 0)
			time.Sleep(time.Millisecond)
			if dec := h.RecordReplicationPing(context.Background(), false, 0); dec.Activated || dec.Reason != "not_redundant_hub" {
				t.Fatalf("automatic: %+v", dec)
			}
			if got := loadNodeState(t, h.cfg.DataDir); got.Role != role || got.Term != 1 {
				t.Fatalf("node state changed: %+v", got)
			}
		})
	}
}

func TestFailoverOverridePersistsAndKeepsIdentity(t *testing.T) {
	t.Parallel()
	h := failoverHub(t, standbyNode())
	ctx := auth.WithClient(context.Background(), auth.Client{Remote: "203.0.113.9"})
	ctx, cancel := context.WithCancel(ctx)
	cancel() // a client that went away must not lose the audit entry
	dec, ok := h.FailoverManualOverride(ctx, time.Now(), "alice")
	if !ok || dec.NewTerm != 2 {
		t.Fatalf("override: %+v", dec)
	}
	node := loadNodeState(t, h.cfg.DataDir)
	st, err := LoadFailoverState(h.cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	if node.Role != noderole.RoleHub || node.Term != 2 || node.ActiveHubID != "standby-1" || st.Term != 2 || st.ActiveHubID != "standby-1" {
		t.Fatalf("node=%+v failover=%+v", node, st)
	}
	if err := h.initFailover(); err != nil {
		t.Fatal(err)
	}
	if h.failover.hubID != "standby-1" {
		t.Fatalf("identity flipped to %q", h.failover.hubID)
	}
	entries, err := h.auth.Audit(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Event == "failover_manual_override" {
			if e.Actor != "alice" || e.Remote != "203.0.113.9" || e.Target != "standby-1" {
				t.Fatalf("audit entry: %+v", e)
			}
			return
		}
	}
	t.Fatalf("no audit entry: %+v", entries)
}

func TestFailoverActivationFailsWhenNotPersisted(t *testing.T) {
	t.Parallel()
	t.Run("node state refuses the term", func(t *testing.T) {
		h := failoverHub(t, standbyNode())
		newer := standbyNode()
		newer.Term = 9
		saveNodeState(t, h.cfg.DataDir, newer)
		if dec, ok := h.FailoverManualOverride(context.Background(), time.Now(), "alice"); ok || dec.Reason != "term_not_saved" {
			t.Fatalf("override: %+v", dec)
		}
		if got := loadNodeState(t, h.cfg.DataDir); got.Role != noderole.RoleHubRedundant || got.Term != 9 {
			t.Fatalf("node state changed: %+v", got)
		}
		if st := h.failover.State(); st.Term != 1 || st.ActiveHubID != "hub" {
			t.Fatalf("detector moved: %+v", st)
		}
	})
	t.Run("failover state cannot be written", func(t *testing.T) {
		h := failoverHub(t, standbyNode())
		if err := os.MkdirAll(filepath.Join(h.cfg.DataDir, failoverStateFileName, "x"), 0o700); err != nil {
			t.Fatal(err)
		}
		if dec, ok := h.FailoverManualOverride(context.Background(), time.Now(), "alice"); ok || dec.Reason != "term_not_saved" {
			t.Fatalf("override: %+v", dec)
		}
		if got := loadNodeState(t, h.cfg.DataDir); got.Role != noderole.RoleHubRedundant || got.Term != 1 || got.ActiveHubID != "hub" {
			t.Fatalf("node state not restored: %+v", got)
		}
	})
}

func TestFailoverStartFollowsNewerNodeState(t *testing.T) {
	t.Parallel()
	h := idleHub(t)
	if err := SaveFailoverState(h.cfg.DataDir, FailoverState{Term: 4, ActiveHubID: "hub"}); err != nil {
		t.Fatal(err)
	}
	saveNodeState(t, h.cfg.DataDir, noderole.State{Role: noderole.RoleHub, SelfHubID: "standby-1", Term: 5, ActiveHubID: "standby-1"})
	if err := h.initFailover(); err != nil {
		t.Fatal(err)
	}
	if st := h.failover.State(); st.Term != 5 || st.ActiveHubID != "standby-1" {
		t.Fatalf("state = %+v", st)
	}
}

func TestFailoverReportNamingAnotherHubIsAConflict(t *testing.T) {
	t.Parallel()
	var saved []FailoverState
	d := newTestDetector(standbyState(), &saved)
	var audited int
	d.onAudit = func(_ context.Context, _, ev, _ string) {
		if ev == "failover_conflict" {
			audited++
		}
	}
	d.RecordChannelFailure(failoverT0)
	d.RecordAgentReport("a1", "hub1", 1, at(80))
	d.RecordAgentReport("a2", "hub1", 1, at(80))
	if d.RecordAgentReport("a2", "hub9", 1, at(81)) {
		t.Fatal("conflicting report accepted")
	}
	for i := range 3 {
		d.RecordAgentReport("a3", "hub"+strconv.Itoa(7+i), 1, at(81))
	}
	dec := d.Evaluate(at(90), failoverAgents)
	if dec.Activated || dec.YesVotes != 2 {
		t.Fatalf("a conflicting report counted: %+v", dec)
	}
	if st := d.Status(at(90)); st.Conflicts != 4 || audited != 1 {
		t.Fatalf("conflicts=%d audited=%d", st.Conflicts, audited)
	}
}

func TestFailoverNonceOutlivesItsTimestamp(t *testing.T) {
	t.Parallel()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var saved []FailoverState
	d := newTestDetector(standbyState(), &saved)
	v := NewFailoverReportVerifier()
	// An agent whose clock is ahead by the whole tolerance.
	rep := SignedFailoverReport{AgentID: "a1", Term: 1, ObservedHubID: "hub1", TimestampUnix: failoverT0.Add(maxReportClockSkew).Unix(), Nonce: "n"}
	if err := SignFailoverReport(&rep, key); err != nil {
		t.Fatal(err)
	}
	if err := v.VerifyAndRecord(d, "a1", &key.PublicKey, rep, failoverT0); err != nil {
		t.Fatal(err)
	}
	for i := len(v.nonces); i < maxFailoverNonces; i++ {
		v.nonces["x"+strconv.Itoa(i)] = failoverT0.Add(time.Hour)
	}
	// A full cache is pruned by the next report; rep's timestamp is still fresh.
	later := failoverT0.Add(maxReportClockSkew + time.Minute)
	other := rep
	other.Nonce = "m"
	if err := SignFailoverReport(&other, key); err != nil {
		t.Fatal(err)
	}
	_ = v.VerifyAndRecord(d, "a1", &key.PublicKey, other, later)
	if err := v.VerifyAndRecord(d, "a1", &key.PublicKey, rep, later); err == nil || err.Error() != "replayed report nonce" {
		t.Fatalf("replay: %v", err)
	}
}

func TestFailoverNotification(t *testing.T) {
	t.Parallel()
	m := failoverNotification("manual_override", 3, 0, 0)
	if m.Event != notify.EventFailover || m.Texts[notify.LangEN].Body == "" || m.Texts[notify.LangIT].Body == "" {
		t.Fatalf("message = %+v", m)
	}
	var saved []FailoverState
	d := newTestDetector(standbyState(), &saved)
	var got []string
	d.onNotify = func(reason string, _ uint64, _, _ int) { got = append(got, reason) }
	outage(d, 1, "a1", "a2")
	d.Evaluate(at(90), failoverAgents)
	o := newTestDetector(standbyState(), &saved)
	o.onNotify = d.onNotify
	o.ManualOverride(context.Background(), at(0), "admin")
	if len(got) != 2 || got[0] != "activated" || got[1] != "manual_override" {
		t.Fatalf("notified = %v", got)
	}
}
