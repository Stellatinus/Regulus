package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/roothelper/roothelpertest"
)

func startUpdateHelperServer(t *testing.T, cfg HelperConfig) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "helper.sock")
	srv := roothelper.NewServer(roothelper.Options{
		SocketPath:  sock,
		AllowedUIDs: []uint32{uint32(os.Getuid())},
	})
	RegisterHelperOps(srv, cfg)
	roothelpertest.Serve(t, srv, sock)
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

func TestHelperOpsUpdateRunsNewBinaryHostSyncAndRestartsHelper(t *testing.T) {
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	stateDir := filepath.Join(dir, "state")
	binPath := filepath.Join(dir, "regulus")
	marker := filepath.Join(dir, "host-sync-marker")
	if err := os.MkdirAll(ApplyDir(dataDir), 0o700); err != nil {
		t.Fatal(err)
	}

	oldScript := "#!/bin/sh\nif [ \"$1\" = \"version\" ]; then echo \"1.0.0\"; exit 0; fi\nif [ \"$1\" = \"host-sync\" ]; then echo \"old\" > " + marker + "; exit 0; fi\nexit 1\n"
	if err := os.WriteFile(binPath, []byte(oldScript), 0o755); err != nil {
		t.Fatal(err)
	}
	newScript := "#!/bin/sh\nif [ \"$1\" = \"version\" ]; then echo \"1.1.0\"; exit 0; fi\nif [ \"$1\" = \"host-sync\" ]; then echo \"new\" > " + marker + "; exit 0; fi\nexit 1\n"

	v, _ := ParseVersion("1.1.0")
	archive := tarball(t, map[string]string{"LICENSE": "license", "regulus": newScript})
	name := ArchiveName(v, runtime.GOOS, runtime.GOARCH)
	sum := sha256.Sum256(archive)
	stageDir := filepath.Join(dataDir, "updates", "1.1.0")
	if err := os.MkdirAll(stageDir, 0o700); err != nil {
		t.Fatal(err)
	}
	meta, _ := json.Marshal(Staged{Version: "1.1.0", Tag: "v1.1.0", Archive: name, Verified: VerifiedSignature, Signed: true})
	for file, data := range map[string][]byte{
		name:          archive,
		checksumsName: []byte(hex.EncodeToString(sum[:]) + "  " + name + "\n"),
		bundleName:    []byte("{}"),
		metaName:      meta,
	} {
		if err := os.WriteFile(filepath.Join(stageDir, file), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var cmds []string
	sock := startUpdateHelperServer(t, HelperConfig{
		HubDataDir: dataDir,
		StateDir:   stateDir,
		Binary:     binPath,
		Policy:     &Policy{},
		SyncApply:  true,
		Verifier:   &fakeVerifier{},
		Run: func(ctx context.Context, cmd string, args ...string) ([]byte, error) {
			cmds = append(cmds, cmd+" "+strings.Join(args, " "))
			if cmd == "systemctl" {
				return nil, nil
			}
			if cmd == binPath || strings.HasSuffix(cmd, ".regulus.update") {
				return exec.CommandContext(ctx, cmd, args...).CombinedOutput()
			}
			return nil, errors.New("unexpected command " + cmd)
		},
		Probe: func(context.Context, time.Time) (string, error) {
			return "1.1.0", nil
		},
	})

	c := roothelper.NewClient(sock)
	resp, err := c.Call(context.Background(), OpUpdateApply, "1.1.0", UpdateHelperArgs{Role: "hub", RequestedBy: "admin"})
	if err != nil {
		t.Fatalf("Call update.apply: %v", err)
	}
	if !resp.OK {
		t.Fatalf("update.apply failed: %s: %s", resp.Code, resp.Message)
	}

	gotMarker, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("host-sync marker not written: %v", err)
	}
	if strings.TrimSpace(string(gotMarker)) != "new" {
		t.Fatalf("host-sync ran from %q, want \"new\"", strings.TrimSpace(string(gotMarker)))
	}

	wantRestart := "systemctl try-restart --no-block regulus-helper.service"
	foundRestart := false
	for _, cmd := range cmds {
		if cmd == wantRestart {
			foundRestart = true
			break
		}
	}
	if !foundRestart {
		t.Fatalf("expected %q in commands %v", wantRestart, cmds)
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
