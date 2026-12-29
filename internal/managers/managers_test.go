package managers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/roothelper/roothelpertest"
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
	err := cc.Begin(context.Background(), "firewall", "chg-1",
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
	err = cc.Begin(context.Background(), "firewall", "chg-2",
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

	ctx := context.Background()
	roothelpertest.Serve(t, srv, sock)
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

func TestCommitConfirmedReservesTheIDAndTheManager(t *testing.T) {
	cc := NewCommitConfirmed(30 * time.Millisecond)
	applying, release := make(chan struct{}), make(chan struct{})
	reverting, finish := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	ok := func(context.Context) error { return nil }
	go func() {
		done <- cc.Begin(context.Background(), "firewall", "a",
			func(context.Context) error { close(applying); <-release; return nil },
			func(context.Context) error { close(reverting); <-finish; return nil })
	}()
	<-applying
	// While it is applied: the id and the manager are taken, nothing to confirm.
	if err := cc.Begin(context.Background(), "vpn", "a", ok, ok); err == nil {
		t.Fatal("a change id in use was accepted")
	}
	if err := cc.Begin(context.Background(), "firewall", "b", ok, ok); !errors.Is(err, ErrManagerBusy) {
		t.Fatalf("second change of a manager: %v", err)
	}
	if err := cc.Confirm("a"); !errors.Is(err, ErrPendingNotFound) {
		t.Fatalf("confirm while applying: %v", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// While it is reverted the manager stays taken.
	<-reverting
	if err := cc.Begin(context.Background(), "firewall", "b", ok, ok); !errors.Is(err, ErrManagerBusy) {
		t.Fatalf("change during a revert: %v", err)
	}
	close(finish)
	for deadline := time.Now().Add(time.Second); cc.PendingCount() != 0 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if err := cc.Begin(context.Background(), "firewall", "b", ok, ok); err != nil {
		t.Fatal(err)
	}
	if err := cc.Confirm("b"); err != nil {
		t.Fatal(err)
	}
	// A change that could not be applied frees both.
	bad := func(context.Context) error { return errors.New("no") }
	if err := cc.Begin(context.Background(), "firewall", "c", bad, ok); err == nil || cc.PendingCount() != 0 {
		t.Fatalf("err=%v pending=%d", err, cc.PendingCount())
	}
}

func TestRevertFailureIsLogged(t *testing.T) {
	var mu sync.Mutex
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return buf.Write(p)
	}), nil))
	cc := NewCommitConfirmed(time.Millisecond)
	RegisterHelperOps(roothelper.NewServer(roothelper.Options{}), HelperConfig{Commits: cc, Log: log})
	if err := cc.Begin(context.Background(), "firewall", "x",
		func(context.Context) error { return nil },
		func(context.Context) error { return errors.New("ufw is gone") }); err != nil {
		t.Fatal(err)
	}
	logged := func() string {
		mu.Lock()
		defer mu.Unlock()
		return buf.String()
	}
	for deadline := time.Now().Add(time.Second); logged() == "" && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if got := logged(); !strings.Contains(got, "ufw is gone") || !strings.Contains(got, "level=ERROR") {
		t.Fatalf("log = %q", got)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

type fakePlanApplier struct {
	fakeApplier
	mu      sync.Mutex
	applied []string
}

func (f *fakePlanApplier) Level(op string) (GuardLevel, bool) {
	switch op {
	case "lock_ssh":
		return LevelCommitConfirmed, true
	case "allow_port", "restore_rule":
		return LevelNormal, true
	default:
		return f.fakeApplier.Level(op)
	}
}

func (f *fakePlanApplier) Apply(ctx context.Context, managerID, op string, params json.RawMessage) (func(context.Context) error, error) {
	f.mu.Lock()
	f.applied = append(f.applied, op)
	f.mu.Unlock()
	return f.fakeApplier.Apply(ctx, managerID, op, params)
}

func (f *fakePlanApplier) PlanRevert(_ context.Context, managerID, _ string, _ json.RawMessage) (RevertPlan, error) {
	return RevertPlan{
		Manager: managerID,
		Op:      "restore_rule",
		Params:  json.RawMessage(`{"rule":"allow-22"}`),
	}, nil
}

func TestPendingStoreRejectsTraversalAndPersists(t *testing.T) {
	store := NewPendingStore(t.TempDir())
	if err := store.Save(RevertPlan{Manager: "../escape", ChangeID: "c1", Op: "restore"}); err == nil {
		t.Fatal("expected path traversal manager id to be rejected")
	}
	want := RevertPlan{
		Manager:   "firewall",
		ChangeID:  "c1",
		Op:        "restore_rule",
		Params:    json.RawMessage(`{"rule":"22"}`),
		CreatedAt: time.Now().UTC().Truncate(time.Second),
		Deadline:  time.Now().UTC().Add(time.Minute).Truncate(time.Second),
	}
	if err := store.Save(want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := store.Get("firewall")
	if err != nil || !ok || got.ChangeID != "c1" || got.Op != "restore_rule" {
		t.Fatalf("got=%+v ok=%v err=%v", got, ok, err)
	}
	if err := store.Delete("firewall", "wrong-id"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.Get("firewall"); !ok {
		t.Fatal("Delete with mismatched change_id should not remove plan")
	}
	if err := store.Delete("firewall", "c1"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.Get("firewall"); ok {
		t.Fatal("Delete with matching change_id should remove plan")
	}
}

func startTestHelper(t *testing.T, reg *Registry, applier Applier, store *PendingStore) (*roothelper.Client, func()) {
	t.Helper()
	sock := t.TempDir() + "/helper.sock"
	srv := roothelper.NewServer(roothelper.Options{
		SocketPath:  sock,
		AllowedUIDs: []uint32{uint32(os.Getuid())},
	})
	RegisterHelperOps(srv, HelperConfig{
		Registry:    reg,
		Applier:     applier,
		Store:       store,
		AgentDriven: true,
	})
	stop := roothelpertest.Serve(t, srv, sock)
	return roothelper.NewClient(sock), stop
}

func TestHelperBlocksLevel1WhileLevel2PendingAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	store := NewPendingStore(dir)
	reg := NewRegistry()
	det := &fakeDetector{id: "firewall", state: StateActive}
	det.backend.Store("ufw")
	reg.Register(det)
	reg.SetConfirmed("firewall", "ufw")
	applier := &fakePlanApplier{}

	c1, stop1 := startTestHelper(t, reg, applier, store)
	resp, err := c1.Call(context.Background(), OpManagerApply, "firewall", ApplyArgs{ChangeID: "chg-1", Op: "lock_ssh"})
	if err != nil || !resp.OK {
		stop1()
		t.Fatalf("apply level 2 failed: %+v err=%v", resp, err)
	}
	stop1()

	// Simulate root helper restart: new server, same on-disk Store.
	c2, stop2 := startTestHelper(t, reg, applier, store)
	defer stop2()

	// Level 1 operation on the same manager must be refused while Level 2 is pending.
	resp1, err := c2.Call(context.Background(), OpManagerApply, "firewall", ApplyArgs{Op: "allow_port"})
	if err != nil || resp1.OK || resp1.Code != roothelper.CodeBusy {
		t.Fatalf("expected Level 1 to be refused with busy while Level 2 pending, got %+v err=%v", resp1, err)
	}

	// A caller cannot say what the revert runs: only the stored plan counts.
	bad, err := c2.Call(context.Background(), OpManagerRevert, "firewall", map[string]any{"change_id": "other", "op": "allow_port"})
	if err != nil || bad.OK || !slices.Contains(bad.Args, ReasonNotPending) {
		t.Fatalf("revert of an unknown change: %+v err=%v", bad, err)
	}

	// Replayable revert on the restarted helper succeeds and clears the lock.
	revResp, err := c2.Call(context.Background(), OpManagerRevert, "firewall", map[string]any{
		"change_id": "chg-1",
		"op":        "allow_port",
	})
	if err != nil || !revResp.OK {
		t.Fatalf("revert on restarted helper failed: %+v err=%v", revResp, err)
	}

	applier.mu.Lock()
	ran := append([]string(nil), applier.applied...)
	applier.mu.Unlock()
	if want := []string{"lock_ssh", "restore_rule"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %v, want %v", ran, want)
	}

	// Now Level 1 operation is allowed again.
	resp1After, err := c2.Call(context.Background(), OpManagerApply, "firewall", ApplyArgs{Op: "allow_port"})
	if err != nil || !resp1After.OK {
		t.Fatalf("expected Level 1 to succeed after revert, got %+v err=%v", resp1After, err)
	}
}

func TestCommitConfirmedRecoverAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	store := NewPendingStore(dir)
	var mu sync.Mutex
	var reverted []string

	// Case 1: deadline already expired while process was down.
	expiredPlan := RevertPlan{
		Manager:   "firewall",
		ChangeID:  "exp-1",
		Op:        "restore_rule",
		CreatedAt: time.Now().Add(-2 * time.Minute),
		Deadline:  time.Now().Add(-1 * time.Second),
	}
	if err := store.Save(expiredPlan); err != nil {
		t.Fatal(err)
	}
	// Case 2: deadline still in the future.
	futurePlan := RevertPlan{
		Manager:   "raid",
		ChangeID:  "fut-1",
		Op:        "restore_array",
		CreatedAt: time.Now(),
		Deadline:  time.Now().Add(40 * time.Millisecond),
	}
	if err := store.Save(futurePlan); err != nil {
		t.Fatal(err)
	}

	cc := NewCommitConfirmed(time.Second)
	cc.Store = store
	cc.Runner = func(_ context.Context, plan RevertPlan) error {
		mu.Lock()
		reverted = append(reverted, plan.ChangeID)
		mu.Unlock()
		return nil
	}
	if err := cc.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Expired plan must have reverted synchronously during Recover.
	mu.Lock()
	gotImmediate := append([]string(nil), reverted...)
	mu.Unlock()
	if len(gotImmediate) != 1 || gotImmediate[0] != "exp-1" {
		t.Fatalf("expected immediate revert of exp-1, got %v", gotImmediate)
	}

	// Future plan must revert after its remaining window, and Store.Delete runs
	// after Runner returns.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(reverted)
		mu.Unlock()
		rem, err := store.List()
		if n == 2 && err == nil && len(rem) == 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	gotAll := append([]string(nil), reverted...)
	mu.Unlock()
	if len(gotAll) != 2 {
		t.Fatalf("expected both exp-1 and fut-1 to revert, got %v", gotAll)
	}
	if rem, err := store.List(); err != nil || len(rem) != 0 {
		t.Fatalf("expected store to be empty after reverts, got %+v err=%v", rem, err)
	}
}

// crashApplier looks at the store while the change runs.
type crashApplier struct {
	fakePlanApplier
	store *PendingStore
	seen  atomic.Bool
}

func (a *crashApplier) Apply(ctx context.Context, managerID, op string, params json.RawMessage) (func(context.Context) error, error) {
	if op == "lock_ssh" {
		_, ok, _ := a.store.Get(managerID)
		a.seen.Store(ok)
		return nil, errors.New("half done")
	}
	return a.fakePlanApplier.Apply(ctx, managerID, op, params)
}

func TestRevertIsOnDiskBeforeTheChangeAndAFailedChangeIsUndone(t *testing.T) {
	store := NewPendingStore(t.TempDir())
	reg := NewRegistry()
	det := &fakeDetector{id: "firewall", state: StateActive}
	det.backend.Store("ufw")
	reg.Register(det)
	reg.SetConfirmed("firewall", "ufw")
	applier := &crashApplier{store: store}
	c, stop := startTestHelper(t, reg, applier, store)
	defer stop()

	resp, err := c.Call(context.Background(), OpManagerApply, "firewall", ApplyArgs{ChangeID: "c1", Op: "lock_ssh"})
	if err != nil || resp.OK {
		t.Fatalf("apply: %+v err=%v", resp, err)
	}
	if !applier.seen.Load() {
		t.Fatal("the change ran before its revert was stored")
	}
	if !slices.Equal(applier.applied, []string{"restore_rule"}) {
		t.Fatalf("ran %v, want the revert", applier.applied)
	}
	if _, ok, _ := store.Get("firewall"); ok {
		t.Fatal("the plan of an undone change is still there")
	}
}

func TestUndeliveredRevertIsKeptAndTriedAgain(t *testing.T) {
	store := NewPendingStore(t.TempDir())
	cc := NewCommitConfirmed(10 * time.Millisecond)
	cc.Store = store
	cc.Retry = 10 * time.Millisecond
	var calls atomic.Int32
	events := make(chan error, 4)
	cc.Runner = func(context.Context, RevertPlan) error {
		if calls.Add(1) < 3 {
			return ErrRevertUnreachable
		}
		return nil
	}
	cc.OnEvent = func(_, _, _ string, err error) { events <- err }
	if err := cc.SchedulePlan(RevertPlan{Manager: "firewall", ChangeID: "c1", Op: "restore_rule"}); err != nil {
		t.Fatal(err)
	}
	next := func() error {
		select {
		case err := <-events:
			return err
		case <-time.After(2 * time.Second):
			t.Fatal("no event")
			return nil
		}
	}
	if err := next(); !errors.Is(err, ErrRevertUnreachable) {
		t.Fatalf("first event: %v", err)
	}
	if err := next(); err != nil || calls.Load() != 3 {
		t.Fatalf("second event: %v after %d calls", err, calls.Load())
	}
	// The outcome is told before the plan is deleted (#1312), so wait for the
	// deletion.
	deadline := time.Now().Add(2 * time.Second)
	for {
		_, ok, _ := store.Get("firewall")
		if !ok && cc.PendingCount() == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the change is still pending")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestFailedCommitKeepsTheRevertScheduled(t *testing.T) {
	cc := NewCommitConfirmed(30 * time.Millisecond)
	cc.Store = NewPendingStore(t.TempDir())
	done := make(chan struct{})
	cc.Runner = func(context.Context, RevertPlan) error { close(done); return nil }
	if err := cc.SchedulePlan(RevertPlan{Manager: "firewall", ChangeID: "c1", Op: "restore_rule"}); err != nil {
		t.Fatal(err)
	}
	if err := cc.ConfirmWith("c1", func() error { return errors.New("no helper") }); err == nil {
		t.Fatal("confirm succeeded")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("not reverted")
	}
}

func TestUnreadablePlanBlocksItsManagerOnly(t *testing.T) {
	dir := t.TempDir()
	store := NewPendingStore(dir)
	if err := os.WriteFile(dir+"/firewall.json", []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(RevertPlan{Manager: "vpn", ChangeID: "c1", Op: "restore_rule"}); err != nil {
		t.Fatal(err)
	}
	cc := NewCommitConfirmed(time.Second)
	cc.Store = store
	if !cc.HasPending("firewall") {
		t.Fatal("an unreadable record must block")
	}
	plans, err := store.List()
	if err == nil || len(plans) != 1 || plans[0].Manager != "vpn" {
		t.Fatalf("plans=%v err=%v", plans, err)
	}
}

func TestConfirmedBackendPersistsAcrossHelperRestart(t *testing.T) {
	storeDir := t.TempDir()
	det := &fakeDetector{id: "firewall", state: StateActive}
	det.backend.Store("ufw")
	applier := &fakeApplier{}

	start := func() (*roothelper.Client, func()) {
		reg := NewRegistry()
		reg.Register(det)
		sock := filepath.Join(t.TempDir(), "helper.sock")
		srv := roothelper.NewServer(roothelper.Options{
			SocketPath:  sock,
			AllowedUIDs: []uint32{uint32(os.Getuid())},
		})
		RegisterHelperOps(srv, HelperConfig{
			Registry:       reg,
			Applier:        applier,
			ConfirmedStore: NewConfirmedStore(storeDir),
			Commits:        NewCommitConfirmed(time.Second),
		})
		stop := roothelpertest.Serve(t, srv, sock)
		return roothelper.NewClient(sock), stop
	}

	ctx := context.Background()
	c1, stop1 := start()

	// Unknown confirmation state does not allow changes.
	resp, err := c1.Call(ctx, OpManagerApply, "firewall", ApplyArgs{Op: "reload"})
	if err != nil || resp.OK || resp.Code != roothelper.CodeRefused {
		stop1()
		t.Fatalf("expected refusal when unconfirmed, got %+v err=%v", resp, err)
	}

	// Confirm ufw and verify apply succeeds.
	resp, err = c1.Call(ctx, OpManagerConfirmBackend, "firewall", ConfirmBackendArgs{Backend: "ufw"})
	if err != nil || !resp.OK {
		stop1()
		t.Fatalf("confirm_backend = %+v err=%v", resp, err)
	}
	resp, err = c1.Call(ctx, OpManagerApply, "firewall", ApplyArgs{Op: "reload"})
	if err != nil || !resp.OK {
		stop1()
		t.Fatalf("apply after confirm = %+v err=%v", resp, err)
	}
	stop1()

	// Restart helper with a fresh Registry and switch backend -> still refused!
	det.backend.Store("firewalld")
	c2, stop2 := start()
	defer stop2()
	resp, err = c2.Call(ctx, OpManagerApply, "firewall", ApplyArgs{Op: "reload"})
	if err != nil || resp.OK || resp.Code != roothelper.CodeRefused {
		t.Fatalf("expected backend_changed refusal after restart, got %+v err=%v", resp, err)
	}
}
