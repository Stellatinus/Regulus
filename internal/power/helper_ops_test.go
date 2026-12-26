package power

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

type runnerFn func(context.Context, string, ...string) error

func (f runnerFn) Run(ctx context.Context, name string, args ...string) error {
	return f(ctx, name, args...)
}

func startPowerHelperServer(t *testing.T, cfg HelperConfig) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "helper.sock")
	srv := roothelper.NewServer(roothelper.Options{
		SocketPath:  sock,
		AllowedUIDs: []uint32{uint32(os.Getuid())},
	})
	RegisterHelperOps(srv, cfg)
	// Listen before returning: the socket file exists before listen(2) (#1287).
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = srv.Serve(ctx, ln) }()
	return sock
}

func TestPowerHelperOpsOptIn(t *testing.T) {
	dir := t.TempDir()
	allowed := false
	var ran []string
	sock := startPowerHelperServer(t, HelperConfig{
		AgentDataDir: dir,
		PrivilegedAllowed: func(role string) bool {
			return allowed
		},
		Run: runnerFn(func(_ context.Context, name string, args ...string) error {
			ran = append(ran, name+" "+args[0])
			return nil
		}),
	})
	c := roothelper.NewClient(sock)
	ctx := context.Background()

	// Refused when privileged-actions opt-in is off (SEC-2).
	resp, err := c.Call(ctx, OpReboot, "p-1", HelperArgs{Role: "agent"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if resp.OK || resp.Code != roothelper.CodeRefused {
		t.Fatalf("got ok=%v code=%q, want %q", resp.OK, resp.Code, roothelper.CodeRefused)
	}

	allowed = true
	resp, err = c.Call(ctx, OpPoweroff, "p-2", HelperArgs{Role: "agent", RequestedBy: "admin"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if !resp.OK {
		t.Fatalf("system.poweroff failed: %s: %s", resp.Code, resp.Message)
	}
	if len(ran) != 1 || ran[0] != "systemctl poweroff" {
		t.Fatalf("ran = %v, want [systemctl poweroff]", ran)
	}
	res, ok := ReadResult(Dir(dir))
	if !ok || res.ID != "p-2" || res.Outcome != OutcomeAccepted {
		t.Fatalf("ReadResult = %+v (ok=%v)", res, ok)
	}
}
