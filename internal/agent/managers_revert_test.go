package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/managers"
	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/roothelper/roothelpertest"
)

type fakeManagerApplier struct {
	mu       sync.Mutex
	reverted []string
	failRev  bool
}

func (f *fakeManagerApplier) Level(op string) (managers.GuardLevel, bool) {
	switch op {
	case "lock_ssh":
		return managers.LevelCommitConfirmed, true
	case "restore_ssh":
		return managers.LevelNormal, true
	default:
		return 0, false
	}
}

func (f *fakeManagerApplier) Apply(_ context.Context, _ string, op string, _ json.RawMessage) (func(context.Context) error, error) {
	if op == "restore_ssh" {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.failRev {
			return nil, errors.New("nftables failed")
		}
		f.reverted = append(f.reverted, op)
	}
	return nil, nil
}

func (f *fakeManagerApplier) PlanRevert(_ context.Context, managerID, _ string, _ json.RawMessage) (managers.RevertPlan, error) {
	return managers.RevertPlan{
		Manager: managerID,
		Op:      "restore_ssh",
		Params:  json.RawMessage(`{"port":22}`),
	}, nil
}

func startAgentTestHelper(t *testing.T, reg *managers.Registry, applier managers.PlanApplier, helperDir string, timeout time.Duration) (string, func()) {
	t.Helper()
	sock := t.TempDir() + "/helper.sock"
	srv := roothelper.NewServer(roothelper.Options{
		SocketPath:  sock,
		AllowedUIDs: []uint32{uint32(os.Getuid())},
	})
	managers.RegisterHelperOps(srv, managers.HelperConfig{
		Registry:    reg,
		Applier:     applier,
		Store:       managers.NewPendingStore(helperDir),
		AgentDriven: true,
		Commits:     managers.NewCommitConfirmed(timeout),
	})
	return sock, roothelpertest.Serve(t, srv, sock)
}

func TestManagerRevertRunnerSurvivesAgentAndHelperRestart(t *testing.T) {
	agentDir := t.TempDir()
	helperDir := t.TempDir()
	applier := &fakeManagerApplier{}
	reg := managers.NewRegistry()
	reg.Register(&staticDetector{id: "firewall"})
	reg.SetConfirmed("firewall", "ufw")
	reg.SetConfirmed("firewall", "ufw")

	sock1, stop1 := startAgentTestHelper(t, reg, applier, helperDir, 60*time.Millisecond)
	r1 := NewManagerRevertRunner(agentDir, sock1, 60*time.Millisecond)
	if err := r1.Apply(context.Background(), "firewall", "chg-agent-1", "lock_ssh", nil); err != nil {
		stop1()
		t.Fatal(err)
	}
	stop1()

	// Simulate both agent and helper restarting: new helper socket, new runner on same agentDir.
	sock2, stop2 := startAgentTestHelper(t, reg, applier, helperDir, 60*time.Millisecond)
	defer stop2()
	r2 := NewManagerRevertRunner(agentDir, sock2, 60*time.Millisecond)
	if err := r2.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}

	select {
	case <-r2.wake:
		ev := r2.pendingReports()[0].event()
		if ev.GetOutcome() != managers.OutcomeRevertedByTime || ev.GetError() != "" {
			t.Fatalf("unexpected revert event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for recovered revert event")
	}

	applier.mu.Lock()
	n := len(applier.reverted)
	applier.mu.Unlock()
	if n != 1 {
		t.Fatalf("expected 1 revert on restarted helper, got %d", n)
	}
}

func TestManagerRevertRunnerReportsFailedRevertToHub(t *testing.T) {
	agentDir := t.TempDir()
	helperDir := t.TempDir()
	applier := &fakeManagerApplier{failRev: true}
	reg := managers.NewRegistry()
	reg.Register(&staticDetector{id: "firewall"})
	reg.SetConfirmed("firewall", "ufw")

	sock, stop := startAgentTestHelper(t, reg, applier, helperDir, 20*time.Millisecond)
	defer stop()

	r := NewManagerRevertRunner(agentDir, sock, 20*time.Millisecond)
	if err := r.Apply(context.Background(), "firewall", "chg-fail-1", "lock_ssh", nil); err != nil {
		t.Fatal(err)
	}

	select {
	case <-r.wake:
		ev := r.pendingReports()[0].event()
		if ev.GetOutcome() != "revert_failed" || ev.GetError() == "" || ev.GetManager() != "firewall" || ev.GetChangeId() != "chg-fail-1" {
			t.Fatalf("expected revert_failed event with error, got %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for failed revert event")
	}
}

type staticDetector struct{ id string }

func (d *staticDetector) ManagerID() string { return d.id }
func (d *staticDetector) Detect(_ context.Context) (managers.Report, error) {
	return managers.Report{Manager: d.id, Backend: "ufw", State: managers.StateActive}, nil
}

func TestManagerRevertRunnerAdoptsAChangeItNeverHeardOf(t *testing.T) {
	helperDir := t.TempDir()
	applier := &fakeManagerApplier{}
	reg := managers.NewRegistry()
	reg.Register(&staticDetector{id: "firewall"})
	reg.SetConfirmed("firewall", "ufw")
	sock, stop := startAgentTestHelper(t, reg, applier, helperDir, 40*time.Millisecond)
	defer stop()

	// The agent stopped before the answer of manager.apply: only the helper
	// holds the change.
	resp, err := roothelper.NewClient(sock).Call(context.Background(), managers.OpManagerApply, "firewall",
		managers.ApplyArgs{ChangeID: "chg-lost", Op: "lock_ssh"})
	if err != nil || !resp.OK {
		t.Fatalf("apply: %+v err=%v", resp, err)
	}
	r := NewManagerRevertRunner(t.TempDir(), sock, 40*time.Millisecond)
	if err := r.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.wake:
		ev := r.pendingReports()[0].event()
		if ev.GetChangeId() != "chg-lost" || ev.GetError() != "" {
			t.Fatalf("unexpected event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("not reverted")
	}
}

// A report that waits for the hub survives a restart of the agent, is sent
// again until a session has outlived it, and only then leaves the disk (#1312).
func TestRevertReportSurvivesARestartUntilTheHubHasIt(t *testing.T) {
	dir := t.TempDir()
	r1 := NewManagerRevertRunner(dir, "", time.Minute)
	r1.onEvent("firewall", "chg-1", managers.OutcomeRevertedByTime, errors.New("nftables failed"))

	r2 := NewManagerRevertRunner(dir, "", time.Minute)
	var sent []*agentv1.ManagerRevertEvent
	send := func(ev *agentv1.ManagerRevertEvent) error { sent = append(sent, ev); return nil }

	broken := &reportSender{runner: r2, settle: time.Hour, send: func(*agentv1.ManagerRevertEvent) error { return errors.New("stream closed") }}
	if err := broken.flush(); err == nil {
		t.Fatal("a failed send was not reported")
	}
	// Sent, but the session ends before it has settled.
	short := &reportSender{runner: r2, send: send, settle: time.Hour}
	if err := short.flush(); err != nil {
		t.Fatal(err)
	}
	short.settled()

	r3 := NewManagerRevertRunner(dir, "", time.Minute)
	long := &reportSender{runner: r3, send: send, settle: time.Millisecond}
	if err := long.flush(); err != nil {
		t.Fatal(err)
	}
	<-long.due
	long.settled()

	if len(sent) != 2 || sent[1].GetChangeId() != "chg-1" || sent[1].GetOutcome() != "revert_failed" || sent[1].GetError() != "nftables failed" {
		t.Fatalf("unexpected reports sent: %v", sent)
	}
	if left := NewManagerRevertRunner(dir, "", time.Minute).pendingReports(); len(left) != 0 {
		t.Fatalf("a delivered report is still on disk: %v", left)
	}
	if plans, err := r3.Store.List(); err != nil || len(plans) != 0 {
		t.Fatalf("the reports are read as revert plans: %v %v", plans, err)
	}
}

func TestRevertReportsAreBounded(t *testing.T) {
	dir := t.TempDir()
	r := NewManagerRevertRunner(dir, "", time.Minute)
	for i := range maxRevertEventQueue + 5 {
		r.onEvent("firewall", strconv.Itoa(i), managers.OutcomeConfirmed, nil)
	}
	left := NewManagerRevertRunner(dir, "", time.Minute).pendingReports()
	if len(left) != maxRevertEventQueue || left[0].ChangeID != "0" {
		t.Fatalf("%d reports, first %+v: the newcomer is refused, not the incumbent", len(left), left[0])
	}
}

func TestRevertReportAckedModeDropsOnlyOnHubAck(t *testing.T) {
	dir := t.TempDir()
	r := NewManagerRevertRunner(dir, "", time.Minute)
	r.onEvent("firewall", "chg-ack", managers.OutcomeRevertedByTime, errors.New("nftables failed"))

	var sent []*agentv1.ManagerRevertEvent
	s := &reportSender{
		runner: r,
		acked:  true,
		settle: time.Millisecond,
		send: func(ev *agentv1.ManagerRevertEvent) error {
			sent = append(sent, ev)
			return nil
		},
	}
	if err := s.flush(); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || sent[0].GetSeq() == 0 {
		t.Fatalf("expected one sent report with non-zero seq, got %+v", sent)
	}
	if s.due != nil {
		t.Fatal("acked mode must not arm the settle timer")
	}
	// Even if settled() is called, acked mode keeps the report on disk until ack().
	time.Sleep(5 * time.Millisecond)
	s.settled()
	if left := NewManagerRevertRunner(dir, "", time.Minute).pendingReports(); len(left) != 1 {
		t.Fatalf("report dropped before hub ack: %v", left)
	}
	// Unknown seq is ignored.
	s.ack(sent[0].GetSeq() + 99)
	if left := NewManagerRevertRunner(dir, "", time.Minute).pendingReports(); len(left) != 1 {
		t.Fatalf("report dropped on wrong seq: %v", left)
	}
	// Matching seq drops it from disk.
	s.ack(sent[0].GetSeq())
	if left := NewManagerRevertRunner(dir, "", time.Minute).pendingReports(); len(left) != 0 {
		t.Fatalf("report still on disk after hub ack: %v", left)
	}
}
