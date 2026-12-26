package hostsync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CodexCircle/Regulus/internal/nodeaccess"
)

// naHost is a machine in a temporary directory with sshd running; commands
// are recorded and succeed.
type naHost struct {
	root string
	runs []string
}

func (h *naHost) Path(abs string) string { return filepath.Join(h.root, abs) }
func (h *naHost) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	h.runs = append(h.runs, name+" "+strings.Join(args, " "))
	return nil, nil
}
func (h *naHost) LookPath(string) (string, error)                        { return "", errors.New("not found") }
func (h *naHost) Euid() int                                              { return 0 }
func (h *naHost) Chown(string, string) error                             { return nil }
func (h *naHost) SelfTest(context.Context, string, []byte, string) error { return nil }
func (h *naHost) exists(abs string) bool                                 { _, err := os.Stat(h.Path(abs)); return err == nil }
func (h *naHost) read(abs string) string                                 { b, _ := os.ReadFile(h.Path(abs)); return string(b) }
func (h *naHost) write(t *testing.T, abs, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(h.Path(abs)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.Path(abs), []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func nodeAccessRig(t *testing.T) (*naHost, Options) {
	t.Helper()
	h := &naHost{root: t.TempDir()}
	h.write(t, "/usr/sbin/sshd", "x")
	o := Options{NodeAccess: func(ctx context.Context) ([]string, error) { return nodeaccess.Reassert(ctx, h) }}
	// No hub helpers on this machine (a server that runs only the agent).
	o.Run = func(_ context.Context, name string, args ...string) error {
		h.runs = append(h.runs, name+" "+strings.Join(args, " "))
		if len(args) > 1 && args[0] == "is-active" {
			return nil
		}
		return errors.New("not enabled")
	}
	return h, o
}

// An installation where SSH access was never turned on gets nothing from an
// update: no file, no command.
func TestSyncCreatesNothingWhereSSHAccessIsOff(t *testing.T) {
	h, o := nodeAccessRig(t)
	changes, err := Sync(context.Background(), o)
	if err != nil || len(changes) != 0 {
		t.Fatalf("changes %v, err %v", changes, err)
	}
	for _, abs := range []string{nodeaccess.AuthorizedKeysPath, nodeaccess.DropInPath, nodeaccess.SudoersPath} {
		if h.exists(abs) {
			t.Errorf("%s was created", abs)
		}
	}
	for _, r := range h.runs {
		if strings.Contains(r, "sshd") || strings.Contains(r, "reload") {
			t.Errorf("ran %q", r)
		}
	}
}

// Where it is on, the update brings the drop-in up to date and removes the
// sudoers file an earlier version wrote, on a server that has none of the hub's helpers, and leaves the
// administrator's own files alone.
func TestSyncReassertsSSHAccessWhereItIsOn(t *testing.T) {
	h, o := nodeAccessRig(t)
	h.write(t, nodeaccess.AuthorizedKeysPath, "restrict,pty ssh-ed25519 AAAA regulus-ssh\n")
	h.write(t, nodeaccess.DropInPath, "# an older version\nMatch User regulus-ssh\n    PermitTTY yes\n")
	h.write(t, "/etc/ssh/sshd_config.d/10-mine.conf", "# mine\n")
	h.write(t, nodeaccess.SudoersPath, "# Managed by Regulus (regulus node-access). Do not edit: host-sync rewrites this file after an update.\nregulus-ssh ALL=(ALL) NOPASSWD:ALL\n")

	changes, err := Sync(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 2 || !strings.HasPrefix(changes[0], "ssh access: ") {
		t.Fatalf("changes = %v", changes)
	}
	if !strings.Contains(h.read(nodeaccess.DropInPath), "AllowTcpForwarding no") {
		t.Error("the drop-in was not rewritten")
	}
	if h.exists(nodeaccess.SudoersPath) {
		t.Error("the sudoers file of an earlier version was not removed")
	}
	if h.read("/etc/ssh/sshd_config.d/10-mine.conf") != "# mine\n" {
		t.Error("the administrator's file changed")
	}
	reloaded := false
	for _, r := range h.runs {
		reloaded = reloaded || strings.HasPrefix(r, "systemctl reload")
	}
	if !reloaded {
		t.Errorf("sshd was not reloaded: %q", h.runs)
	}

	// Run again: it is right now, nothing changes.
	if changes, err := Sync(context.Background(), o); err != nil || len(changes) != 0 {
		t.Fatalf("second run: %v %v", changes, err)
	}
}

// A failure of this step is reported and does not stop the others.
func TestSyncReportsASSHAccessFailure(t *testing.T) {
	r := newRig(t)
	r.o.NodeAccess = func(context.Context) ([]string, error) { return nil, errors.New("sshd said no") }
	changes, err := Sync(context.Background(), r.o)
	if err == nil || !strings.Contains(err.Error(), "ssh access: sshd said no") {
		t.Fatalf("err = %v", err)
	}
	if len(changes) == 0 {
		t.Error("the plugin store's part did not run")
	}
}
