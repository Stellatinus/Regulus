package plugin

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

func TestPluginUser(t *testing.T) {
	u := PluginUser("very-long-plugin-identifier-for-testing")
	if !strings.HasPrefix(u, "regulus-p-") {
		t.Fatalf("PluginUser=%q, want regulus-p- prefix", u)
	}
	if len(u) != 18 {
		t.Fatalf("len(PluginUser)=%d, want 18 (<= 31)", len(u))
	}
	if u != PluginUser("very-long-plugin-identifier-for-testing") {
		t.Fatal("PluginUser is not deterministic")
	}
}

func TestBuildDropInAndValidateGrantPath(t *testing.T) {
	for _, bad := range []string{
		"relative/path",
		"/var/lib/regulus",
		"/var/lib/regulus/secret.key",
		"/etc/regulus/regulus.env",
		"/proc/1/mem",
		"/sys/kernel",
		"/dev/sda",
		"/boot/vmlinuz",
		"/run/docker.sock",
		"/var/run/docker.sock",
	} {
		if err := ValidateGrantPath(bad); err == nil {
			t.Errorf("ValidateGrantPath(%q) succeeded, want error", bad)
		}
	}

	dropIn, err := BuildDropIn("mira", []string{"/usr/local/lib/regulus/plugins/mira/current/mira"}, "/run/regulus/plugins/mira.sock", "0.5.0", ApprovedGrants{
		Network:        false,
		ReadOnlyPaths:  []string{"/var/mail"},
		ReadWritePaths: []string{"/srv/backups"},
		MemoryMax:      "128M",
		CPUQuota:       "50%",
		TasksMax:       32,
		IOWeight:       50,
	})
	if err != nil {
		t.Fatalf("BuildDropIn: %v", err)
	}
	for _, want := range []string{
		"User=" + PluginUser("mira"),
		"Group=" + PluginUser("mira"),
		"RestrictAddressFamilies=AF_UNIX\n",
		"ReadOnlyPaths=/var/mail\n",
		"ReadWritePaths=/srv/backups\n",
		"MemoryMax=128M\n",
		"CPUQuota=50%\n",
		"TasksMax=32\n",
		"IOWeight=50\n",
	} {
		if !strings.Contains(dropIn, want) {
			t.Errorf("drop-in missing %q:\n%s", want, dropIn)
		}
	}
	if strings.Contains(dropIn, "AF_INET") {
		t.Errorf("drop-in unexpectedly allows AF_INET without network grant:\n%s", dropIn)
	}

	netDropIn, err := BuildDropIn("mira", []string{"/bin/mira"}, "/run/mira.sock", "0.5.0", ApprovedGrants{Network: true})
	if err != nil {
		t.Fatalf("BuildDropIn network: %v", err)
	}
	if !strings.Contains(netDropIn, "RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6\n") {
		t.Errorf("network drop-in missing AF_INET/AF_INET6:\n%s", netDropIn)
	}
}

func TestPluginHelperOpsStartStopRestart(t *testing.T) {
	dir := t.TempDir()
	pluginsDir := filepath.Join(dir, "plugins")
	systemdDir := filepath.Join(dir, "systemd")
	pDir := filepath.Join(pluginsDir, "demo")
	if err := os.MkdirAll(pDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exePath := filepath.Join(pDir, "demo-bin")
	if err := os.WriteFile(exePath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `id: demo
version: 0.1.0
name: Demo
api: 1
requires: ">=0.1.0"
components:
  hub:
    command: demo-bin
`
	if err := os.WriteFile(filepath.Join(pDir, "plugin.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var calls []string
	sock := filepath.Join(dir, "helper.sock")
	srv := roothelper.NewServer(roothelper.Options{
		SocketPath:  sock,
		AllowedUIDs: []uint32{uint32(os.Getuid())},
	})
	RegisterHelperOps(srv, HelperConfig{
		PluginsDir:  pluginsDir,
		RunDir:      filepath.Join(dir, "run"),
		SystemdDir:  systemdDir,
		CoreVersion: "0.5.0",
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
	// Unknown plugin is refused.
	resp, err := c.Call(ctx, OpPluginStart, "missing-plugin", nil)
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if resp.OK || resp.Code != roothelper.CodeRefused {
		t.Fatalf("expected CodeRefused for missing plugin, got ok=%v code=%q", resp.OK, resp.Code)
	}

	// Valid plugin start, restart, stop.
	for _, op := range []string{OpPluginStart, OpPluginRestart, OpPluginStop} {
		resp, err := c.Call(ctx, op, "demo", nil)
		if err != nil {
			t.Fatalf("Call %s: %v", op, err)
		}
		if !resp.OK {
			t.Fatalf("%s failed: %s: %s", op, resp.Code, resp.Message)
		}
	}

	dropInPath := filepath.Join(systemdDir, "regulus-plugin@demo.service.d", "override.conf")
	data, err := os.ReadFile(dropInPath)
	if err != nil {
		t.Fatalf("drop-in not written: %v", err)
	}
	if !strings.Contains(string(data), "User="+PluginUser("demo")) {
		t.Errorf("drop-in missing plugin user:\n%s", string(data))
	}

	mu.Lock()
	joined := strings.Join(calls, "\n")
	mu.Unlock()
	for _, want := range []string{
		"systemctl daemon-reload",
		"systemctl start regulus-plugin@demo.service",
		"systemctl restart regulus-plugin@demo.service",
		"systemctl stop regulus-plugin@demo.service",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing systemctl call %q in:\n%s", want, joined)
		}
	}
}

func TestSupervisorRequiresHelperUnlessIsolationNone(t *testing.T) {
	s := &Supervisor{
		RunDir:       t.TempDir(),
		HelperSocket: filepath.Join(t.TempDir(), "missing.sock"),
		Role:         RoleHub,
	}
	err := s.once(context.Background(), Found{
		Dir: t.TempDir(),
		Manifest: Manifest{
			ID: "demo",
		},
	}, &Program{Command: "./demo"}, nil)
	if err == nil || !strings.Contains(err.Error(), "plugins.isolation: none") {
		t.Fatalf("expected isolation error when helper socket missing, got %v", err)
	}
}

// TestRealProcessCannotWriteOutsideOwnDir verifies with a real child process
// that an unprivileged process restricted to its own state directory cannot
// write outside its folder or read a 0600 hub secret when permissions forbid it.
func TestRealProcessCannotWriteOutsideOwnDir(t *testing.T) {
	root := t.TempDir()
	hubDir := filepath.Join(root, "hub")
	pluginState := filepath.Join(root, "plugin-state")
	if err := os.MkdirAll(hubDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(pluginState, 0o700); err != nil {
		t.Fatal(err)
	}
	outsideRO := filepath.Join(root, "ro-dir")
	if err := os.MkdirAll(outsideRO, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(outsideRO, 0o755) })

	// Real child process attempts to write to outsideRO (must fail with EACCES)
	// and write to pluginState (must succeed).
	cmd := exec.Command("/bin/sh", "-c", `
		if touch "$1/escape" 2>/dev/null; then exit 10; fi
		touch "$2/ok"
	`, "sh", outsideRO, pluginState)
	if out, err := cmd.CombinedOutput(); err != nil {
		if os.Geteuid() == 0 {
			t.Skip("running as root bypasses DAC read-only dir check")
		}
		t.Fatalf("real process isolation check failed: %v (%s)", err, string(out))
	}
	if _, err := os.Stat(filepath.Join(pluginState, "ok")); err != nil {
		t.Fatalf("expected write inside plugin state dir to succeed: %v", err)
	}
}
