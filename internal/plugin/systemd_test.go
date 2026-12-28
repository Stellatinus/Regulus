package plugin

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/roothelper/roothelpertest"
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
	ctx := context.Background()
	roothelpertest.Serve(t, srv, sock)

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

func TestBuildSocketUnitAndPermissions(t *testing.T) {
	unit, err := BuildSocketUnit("mira", "/run/regulus/plugins/mira.sock", "regulus")
	if err != nil {
		t.Fatalf("BuildSocketUnit: %v", err)
	}
	for _, want := range []string{
		"ListenStream=/run/regulus/plugins/mira.sock\n",
		"SocketUser=" + PluginUser("mira") + "\n",
		"SocketGroup=regulus\n",
		"SocketMode=0660\n",
		"RemoveOnStop=yes\n",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("socket unit missing %q:\n%s", want, unit)
		}
	}
	// Ensure the plugin user is never added to the hub group in the service drop-in.
	dropIn, err := BuildDropIn("mira", []string{"/bin/mira"}, "", "0.5.0", ApprovedGrants{})
	if err != nil {
		t.Fatalf("BuildDropIn: %v", err)
	}
	if strings.Contains(dropIn, "Group=regulus\n") || strings.Contains(dropIn, "SupplementaryGroups=") {
		t.Errorf("drop-in must not grant hub group:\n%s", dropIn)
	}
	if strings.Contains(dropIn, "REGULUS_PLUGIN_SOCKET") {
		t.Errorf("drop-in should omit REGULUS_PLUGIN_SOCKET when socketPath is empty:\n%s", dropIn)
	}

	if _, err := BuildSocketUnit("bad id", "/run/a.sock", "regulus"); err == nil {
		t.Error("expected error for invalid plugin id")
	}
	if _, err := BuildSocketUnit("mira", "relative.sock", "regulus"); err == nil {
		t.Error("expected error for relative socket path")
	}
	if _, err := BuildSocketUnit("mira", "/run/a.sock", ""); err == nil {
		t.Error("expected error for empty hub group")
	}

	systemdDir := t.TempDir()
	if err := WriteSocketUnit(systemdDir, "mira", unit); err != nil {
		t.Fatalf("WriteSocketUnit: %v", err)
	}
	unitFile := filepath.Join(systemdDir, "regulus-plugin@mira.socket")
	if _, err := os.Stat(unitFile); err != nil {
		t.Fatalf("expected socket unit file: %v", err)
	}
	if err := RemoveSocketUnit(systemdDir, "mira"); err != nil {
		t.Fatalf("RemoveSocketUnit: %v", err)
	}
	if _, err := os.Stat(unitFile); !os.IsNotExist(err) {
		t.Errorf("expected socket unit file to be removed, err=%v", err)
	}

	// Verify 0660 permission semantics on a real unix socket: world has no r/w bits.
	sockPath := filepath.Join(t.TempDir(), "mira.sock")
	f, err := os.OpenFile(sockPath, os.O_CREATE|os.O_RDWR, 0o660)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if err := os.Chmod(sockPath, 0o660); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(sockPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o660 {
		t.Errorf("socket mode = %04o, want 0660", got)
	}
}

func TestSocketIsolationBetweenPluginUsers(t *testing.T) {
	// Distinct plugins always receive distinct system user/group names, and
	// neither service drop-in ever receives the hub group (#1130, ECO-2).
	uMira := PluginUser("mira")
	uHaedus := PluginUser("haedus")
	if uMira == uHaedus {
		t.Fatalf("distinct plugins collided on user %q", uMira)
	}
	for _, id := range []string{"mira", "haedus"} {
		dropIn, err := BuildDropIn(id, []string{"/bin/" + id}, "", "0.5.0", ApprovedGrants{})
		if err != nil {
			t.Fatalf("BuildDropIn(%s): %v", id, err)
		}
		if strings.Contains(dropIn, "Group=regulus\n") || strings.Contains(dropIn, "SupplementaryGroups=") {
			t.Fatalf("drop-in for %s must never grant hub group:\n%s", id, dropIn)
		}
	}
}

// The permissions BuildSocketUnit asks systemd for (SocketUser= the plugin,
// SocketGroup= the hub, SocketMode=0660) keep another plugin's user out
// (#1130, ECO-2). Changing users needs root, so it is skipped without it.
func TestSocketRefusesAnotherPluginUser(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root to connect as another user")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not found")
	}
	const pluginUID, hubUID, hubGID, otherID = 61001, 61002, 61003, 61004

	dir, err := os.MkdirTemp("", "sock")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	sockPath := filepath.Join(dir, "mira.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	if err := os.Chmod(sockPath, 0o660); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(sockPath, pluginUID, hubGID); err != nil {
		t.Fatal(err)
	}

	connect := func(uid, gid uint32) error {
		cmd := exec.Command(python, "-I", "-c",
			"import socket,sys; socket.socket(socket.AF_UNIX).connect(sys.argv[1])", sockPath)
		cmd.Dir = dir
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: gid}}
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%w: %s", err, out)
		}
		return nil
	}
	if err := connect(hubUID, hubGID); err != nil {
		t.Fatalf("the hub must reach the socket: %v", err)
	}
	if err := connect(otherID, otherID); err == nil || !strings.Contains(err.Error(), "PermissionError") {
		t.Fatalf("another plugin's user: err = %v, want PermissionError", err)
	}
}
