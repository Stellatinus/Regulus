package apps

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestOpsKeepTheStateOfARuntimeInstallPerNode(t *testing.T) {
	o := NewOps()
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	o.now = func() time.Time { return now }
	if o.Get("a") != nil {
		t.Fatal("a node with no operation has a state")
	}
	if !o.Begin("a", OpRuntimeInstall) {
		t.Fatal("could not begin")
	}
	if o.Begin("a", OpRuntimeInstall) {
		t.Error("a second install began while one is running")
	}
	if !o.Begin("b", OpRuntimeInstall) {
		t.Error("another node was blocked by the first")
	}
	if got := o.Get("a"); got == nil || got.State != OpStateRunning || got.Step != StepWaiting {
		t.Fatalf("running state = %+v", got)
	}
	o.Step("a", StepWorking)
	if got := o.Get("a"); got.Step != StepWorking {
		t.Errorf("step = %q", got.Step)
	}

	now = now.Add(time.Minute)
	o.End("a", &Error{Code: ErrHelperFailed, Msg: "no space", Helper: CodeFailed, Args: map[string]string{"k": "v"}})
	got := o.Get("a")
	if got.State != OpStateFailed || got.Code != ErrHelperFailed || got.Helper != CodeFailed || got.Message != "no space" || got.Step != "" || got.Args["k"] != "v" {
		t.Fatalf("failed state = %+v", got)
	}
	// A failed one can be tried again; a finished state does not block.
	if !o.Begin("a", OpRuntimeInstall) {
		t.Error("could not try again after a failure")
	}
	o.End("a", nil)
	if got := o.Get("a"); got.State != OpStateDone {
		t.Errorf("done state = %+v", got)
	}
	// It is forgotten after a while, so a page opened much later says nothing.
	now = now.Add(opKeep + time.Second)
	if o.Get("a") != nil {
		t.Error("a finished state was kept for ever")
	}
	// A plain error still ends it with its text.
	o.Begin("c", OpRuntimeInstall)
	o.End("c", errors.New("boom"))
	if got := o.Get("c"); got.State != OpStateFailed || got.Message != "boom" {
		t.Errorf("plain error = %+v", got)
	}
}

func TestANilOpsDoesNothing(t *testing.T) {
	var o *Ops
	if !o.Begin("a", OpRuntimeInstall) {
		t.Error("a nil record refused")
	}
	o.Step("a", StepWorking)
	o.End("a", nil)
	if o.Get("a") != nil {
		t.Error("a nil record has a state")
	}
}

// #796: an install that is running is in the overview, whoever asks, a second
// one is refused while it runs, and the way it ended is there afterwards.
func TestARuntimeInstallInProgressIsInTheOverview(t *testing.T) {
	se := newSvc(t, false)
	se.s.Ops, se.s.Node = NewOps(), "local"
	se.s.Wait = 5 * time.Second
	ctx := context.Background()

	result := make(chan error, 1)
	go func() {
		_, err := se.s.InstallRuntime(ctx, "ann")
		result <- err
	}()
	var running *OpState
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if running = se.s.Overview(ctx).RuntimeOp; running != nil && RequestPending(Dir(se.s.DataDir)) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if running == nil || running.State != OpStateRunning || running.Op != OpRuntimeInstall {
		t.Fatalf("overview while it runs: %+v", running)
	}
	// Another page, another administrator, a double click: the second is refused.
	if _, err := se.s.InstallRuntime(ctx, "bob"); !IsCode(err, ErrBusy) {
		t.Fatalf("second install while running: %v", err)
	}

	// The helper does its work; the page that asked is gone (a reload) and the
	// state is still there to read.
	if _, err := se.h.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatalf("install: %v", err)
	}
	if done := se.s.Overview(ctx).RuntimeOp; done == nil || done.State != OpStateDone || done.FinishedAt.IsZero() {
		t.Errorf("overview after it ended: %+v", done)
	}
}

func TestAFailedRuntimeInstallSaysWhy(t *testing.T) {
	se := newSvc(t, false)
	se.s.Ops, se.s.Node = NewOps(), "local"
	se.s.Wait = 80 * time.Millisecond
	if _, err := se.s.InstallRuntime(context.Background(), "ann"); !IsCode(err, ErrHelperTimeout) {
		t.Fatalf("err = %v", err)
	}
	got := se.s.Overview(context.Background()).RuntimeOp
	if got == nil || got.State != OpStateFailed || got.Code != ErrHelperTimeout || got.Message == "" {
		t.Fatalf("state = %+v", got)
	}
}
