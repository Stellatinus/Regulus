package smart

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

type runnerFn func(ctx context.Context, smartctl, device string, limit int) ([]byte, bool, int, error)

func (f runnerFn) Run(ctx context.Context, smartctl, device string, limit int) ([]byte, bool, int, error) {
	return f(ctx, smartctl, device, limit)
}

func startSmartHelperServer(t *testing.T, cfg HelperConfig) string {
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

func TestSmartHelperOpsOptInAndRead(t *testing.T) {
	dir := t.TempDir()
	sysBlock := filepath.Join(dir, "sysblock")
	if err := os.MkdirAll(filepath.Join(sysBlock, "sda"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sysBlock, "sda", "size"), []byte("1024\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeCtl := filepath.Join(dir, "smartctl")
	if err := os.WriteFile(fakeCtl, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	allowed := false
	sock := startSmartHelperServer(t, HelperConfig{
		AgentDataDir: dir,
		SysBlock:     sysBlock,
		Smartctl:     fakeCtl,
		Allowed: func(role string) bool {
			return allowed
		},
		Run: runnerFn(func(_ context.Context, _, device string, _ int) ([]byte, bool, int, error) {
			return []byte(`{"device":{"name":"/dev/` + device + `"},"smart_status":{"passed":true}}`), false, 0, nil
		}),
	})
	c := roothelper.NewClient(sock)
	ctx := context.Background()

	// Refused when smart opt-in is off (SEC-2).
	resp, err := c.Call(ctx, OpDiskSmartRead, "s-1", HelperArgs{Role: "agent"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if resp.OK || resp.Code != roothelper.CodeRefused {
		t.Fatalf("got ok=%v code=%q, want %q", resp.OK, resp.Code, roothelper.CodeRefused)
	}

	allowed = true
	resp, err = c.Call(ctx, OpDiskSmartRead, "s-2", HelperArgs{Role: "agent"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if !resp.OK {
		t.Fatalf("disk.smart_read failed: %s: %s", resp.Code, resp.Message)
	}
	var res Result
	if err := json.Unmarshal(resp.Data, &res); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}
	if res.ID != "s-2" || res.Outcome != OutcomeDone || len(res.Devices) != 1 || res.Devices[0].Name != "sda" {
		t.Fatalf("unexpected result: %+v", res)
	}
}
