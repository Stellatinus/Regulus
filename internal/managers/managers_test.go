package managers

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

type fakeDetector struct {
	id      string
	backend atomic.Value
	state   State
}

func (f *fakeDetector) ManagerID() string { return f.id }

func (f *fakeDetector) Detect(_ context.Context) (Report, error) {
	b, _ := f.backend.Load().(string)
	return Report{
		Manager: f.id,
		Backend: b,
		Version: "1.0.0",
		State:   f.state,
	}, nil
}

type fakeApplier struct {
	applied  atomic.Int32
	reverted atomic.Int32
}

func (f *fakeApplier) Level(op string) (GuardLevel, bool) {
	switch op {
	case "rule.add":
		return LevelCommitConfirmed, true
	case "reload":
		return LevelNormal, true
	default:
		return 0, false
	}
}

func (f *fakeApplier) Apply(_ context.Context, _ string, _ string, _ json.RawMessage) (func(context.Context) error, error) {
	f.applied.Add(1)
	return func(context.Context) error {
		f.reverted.Add(1)
		return nil
	}, nil
}

func TestProtoRoundTripAndBackendChanged(t *testing.T) {
	reg := NewRegistry()
	det := &fakeDetector{id: "firewall", state: StateActive}
	det.backend.Store("ufw")
	reg.Register(det)
	reg.SetConfirmed("firewall", "ufw")

	reps, err := reg.DetectAll(context.Background())
	if err != nil || len(reps) != 1 || reps[0].BackendChanged {
		t.Fatalf("initial DetectAll = %+v err=%v", reps, err)
	}
	pb := reps[0].ToProto()
	if got := FromProto(pb); got != reps[0] {
		t.Fatalf("proto round trip = %+v, want %+v", got, reps[0])
	}

	// Switch backend on host -> backend_changed = true and CheckAllowed refuses.
	det.backend.Store("firewalld")
	rep, err := reg.CheckAllowed(context.Background(), "firewall")
	if err != ErrBackendChanged || !rep.BackendChanged || rep.PreviousBackend != "ufw" {
		t.Fatalf("expected ErrBackendChanged, got rep=%+v err=%v", rep, err)
	}
}

func TestCommitConfirmedAutoRevertAndConfirm(t *testing.T) {
	cc := NewCommitConfirmed(40 * time.Millisecond)
	var applied, reverted atomic.Int32

	// 1. Unconfirmed change automatically reverts after timeout.
	err := cc.Begin(context.Background(), "chg-1",
		func(context.Context) error { applied.Add(1); return nil },
		func(context.Context) error { reverted.Add(1); return nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for reverted.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if reverted.Load() != 1 || cc.PendingCount() != 0 {
		t.Fatalf("reverted=%d pending=%d, want 1 and 0", reverted.Load(), cc.PendingCount())
	}

	// 2. Confirmed change cancels revert.
	err = cc.Begin(context.Background(), "chg-2",
		func(context.Context) error { applied.Add(1); return nil },
		func(context.Context) error { reverted.Add(1); return nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := cc.Confirm("chg-2"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	if reverted.Load() != 1 {
		t.Fatalf("confirmed change should not revert, reverted=%d", reverted.Load())
	}
}

func TestRootHelperManagerOps(t *testing.T) {
	reg := NewRegistry()
	det := &fakeDetector{id: "firewall", state: StateActive}
	det.backend.Store("ufw")
	reg.Register(det)
	reg.SetConfirmed("firewall", "ufw")

	applier := &fakeApplier{}
	commits := NewCommitConfirmed(50 * time.Millisecond)
	sock := filepath.Join(t.TempDir(), "helper.sock")
	srv := roothelper.NewServer(roothelper.Options{
		SocketPath:  sock,
		AllowedUIDs: []uint32{uint32(os.Getuid())},
	})
	RegisterHelperOps(srv, HelperConfig{Registry: reg, Applier: applier, Commits: commits})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.ListenAndServe(ctx) }()

	deadline := time.Now().Add(2 * time.Second)
	for !roothelper.Available(sock) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	client := roothelper.NewClient(sock)

	// 1. Detect all managers.
	resp, err := client.Call(ctx, OpManagerDetect, "", nil)
	if err != nil || !resp.OK {
		t.Fatalf("detect = %+v err=%v", resp, err)
	}

	// 2. Apply commit-confirmed op and confirm it.
	resp, err = client.Call(ctx, OpManagerApply, "firewall", ApplyArgs{ChangeID: "c1", Op: "rule.add"})
	if err != nil || !resp.OK {
		t.Fatalf("apply = %+v err=%v", resp, err)
	}
	resp, err = client.Call(ctx, OpManagerConfirm, "", ConfirmChangeArgs{ChangeID: "c1"})
	if err != nil || !resp.OK {
		t.Fatalf("confirm = %+v err=%v", resp, err)
	}
	if applier.applied.Load() != 1 || applier.reverted.Load() != 0 {
		t.Fatalf("applied=%d reverted=%d", applier.applied.Load(), applier.reverted.Load())
	}

	// 3. Backend change blocks apply until confirmed.
	det.backend.Store("nftables")
	resp, err = client.Call(ctx, OpManagerApply, "firewall", ApplyArgs{Op: "reload"})
	if err != nil || resp.OK || resp.Code != roothelper.CodeRefused {
		t.Fatalf("expected refusal on backend_changed, got %+v err=%v", resp, err)
	}
	resp, err = client.Call(ctx, OpManagerConfirmBackend, "firewall", ConfirmBackendArgs{Backend: "nftables"})
	if err != nil || !resp.OK {
		t.Fatalf("confirm_backend = %+v err=%v", resp, err)
	}
	resp, err = client.Call(ctx, OpManagerApply, "firewall", ApplyArgs{Op: "reload"})
	if err != nil || !resp.OK {
		t.Fatalf("apply after confirm = %+v err=%v", resp, err)
	}
}
