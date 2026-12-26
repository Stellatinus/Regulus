package apt

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

func startAptHelperServer(t *testing.T, cfg HelperConfig) string {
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

type runnerFn func(context.Context, string, ...string) ([]byte, error)

func (f runnerFn) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return f(ctx, name, args...)
}

func TestAptHelperOpsOptInAndValidation(t *testing.T) {
	dir := t.TempDir()
	allowed := false
	var ran [][]string
	sock := startAptHelperServer(t, HelperConfig{
		AgentDataDir: dir,
		SyncApply:    true,
		PrivilegedAllowed: func(role string) bool {
			return allowed
		},
		Run: runnerFn(func(_ context.Context, name string, args ...string) ([]byte, error) {
			ran = append(ran, append([]string{name}, args...))
			return []byte("ok\n"), nil
		}),
	})
	c := roothelper.NewClient(sock)
	ctx := context.Background()

	// Refused when privileged-actions opt-in is off (SEC-2).
	resp, err := c.Call(ctx, OpUpdate, "req-1", HelperArgs{Role: "agent"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if resp.OK || resp.Code != roothelper.CodeRefused {
		t.Fatalf("got ok=%v code=%q, want %q", resp.OK, resp.Code, roothelper.CodeRefused)
	}

	allowed = true

	// Protected package in apt.upgrade_selected is refused.
	resp, err = c.Call(ctx, OpUpgradeSelected, "req-2", HelperArgs{Role: "agent", Packages: []string{"regulus"}})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if resp.OK || resp.Code != roothelper.CodeInvalidRequest {
		t.Fatalf("protected package got ok=%v code=%q, want %q", resp.OK, resp.Code, roothelper.CodeInvalidRequest)
	}

	// Valid apt.update runs and writes result.json.
	resp, err = c.Call(ctx, OpUpdate, "req-3", HelperArgs{Role: "agent", RequestedBy: "admin"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if !resp.OK {
		t.Fatalf("apt.update failed: %s: %s", resp.Code, resp.Message)
	}
	if len(ran) != 1 {
		t.Fatalf("expected 1 command run, got %v", ran)
	}
	res, ok := ReadResult(Dir(dir))
	if !ok || res.ID != "req-3" || res.Outcome != OutcomeDone {
		t.Fatalf("ReadResult = %+v (ok=%v)", res, ok)
	}
}
