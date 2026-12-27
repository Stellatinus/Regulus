package store

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/plugin"
	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/roothelper/roothelpertest"
)

func TestUnifiedRootHelperPluginInstallUpdateRollbackRemove(t *testing.T) {
	e := newEnv2(t, "0.1.0", "0.2.0")

	sock := filepath.Join(t.TempDir(), "helper.sock")
	srv := roothelper.NewServer(roothelper.Options{
		SocketPath:  sock,
		AllowedUIDs: []uint32{uint32(os.Getuid())},
	})
	RegisterHelperOps(srv, HelperConfig{
		Settings: func() (HelperSettings, error) {
			return HelperSettings{DataDir: e.data, PluginsDir: e.plugins, Sources: e.app.Sources}, nil
		},
		StateDir: t.TempDir(), Verifier: e.ver, OwnerUID: os.Getuid(), Now: e.app.Now,
	})

	ctx := context.Background()
	roothelpertest.Serve(t, srv, sock)

	e.inst.HelperClient = roothelper.NewClient(sock)

	// 1. Install 0.1.0 through the unified root helper.
	out, err := e.inst.Install(ctx, "admin", "disks", "0.1.0", "test")
	if err != nil {
		t.Fatalf("Install 0.1.0: %v", err)
	}
	if out.Version != "0.1.0" {
		t.Fatalf("installed version = %q, want 0.1.0", out.Version)
	}
	if got := plugin.ListInstalled(e.plugins); len(got) != 1 || got[0].Version != "0.1.0" {
		t.Fatalf("ListInstalled = %+v", got)
	}

	// 2. Update to 0.2.0 (keeps 0.1.0 as previous).
	out, err = e.inst.Update(ctx, "admin", "disks", "0.2.0")
	if err != nil {
		t.Fatalf("Update 0.2.0: %v", err)
	}
	if out.Version != "0.2.0" || out.From != "0.1.0" {
		t.Fatalf("update outcome = %+v", out)
	}

	// 3. Rollback to 0.1.0, then simulate unhealthy rollback -> undone back to 0.2.0 (ENG-5).
	e.inst.HealthWait = 100 * time.Millisecond
	e.inst.HealthPoll = 10 * time.Millisecond
	e.inst.Health = func(id string) (string, string, bool) {
		return "failed", "crash on boot", true
	}
	if _, err := e.inst.Rollback(ctx, "admin", "disks"); err == nil {
		t.Fatal("expected rollback to fail and undo when plugin is unhealthy")
	}
	if got := plugin.ListInstalled(e.plugins); len(got) != 1 || got[0].Version != "0.2.0" {
		t.Fatalf("after undone rollback, version = %+v, want 0.2.0", got)
	}

	// 4. Healthy rollback succeeds.
	e.inst.Health = func(id string) (string, string, bool) {
		return "running", "", true
	}
	out, err = e.inst.Rollback(ctx, "admin", "disks")
	if err != nil {
		t.Fatalf("healthy Rollback: %v", err)
	}
	if out.Version != "0.1.0" {
		t.Fatalf("rollback version = %q, want 0.1.0", out.Version)
	}

	// 5. Refusal on invalid plugin ID (ARCH-4).
	resp, err := e.inst.HelperClient.Call(ctx, OpPluginInstall, "../escape", HelperArgs{Version: "0.1.0", Source: "test"})
	if err != nil {
		t.Fatalf("Call invalid id: %v", err)
	}
	if resp.OK || resp.Code != roothelper.CodeInvalidRequest {
		t.Fatalf("expected invalid request refusal, got %+v", resp)
	}

	// 6. Remove plugin through the unified root helper.
	if _, err := e.inst.Remove(ctx, "admin", "disks"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if got := plugin.ListInstalled(e.plugins); len(got) != 0 {
		t.Fatalf("after Remove, installed = %+v, want empty", got)
	}
}

func TestUnifiedRootHelperReportsProgress(t *testing.T) {
	e := newEnv2(t, "0.1.0", "0.2.0")

	sock := filepath.Join(t.TempDir(), "helper.sock")
	srv := roothelper.NewServer(roothelper.Options{
		SocketPath:  sock,
		AllowedUIDs: []uint32{uint32(os.Getuid())},
	})
	sawInstalling := make(chan struct{})
	srv.Register(roothelper.OpSpec{
		Name:  OpPluginInstall,
		Level: roothelper.LevelAdmin,
		Handler: func(_ context.Context, req roothelper.Request) roothelper.Response {
			var args HelperArgs
			_ = json.Unmarshal(req.Args, &args)
			_ = os.MkdirAll(ApplyDir(e.data), 0o750)
			_ = writeProgress(ApplyDir(e.data), Progress{RequestID: args.RequestID, Step: StepInstalling})
			// Wait until the installer's poller observes StepInstalling.
			deadline := time.After(2 * time.Second)
			for {
				if p, ok := e.inst.Progress(); ok && p.Step == StepInstalling {
					close(sawInstalling)
					break
				}
				select {
				case <-deadline:
					return roothelper.ErrorResponse(roothelper.CodeOperationFailed, "installer did not observe helper progress")
				case <-time.After(5 * time.Millisecond):
				}
			}
			return roothelper.OKResponse(Result{RequestID: args.RequestID, Outcome: OutcomeApplied, Version: args.Version})
		},
	})
	roothelpertest.Serve(t, srv, sock)

	e.inst.HelperClient = roothelper.NewClient(sock)
	e.inst.Poll = 5 * time.Millisecond

	if _, err := e.inst.Install(context.Background(), "admin", "disks", "0.1.0", "test"); err != nil {
		t.Fatalf("Install: %v", err)
	}
	select {
	case <-sawInstalling:
	default:
		t.Fatal("expected installer to observe StepInstalling from unified helper")
	}
}
