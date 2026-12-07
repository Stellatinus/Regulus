package update

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func repairInstaller(t *testing.T) (*Installer, string) {
	t.Helper()
	data, state := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(ApplyDir(data), 0o700); err != nil {
		t.Fatal(err)
	}
	return &Installer{
		DataDir: data, StateDir: state, Log: slog.New(slog.DiscardHandler),
		Now: func() time.Time { return time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC) },
	}, ApplyDir(data)
}

func TestARepairRequestIsQueuedThenDoneAsRoot(t *testing.T) {
	in, dir := repairInstaller(t)
	ids := []string{"unit:regulus-apps.path", "unit:regulus-apps.service"}
	if err := WriteRequest(dir, ApplyRequest{Action: ActionHostRepair, Items: ids, RequestedBy: "admin"}); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Apply(t.Context()); !errors.Is(err, ErrRepairQueued) {
		t.Fatalf("Apply: %v, want ErrRepairQueued", err)
	}
	if _, ok := ReadRequest(dir); ok {
		t.Error("the request was left in place: systemd would start the helper again")
	}
	if r, ok := ReadHostRepair(dir); !ok || r.State != RepairQueued || r.RequestedBy != "admin" {
		t.Errorf("queued result = %+v, %v", r, ok)
	}
	if _, ok := ReadResult(dir); ok {
		t.Error("a repair overwrote the result of the last update")
	}
	if !in.RepairPending() {
		t.Fatal("nothing queued")
	}

	var got []string
	res, did := in.RunRepair(t.Context(), func(_ context.Context, ids []string) ([]string, error) {
		got = ids
		return []string{"wrote x"}, nil
	})
	if !did || res.State != RepairDone || !reflect.DeepEqual(got, ids) || len(res.Changes) != 1 {
		t.Fatalf("RunRepair = %+v, %v (ids %v)", res, did, got)
	}
	if r, _ := ReadHostRepair(dir); r.State != RepairDone {
		t.Errorf("result for the hub = %+v", r)
	}
	if in.RepairPending() {
		t.Error("the queue file is still there")
	}
	if _, did := in.RunRepair(t.Context(), nil); did {
		t.Error("a second run found something to do")
	}
}

func TestAFailedRepairIsReportedAndNotRepeated(t *testing.T) {
	in, dir := repairInstaller(t)
	_ = WriteRequest(dir, ApplyRequest{Action: ActionHostRepair, Items: []string{"unit:nope"}})
	_, _ = in.Apply(t.Context())
	res, did := in.RunRepair(t.Context(), func(context.Context, []string) ([]string, error) {
		return nil, errors.New("not something that is missing")
	})
	if !did || res.State != RepairFailed || res.Error == "" {
		t.Fatalf("%+v, %v", res, did)
	}
	if in.RepairPending() {
		t.Error("a failed repair stays queued")
	}
}

func TestARepairRequestWithoutItemsIsRefused(t *testing.T) {
	for _, items := range [][]string{nil, {""}, make([]string, maxRepairItems+1)} {
		in, dir := repairInstaller(t)
		_ = WriteRequest(dir, ApplyRequest{Action: ActionHostRepair, Items: items})
		if _, err := in.Apply(t.Context()); err == nil || errors.Is(err, ErrRepairQueued) {
			t.Errorf("items %d: %v, want a refusal", len(items), err)
		}
		if in.RepairPending() {
			t.Errorf("items %d: queued", len(items))
		}
		if r, _ := ReadHostRepair(dir); r.State != RepairFailed {
			t.Errorf("items %d: %+v", len(items), r)
		}
	}
}

func TestAGarbledQueueFileDoesNothing(t *testing.T) {
	in, _ := repairInstaller(t)
	if err := os.WriteFile(filepath.Join(in.StateDir, hostRepairQueueName), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	called := false
	res, did := in.RunRepair(t.Context(), func(context.Context, []string) ([]string, error) { called = true; return nil, nil })
	if !did || called || res.State != RepairFailed {
		t.Errorf("%+v, %v, called %v", res, did, called)
	}
}

func TestHubRequestsARepairAndSeesTheResult(t *testing.T) {
	r := newApplyRig(t)
	ids := []string{"unit:regulus-apps.path"}
	st, err := r.m.RequestHostRepair(t.Context(), "admin", ids)
	if err != nil {
		t.Fatal(err)
	}
	if !st.HostRepairing || st.Applying || st.ApplyStalled {
		t.Errorf("a repair request is shown as an update: %+v", st)
	}
	req, ok := ReadRequest(r.m.opts.ApplyDir)
	if !ok || req.Action != ActionHostRepair || !reflect.DeepEqual(req.Items, ids) || req.RequestedBy != "admin" {
		t.Fatalf("request = %+v, %v", req, ok)
	}
	if !hasActor(r.audit, EventHostRepairRequested, "admin") {
		t.Errorf("events = %+v", r.audit.events)
	}
	if _, err := r.m.RequestHostRepair(t.Context(), "admin", ids); !errors.Is(err, ErrRepairBusy) {
		t.Errorf("second request: %v", err)
	}
	if _, err := r.m.Apply(t.Context(), "admin", ApplyOptions{}); !errors.Is(err, ErrRepairBusy) {
		t.Errorf("an update while a repair waits: %v", err)
	}
	if rq, _ := ReadRequest(r.m.opts.ApplyDir); rq.Action != ActionHostRepair {
		t.Error("the repair request was replaced by an update")
	}

	// The helper answers.
	_ = os.Remove(filepath.Join(r.m.opts.ApplyDir, requestName))
	_ = writeJSON(filepath.Join(r.m.opts.ApplyDir, hostRepairName),
		HostRepairResult{State: RepairDone, Items: ids, Changes: []string{"wrote it"}, RequestedBy: "admin", At: r.clock.UTC()}, 0o644)
	st = r.status(t)
	if st.HostRepairing || st.HostRepair == nil || st.HostRepair.State != RepairDone {
		t.Errorf("after: %+v", st)
	}
	if !hasActor(r.audit, EventHostRepaired, "admin") {
		t.Errorf("events = %+v", r.audit.events)
	}
	n := len(r.audit.events)
	_ = r.status(t)
	if len(r.audit.events) != n {
		t.Error("the result was recorded twice")
	}
}

func TestHostRepairRefusals(t *testing.T) {
	r := newRig(t, "0.1.0", "0.2.0")
	if _, err := r.m.RequestHostRepair(t.Context(), "admin", []string{"unit:x"}); !errors.Is(err, ErrApplyDisabled) {
		t.Errorf("disabled: %v", err)
	}
	r = newApplyRig(t)
	if _, err := r.m.RequestHostRepair(t.Context(), "admin", nil); !errors.Is(err, ErrNoRepairItems) {
		t.Errorf("no items: %v", err)
	}
	if _, err := r.m.Apply(t.Context(), "admin", ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.m.RequestHostRepair(t.Context(), "admin", []string{"unit:x"}); !errors.Is(err, ErrRepairBusy) {
		t.Errorf("while an update waits: %v", err)
	}
}
