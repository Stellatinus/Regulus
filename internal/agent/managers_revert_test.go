package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/managers"
	"github.com/CodexCircle/Regulus/internal/roothelper"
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
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = srv.ListenAndServe(ctx) }()
	for deadline := time.Now().Add(2 * time.Second); !roothelper.Available(sock) && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	return sock, cancel
}

func TestManagerRevertRunnerSurvivesAgentAndHelperRestart(t *testing.T) {
	agentDir := t.TempDir()
	helperDir := t.TempDir()
	applier := &fakeManagerApplier{}
	reg := managers.NewRegistry()
	reg.Register(&staticDetector{id: "firewall"})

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
	case ev := <-r2.Events:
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

	sock, stop := startAgentTestHelper(t, reg, applier, helperDir, 20*time.Millisecond)
	defer stop()

	r := NewManagerRevertRunner(agentDir, sock, 20*time.Millisecond)
	if err := r.Apply(context.Background(), "firewall", "chg-fail-1", "lock_ssh", nil); err != nil {
		t.Fatal(err)
	}

	select {
	case ev := <-r.Events:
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
	case ev := <-r.Events:
		if ev.GetChangeId() != "chg-lost" || ev.GetError() != "" {
			t.Fatalf("unexpected event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("not reverted")
	}
}
