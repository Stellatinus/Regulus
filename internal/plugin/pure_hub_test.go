package plugin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

func TestManifestPureHubAllowedAndMemoryLimit(t *testing.T) {
	valid := `id: nginx-edge
version: 0.1.0
name: Nginx Edge
api: 1
pure_hub_allowed: true
memory_limit: 128M
components:
  hub:
    command: bin/nginx-edge
`
	m, err := ParseManifest(strings.NewReader(valid))
	if err != nil {
		t.Fatalf("ParseManifest valid: %v", err)
	}
	if !m.PureHubAllowed {
		t.Fatal("expected PureHubAllowed=true")
	}
	if m.MemoryLimit != "128M" {
		t.Fatalf("got MemoryLimit=%q, want 128M", m.MemoryLimit)
	}

	invalidMem := strings.Replace(valid, "128M", "0M", 1)
	if _, err := ParseManifest(strings.NewReader(invalidMem)); err == nil {
		t.Fatal("expected invalid memory_limit 0M to be refused")
	}
}

func TestPluginSetMemoryLimitHelperOp(t *testing.T) {
	dir := t.TempDir()
	pluginsDir := filepath.Join(dir, "plugins")
	systemdDir := filepath.Join(dir, "systemd")

	writePlugin := func(id string, pureAllowed bool) {
		pDir := filepath.Join(pluginsDir, id)
		if err := os.MkdirAll(pDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pDir, "bin"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		allowed := "false"
		if pureAllowed {
			allowed = "true"
		}
		man := "id: " + id + "\nversion: 0.1.0\nname: " + id + "\napi: 1\npure_hub_allowed: " + allowed + "\ncomponents:\n  hub:\n    command: bin\n"
		if err := os.WriteFile(filepath.Join(pDir, "plugin.yaml"), []byte(man), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writePlugin("plain-plugin", false)
	writePlugin("core-proxy", true)

	var mu sync.Mutex
	var calls []string
	sock := filepath.Join(dir, "helper.sock")
	srv := roothelper.NewServer(roothelper.Options{
		SocketPath:  sock,
		AllowedUIDs: []uint32{uint32(os.Getuid())},
	})
	RegisterPureHubOps(srv, PureHubHelperConfig{
		PluginsDir: pluginsDir,
		SystemdDir: systemdDir,
		Run: func(_ context.Context, name string, args ...string) error {
			mu.Lock()
			calls = append(calls, name+" "+strings.Join(args, " "))
			mu.Unlock()
			return nil
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = srv.ListenAndServe(ctx) }()
	for !roothelper.Available(sock) {
		time.Sleep(5 * time.Millisecond)
	}

	c := roothelper.NewClient(sock)

	// Plugin without pure_hub_allowed is refused.
	resp, err := c.Call(ctx, OpPluginSetMemoryLimit, "plain-plugin", SetMemoryLimitArgs{MemoryLimit: "128M"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if resp.OK || resp.Code != roothelper.CodeRefused {
		t.Fatalf("expected CodeRefused, got ok=%v code=%q", resp.OK, resp.Code)
	}

	// Plugin with pure_hub_allowed succeeds and writes limits.conf + runs systemctl.
	resp, err = c.Call(ctx, OpPluginSetMemoryLimit, "core-proxy", SetMemoryLimitArgs{MemoryLimit: "128M"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if !resp.OK {
		t.Fatalf("expected OK, got code=%s msg=%s", resp.Code, resp.Message)
	}
	dropIn, err := os.ReadFile(filepath.Join(systemdDir, "regulus-plugin@core-proxy.service.d", "limits.conf"))
	if err != nil {
		t.Fatalf("limits.conf not written: %v", err)
	}
	if !strings.Contains(string(dropIn), "MemoryMax=128M\n") {
		t.Fatalf("unexpected limits.conf:\n%s", string(dropIn))
	}
	mu.Lock()
	joined := strings.Join(calls, "\n")
	mu.Unlock()
	if !strings.Contains(joined, "systemctl set-property regulus-plugin@core-proxy.service MemoryMax=128M") {
		t.Fatalf("missing set-property call in:\n%s", joined)
	}
}
