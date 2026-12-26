package update

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

func startUpdateHelperServer(t *testing.T, cfg HelperConfig) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "helper.sock")
	srv := roothelper.NewServer(roothelper.Options{
		SocketPath:  sock,
		AllowedUIDs: []uint32{uint32(os.Getuid())},
	})
	RegisterHelperOps(srv, cfg)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = srv.ListenAndServe(ctx) }()
	for !roothelper.Available(sock) {
		if ctx.Err() != nil {
			t.Fatal("server did not start")
		}
	}
	return sock
}

func TestHelperOpsRejectsInvalidInputs(t *testing.T) {
	dir := t.TempDir()
	sock := startUpdateHelperServer(t, HelperConfig{
		HubDataDir: dir,
		StateDir:   filepath.Join(dir, "state"),
		SyncApply:  true,
	})
	c := roothelper.NewClient(sock)
	ctx := context.Background()

	// Invalid version in update.apply.
	resp, err := c.Call(ctx, OpUpdateApply, "not-a-version", UpdateHelperArgs{Role: "hub"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if resp.OK || resp.Code != roothelper.CodeInvalidRequest {
		t.Fatalf("got ok=%v code=%q, want invalid_request", resp.OK, resp.Code)
	}

	// Invalid role in update.apply.
	resp, err = c.Call(ctx, OpUpdateApply, "1.2.3", UpdateHelperArgs{Role: "other"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if resp.OK || resp.Code != roothelper.CodeInvalidRequest {
		t.Fatalf("got ok=%v code=%q, want invalid_request", resp.OK, resp.Code)
	}

	// Empty items in update.host-repair.
	resp, err = c.Call(ctx, OpUpdateHostRepair, "", HostRepairHelperArgs{Role: "hub", Items: nil})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if resp.OK || resp.Code != roothelper.CodeInvalidRequest {
		t.Fatalf("got ok=%v code=%q, want invalid_request", resp.OK, resp.Code)
	}
}

func TestHelperOpsHostRepairAndRecover(t *testing.T) {
	dir := t.TempDir()
	var repaired []string
	sock := startUpdateHelperServer(t, HelperConfig{
		HubDataDir: dir,
		StateDir:   filepath.Join(dir, "state"),
		RepairHost: func(_ context.Context, items []string) ([]string, error) {
			repaired = append([]string(nil), items...)
			return []string{"wrote unit:regulus-helper.socket"}, nil
		},
	})
	c := roothelper.NewClient(sock)
	ctx := context.Background()

	resp, err := c.Call(ctx, OpUpdateHostRepair, "", HostRepairHelperArgs{
		Role:        "hub",
		Items:       []string{"unit:regulus-helper.socket"},
		RequestedBy: "admin",
	})
	if err != nil {
		t.Fatalf("Call host-repair: %v", err)
	}
	if !resp.OK {
		t.Fatalf("host-repair failed: %s: %s", resp.Code, resp.Message)
	}
	if len(repaired) != 1 || repaired[0] != "unit:regulus-helper.socket" {
		t.Fatalf("repaired=%v, want [unit:regulus-helper.socket]", repaired)
	}
	hr, ok := ReadHostRepair(ApplyDir(dir))
	if !ok || hr.State != RepairDone {
		t.Fatalf("ReadHostRepair: ok=%v state=%q", ok, hr.State)
	}

	resp, err = c.Call(ctx, OpUpdateRecover, "", UpdateHelperArgs{Role: "hub"})
	if err != nil {
		t.Fatalf("Call recover: %v", err)
	}
	if !resp.OK {
		t.Fatalf("recover failed: %s: %s", resp.Code, resp.Message)
	}
}

func TestHelperOpsHostRepairRequiresPrivilegedOptIn(t *testing.T) {
	dir := t.TempDir()
	allowed := false
	sock := startUpdateHelperServer(t, HelperConfig{
		HubDataDir: dir,
		StateDir:   filepath.Join(dir, "state"),
		RepairHost: func(_ context.Context, items []string) ([]string, error) {
			return items, nil
		},
		PrivilegedAllowed: func(role string) bool {
			return allowed
		},
	})
	c := roothelper.NewClient(sock)
	ctx := context.Background()

	resp, err := c.Call(ctx, OpUpdateHostRepair, "", HostRepairHelperArgs{
		Role:  "agent",
		Items: []string{"unit:regulus-helper.socket"},
	})
	if err != nil {
		t.Fatalf("Call host-repair: %v", err)
	}
	if resp.OK || resp.Code != roothelper.CodeRefused {
		t.Fatalf("got ok=%v code=%q, want %q", resp.OK, resp.Code, roothelper.CodeRefused)
	}

	allowed = true
	resp, err = c.Call(ctx, OpUpdateHostRepair, "", HostRepairHelperArgs{
		Role:  "agent",
		Items: []string{"unit:regulus-helper.socket"},
	})
	if err != nil {
		t.Fatalf("Call host-repair when allowed: %v", err)
	}
	if !resp.OK {
		t.Fatalf("host-repair when allowed failed: %s: %s", resp.Code, resp.Message)
	}
}

// Without the node's opt-in the Repair button of the hub still works, through
// the request the update helper reads (#1011).
func TestHostRepairFallsBackToTheUpdateHelperWhenRefused(t *testing.T) {
	r := newApplyRig(t)
	ran := false
	r.m.opts.HelperSocket = startUpdateHelperServer(t, HelperConfig{
		HubDataDir: t.TempDir(),
		StateDir:   t.TempDir(),
		RepairHost: func(_ context.Context, items []string) ([]string, error) {
			ran = true
			return items, nil
		},
		PrivilegedAllowed: func(string) bool { return false },
	})
	if _, err := r.m.RequestHostRepair(t.Context(), "admin", []string{"unit:regulus-apps.path"}); err != nil {
		t.Fatalf("RequestHostRepair: %v", err)
	}
	req, ok := ReadRequest(r.m.opts.ApplyDir)
	if !ok || req.Action != ActionHostRepair {
		t.Fatalf("request = %+v (%v), want a host repair left for the update helper", req, ok)
	}
	if ran {
		t.Fatal("the unified helper repaired without the opt-in")
	}
}

func TestHostRepairTaken(t *testing.T) {
	for code, want := range map[string]struct{ taken, failed bool }{
		"":                              {taken: true},
		roothelper.CodeRefused:          {},
		roothelper.CodeUnknownOperation: {},
		roothelper.CodeBusy:             {failed: true},
	} {
		resp := roothelper.Response{OK: code == "", Code: code}
		taken, err := HostRepairTaken(resp)
		if taken != want.taken || (err != nil) != want.failed {
			t.Errorf("%q: taken=%v err=%v", code, taken, err)
		}
	}
}
