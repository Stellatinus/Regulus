package nodeaccess

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CodexCircle/Regulus/internal/nodessh/nodesshtest"
)

// fakeHost is a machine in a temporary directory with a scripted command
// runner: nothing here touches the real system.
type fakeHost struct {
	t           *testing.T
	root        string
	euid        int
	runs        []string
	users       map[string]bool
	active      map[string]bool
	fail        map[string]error // a command that starts with the key fails
	chowned     []string
	selfTests   []string
	selfTestErr error
}

func (f *fakeHost) Path(abs string) string { return filepath.Join(f.root, abs) }
func (f *fakeHost) Euid() int              { return f.euid }
func (f *fakeHost) LookPath(string) (string, error) {
	return "", errors.New("not found")
}
func (f *fakeHost) Chown(path, owner string) error {
	f.chowned = append(f.chowned, owner+":"+filepath.Base(path))
	return nil
}

func (f *fakeHost) SelfTest(_ context.Context, addr string, _ []byte, _ string) error {
	f.selfTests = append(f.selfTests, addr)
	return f.selfTestErr
}

func (f *fakeHost) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	cmd := name + " " + strings.Join(args, " ")
	f.runs = append(f.runs, cmd)
	for prefix, err := range f.fail {
		if strings.HasPrefix(cmd, prefix) {
			return []byte("boom"), err
		}
	}
	switch name {
	case "id":
		if f.users[args[1]] {
			return nil, nil
		}
		return nil, errors.New("no such user")
	case "useradd":
		f.users[args[len(args)-1]] = true
	case "userdel":
		delete(f.users, args[len(args)-1])
	case "systemctl":
		if args[0] == "is-active" && !f.active[args[2]] {
			return nil, errors.New("inactive")
		}
	}
	return nil, nil
}

func (f *fakeHost) ran(prefix string) bool {
	for _, r := range f.runs {
		if strings.HasPrefix(r, prefix) {
			return true
		}
	}
	return false
}

func (f *fakeHost) write(abs, content string, mode os.FileMode) {
	f.t.Helper()
	p := f.Path(abs)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	// A file left by an earlier write may be read-only (0440): a process that is
	// not root cannot open it for writing, so it is replaced.
	_ = os.Remove(p)
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeHost) read(abs string) (string, bool) {
	data, err := os.ReadFile(f.Path(abs))
	return string(data), err == nil
}

func (f *fakeHost) mode(abs string) os.FileMode {
	st, err := os.Stat(f.Path(abs))
	if err != nil {
		f.t.Fatalf("%s: %v", abs, err)
	}
	return st.Mode().Perm()
}

const mainConfig = "Include /etc/ssh/sshd_config.d/*.conf\nPort 2222\nPermitRootLogin no\n"

// newHost is a node with sshd installed and running, nothing of ours, an
// agent data directory and a /etc/regulus that only its group can search.
func newHost(t *testing.T) *fakeHost {
	t.Helper()
	f := &fakeHost{t: t, root: t.TempDir(), euid: 0, users: map[string]bool{}, active: map[string]bool{"ssh": true}, fail: map[string]error{}}
	f.write("/usr/sbin/sshd", "#!/bin/sh\n", 0o755)
	f.write("/etc/ssh/sshd_config", mainConfig, 0o644)
	f.write("/etc/ssh/ssh_host_ed25519_key.pub", "ssh-ed25519 AAAAhostkey root@node\n", 0o644)
	if err := os.MkdirAll(f.Path("/run/systemd/system"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(f.Path("/var/lib/regulus-agent"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(f.Path("/etc/regulus"), 0o750); err != nil {
		t.Fatal(err)
	}
	return f
}

func opts() Options { return Options{AgentDataDir: "/var/lib/regulus-agent"} }

func TestEnableCreatesWhatTheFeatureNeeds(t *testing.T) {
	f := newHost(t)
	res, err := Enable(context.Background(), f, opts())
	if err != nil {
		t.Fatal(err)
	}
	if !res.KeyHandedOff {
		t.Error("a new key must be handed off")
	}
	ak, ok := f.read(AuthorizedKeysPath)
	if !ok || !strings.HasPrefix(ak, "restrict,pty ssh-ed25519 ") {
		t.Fatalf("authorized_keys = %q", ak)
	}
	if m := f.mode(AuthorizedKeysPath); m != 0o644 {
		t.Errorf("authorized_keys mode %o", m)
	}
	if _, ok := f.read(SudoersPath); ok {
		t.Error("Enable must not create the sudoers drop-in by default")
	}
	dropin, _ := f.read(DropInPath)
	for _, want := range []string{"Match User regulus-ssh", "AuthorizedKeysFile /etc/regulus/ssh/authorized_keys", "PasswordAuthentication no", "AllowTcpForwarding no", "AllowAgentForwarding no", "X11Forwarding no", "PermitTTY yes"} {
		if !strings.Contains(dropin, want) {
			t.Errorf("the drop-in lacks %q:\n%s", want, dropin)
		}
	}
	if m := f.mode("/etc/regulus"); m&0o001 == 0 {
		t.Errorf("/etc/regulus must be searchable by the account, mode %o", m)
	}
	for _, c := range []string{"useradd --system --create-home --home-dir /var/lib/regulus-ssh --shell /bin/bash --user-group regulus-ssh", "usermod --password * --shell /bin/bash regulus-ssh", "/usr/sbin/sshd -t", "systemctl reload ssh"} {
		if !f.ran(c) {
			t.Errorf("did not run %q; ran %q", c, f.runs)
		}
	}

	// The handoff: 0600, the agent's, with the key pair, the host key and the port.
	h, ok, err := ReadHandoff(f.Path("/var/lib/regulus-agent"))
	if err != nil || !ok {
		t.Fatalf("handoff: %v %v", ok, err)
	}
	if m := f.mode("/var/lib/regulus-agent/" + HandoffFile); m != 0o600 {
		t.Errorf("handoff mode %o", m)
	}
	if len(f.chowned) != 1 || !strings.HasPrefix(f.chowned[0], "regulus:") {
		t.Errorf("chown = %v", f.chowned)
	}
	if h.Username != Username || h.HostKey != "ssh-ed25519 AAAAhostkey" || h.Port != 2222 {
		t.Errorf("handoff = %+v", h)
	}
	if !strings.HasPrefix(h.PrivateKey, "-----BEGIN OPENSSH PRIVATE KEY-----") {
		t.Errorf("private key is not PEM: %.40q", h.PrivateKey)
	}
	if !strings.Contains(ak, h.PublicKey) {
		t.Error("the authorized key is not the public half of the handed-off key")
	}
	// The private key is nowhere else on the node.
	_ = filepath.WalkDir(f.root, func(p string, d os.DirEntry, _ error) error {
		if d.IsDir() || strings.HasSuffix(p, HandoffFile) {
			return nil
		}
		if data, _ := os.ReadFile(p); strings.Contains(string(data), "PRIVATE KEY") {
			t.Errorf("a private key is in %s", p)
		}
		return nil
	})
}

func TestEnableWithoutSudo(t *testing.T) {
	f := newHost(t)
	o := opts()
	o.NoSudo = true
	if _, err := Enable(context.Background(), f, o); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.read(SudoersPath); ok {
		t.Error("--no-sudo must not write the sudoers file")
	}
	if f.ran("visudo") {
		t.Error("visudo has nothing to check")
	}
}

func TestEnableIsIdempotentAndRotates(t *testing.T) {
	f := newHost(t)
	ctx := context.Background()
	if _, err := Enable(ctx, f, opts()); err != nil {
		t.Fatal(err)
	}
	first, _ := f.read(AuthorizedKeysPath)
	// The agent delivered and deleted the handoff.
	if err := RemoveHandoff(f.Path("/var/lib/regulus-agent")); err != nil {
		t.Fatal(err)
	}

	res, err := Enable(ctx, f, opts())
	if err != nil {
		t.Fatal(err)
	}
	if res.KeyHandedOff {
		t.Error("a second run must keep the key")
	}
	if second, _ := f.read(AuthorizedKeysPath); second != first {
		t.Error("the key changed without --rotate")
	}
	if _, ok, _ := ReadHandoff(f.Path("/var/lib/regulus-agent")); ok {
		t.Error("the handoff was rewritten without --rotate")
	}
	if n := countPrefix(f.runs, "useradd"); n != 1 {
		t.Errorf("useradd ran %d times", n)
	}

	o := opts()
	o.Rotate = true
	res, err = Enable(ctx, f, o)
	if err != nil {
		t.Fatal(err)
	}
	if !res.KeyHandedOff {
		t.Error("--rotate must hand a new key off")
	}
	if third, _ := f.read(AuthorizedKeysPath); third == first {
		t.Error("--rotate kept the old key")
	}
	if _, ok, _ := ReadHandoff(f.Path("/var/lib/regulus-agent")); !ok {
		t.Error("--rotate must leave a handoff")
	}
}

func countPrefix(runs []string, prefix string) int {
	n := 0
	for _, r := range runs {
		if strings.HasPrefix(r, prefix) {
			n++
		}
	}
	return n
}

func TestEnableRollsBackWhenSshdRejectsTheConfiguration(t *testing.T) {
	f := newHost(t)
	f.fail["/usr/sbin/sshd -t"] = errors.New("exit 255")
	_, err := Enable(context.Background(), f, opts())
	if err == nil || !strings.Contains(err.Error(), "sshd does not accept") {
		t.Fatalf("err = %v", err)
	}
	for _, abs := range []string{AuthorizedKeysPath, DropInPath, SudoersPath, "/var/lib/regulus-agent/" + HandoffFile} {
		if _, ok := f.read(abs); ok {
			t.Errorf("%s was left behind", abs)
		}
	}
	if f.users[Username] {
		t.Error("the user created by this run was not removed")
	}
	if !f.ran("userdel --remove regulus-ssh") {
		t.Error("userdel did not run")
	}
	if m := f.mode("/etc/regulus"); m != 0o750 {
		t.Errorf("/etc/regulus mode %o, want it back to 750", m)
	}
}

func TestEnableRollsBackWhenSshdCannotReload(t *testing.T) {
	f := newHost(t)
	f.fail["systemctl reload"] = errors.New("exit 1")
	if _, err := Enable(context.Background(), f, opts()); err == nil {
		t.Fatal("want an error")
	}
	if _, ok := f.read(DropInPath); ok {
		t.Error("the drop-in was left behind")
	}
	if _, ok := f.read(AuthorizedKeysPath); ok {
		t.Error("the key was left behind")
	}
}

func TestEnableRemovesManagedSudoersDropIn(t *testing.T) {
	f := newHost(t)
	f.write(SudoersPath, sudoersContent, 0o440)
	if _, err := Enable(context.Background(), f, opts()); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if _, ok := f.read(SudoersPath); ok {
		t.Error("Enable must remove a Regulus-managed sudoers drop-in")
	}
}

func TestEnableRefusals(t *testing.T) {
	cases := []struct {
		name  string
		setup func(f *fakeHost)
		want  string
	}{
		{"not root", func(f *fakeHost) { f.euid = 1000 }, "needs root"},
		{"sshd not installed", func(f *fakeHost) { _ = os.Remove(f.Path("/usr/sbin/sshd")) }, "not installed"},
		{"sshd not running", func(f *fakeHost) { f.active = map[string]bool{} }, "not running"},
		{"AllowUsers excludes the account", func(f *fakeHost) {
			f.write("/etc/ssh/sshd_config", mainConfig+"AllowUsers alice bob@10.0.0.*\n", 0o644)
		}, "AllowUsers alice bob@10.0.0.*"},
		{"AllowGroups excludes the account", func(f *fakeHost) {
			f.write("/etc/ssh/sshd_config.d/10-x.conf", "AllowGroups sshusers\n", 0o644)
		}, "AllowGroups"},
		{"DenyUsers lists the account", func(f *fakeHost) {
			f.write("/etc/ssh/sshd_config", mainConfig+"DenyUsers regulus-*\n", 0o644)
		}, "DenyUsers"},
		{"no Include for the drop-ins", func(f *fakeHost) {
			f.write("/etc/ssh/sshd_config", "Port 22\n", 0o644)
		}, "does not include"},
		{"no host key", func(f *fakeHost) { _ = os.Remove(f.Path("/etc/ssh/ssh_host_ed25519_key.pub")) }, "no sshd host key"},
		{"no agent data directory", func(f *fakeHost) { _ = os.Remove(f.Path("/var/lib/regulus-agent")) }, "data directory"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newHost(t)
			tc.setup(f)
			_, err := Enable(context.Background(), f, opts())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.want)
			}
			if f.ran("useradd") || f.ran("usermod") {
				t.Error("a refusal must change nothing")
			}
			for _, abs := range []string{AuthorizedKeysPath, DropInPath, SudoersPath} {
				if _, ok := f.read(abs); ok {
					t.Errorf("%s was written", abs)
				}
			}
		})
	}
}

func TestAllowUsersThatIncludesTheAccountIsAccepted(t *testing.T) {
	f := newHost(t)
	f.write("/etc/ssh/sshd_config", mainConfig+"AllowUsers alice regulus-*\nAllowGroups regulus-ssh\n", 0o644)
	if _, err := Enable(context.Background(), f, opts()); err != nil {
		t.Fatal(err)
	}
}

func TestAllowUsersInsideAMatchBlockIsNotGlobal(t *testing.T) {
	f := newHost(t)
	f.write("/etc/ssh/sshd_config", mainConfig+"Match Address 10.0.0.0/8\n    AllowUsers alice\n", 0o644)
	if _, err := Enable(context.Background(), f, opts()); err != nil {
		t.Fatal(err)
	}
}

func TestDisable(t *testing.T) {
	f := newHost(t)
	ctx := context.Background()
	if _, err := Enable(ctx, f, opts()); err != nil {
		t.Fatal(err)
	}
	f.runs = nil
	res, err := Disable(ctx, f, opts())
	if err != nil {
		t.Fatal(err)
	}
	for _, abs := range []string{AuthorizedKeysPath, KeyDir, DropInPath, SudoersPath, "/var/lib/regulus-agent/" + HandoffFile} {
		if _, err := os.Stat(f.Path(abs)); err == nil {
			t.Errorf("%s is still there", abs)
		}
	}
	if !f.ran("usermod --lock --shell /usr/sbin/nologin regulus-ssh") || f.ran("userdel") {
		t.Errorf("without --purge the account is locked, not deleted: %q", f.runs)
	}
	if !f.ran("systemctl reload ssh") {
		t.Error("sshd was not reloaded")
	}
	if len(res.Changes) == 0 {
		t.Error("no changes reported")
	}
	if st := Status(ctx, f, opts()); st.Enabled {
		t.Error("still enabled")
	}

	// Again: nothing to do, no error.
	res, err = Disable(ctx, f, opts())
	if err != nil || !strings.Contains(strings.Join(res.Changes, ";"), "already off") && !f.ran("usermod --lock") {
		t.Errorf("second disable: %v %v", res, err)
	}
}

func TestDisablePurgeDeletesTheUser(t *testing.T) {
	f := newHost(t)
	ctx := context.Background()
	if _, err := Enable(ctx, f, opts()); err != nil {
		t.Fatal(err)
	}
	o := opts()
	o.Purge = true
	if _, err := Disable(ctx, f, o); err != nil {
		t.Fatal(err)
	}
	if f.users[Username] || !f.ran("userdel --remove regulus-ssh") {
		t.Error("the user was not deleted")
	}
}

func TestDisableOnANodeThatNeverHadItDoesNothing(t *testing.T) {
	f := newHost(t)
	res, err := Disable(context.Background(), f, opts())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changes) != 1 || !strings.Contains(res.Changes[0], "already off") {
		t.Errorf("changes = %v", res.Changes)
	}
	if f.ran("usermod") || f.ran("userdel") || f.ran("systemctl reload") {
		t.Errorf("ran %q", f.runs)
	}
}

func TestStatus(t *testing.T) {
	f := newHost(t)
	ctx := context.Background()
	st := Status(ctx, f, opts())
	if st.Enabled || !strings.HasPrefix(st.Reason, "off") || st.Port != 2222 || !st.SshdRunning || !st.SshdInstalled {
		t.Errorf("fresh node: %+v", st)
	}
	f.euid = 1000 // status needs no root
	if _, err := Enable(ctx, f, opts()); err == nil {
		t.Fatal("a normal user must not enable")
	}
	f.euid = 0
	if _, err := Enable(ctx, f, opts()); err != nil {
		t.Fatal(err)
	}
	f.euid = 1000
	st = Status(ctx, f, opts())
	if !st.Enabled || !st.UserExists || !st.DropIn || st.Sudo || !st.HandoffPending || len(st.Problems) != 0 || !strings.HasPrefix(st.Reason, "on:") {
		t.Errorf("enabled node: %+v", st)
	}
	_ = os.Remove(f.Path(DropInPath))
	st = Status(ctx, f, opts())
	if !strings.HasPrefix(st.Reason, "on, but not working") || len(st.Problems) != 1 {
		t.Errorf("without drop-in: %+v", st)
	}
	f.active = map[string]bool{}
	if st = Status(ctx, f, opts()); st.SshdRunning {
		t.Error("sshd is not running")
	}
}

func TestDisableNeedsRoot(t *testing.T) {
	f := newHost(t)
	f.euid = 1000
	if _, err := Disable(context.Background(), f, opts()); !errors.Is(err, ErrNotRoot) {
		t.Errorf("err = %v", err)
	}
}

func TestSocketActivatedSshdIsRunningWithoutAReload(t *testing.T) {
	f := newHost(t)
	f.active = map[string]bool{"ssh.socket": true}
	if _, err := Enable(context.Background(), f, opts()); err != nil {
		t.Fatal(err)
	}
	if f.ran("systemctl reload") {
		t.Error("there is no running service to reload")
	}
}

func TestReassert(t *testing.T) {
	ctx := context.Background()

	// Off: nothing is created, nothing is run.
	f := newHost(t)
	changes, err := Reassert(ctx, f)
	if err != nil || len(changes) != 0 {
		t.Fatalf("off: %v %v", changes, err)
	}
	for _, abs := range []string{AuthorizedKeysPath, DropInPath, SudoersPath} {
		if _, ok := f.read(abs); ok {
			t.Errorf("%s was created on a node where access is off", abs)
		}
	}
	if len(f.runs) != 0 {
		t.Errorf("ran %q", f.runs)
	}

	// On and right: nothing changes, sshd is not reloaded.
	if _, err := Enable(ctx, f, opts()); err != nil {
		t.Fatal(err)
	}
	f.runs = nil
	if changes, err := Reassert(ctx, f); err != nil || len(changes) != 0 || f.ran("systemctl reload") {
		t.Fatalf("on and right: %v %v %q", changes, err, f.runs)
	}

	// On, with files of an older version: sshd drop-in is rewritten, and a
	// Regulus-managed sudoers drop-in (with configHeader) is removed (#1006).
	f.write(DropInPath, "Match User regulus-ssh\n    PermitTTY no\n", 0o644)
	f.write(SudoersPath, sudoersContent, 0o440)
	f.write("/etc/ssh/sshd_config.d/10-admin.conf", "# the administrator's own\n", 0o644)
	changes, err = Reassert(ctx, f)
	if err != nil || len(changes) != 2 {
		t.Fatalf("outdated: %v %v", changes, err)
	}
	if got, _ := f.read(DropInPath); got != dropInContent {
		t.Error("the drop-in was not rewritten")
	}
	if _, ok := f.read(SudoersPath); ok {
		t.Error("the Regulus-managed sudoers file was not removed")
	}
	if got, _ := f.read("/etc/ssh/sshd_config.d/10-admin.conf"); got != "# the administrator's own\n" {
		t.Error("the administrator's file was touched")
	}
	if !f.ran("systemctl reload ssh") {
		t.Error("sshd was not reloaded")
	}

	// An administrator-written sudoers file (without configHeader) is never
	// touched by host-sync (UPD-6, #1006).
	f.write(SudoersPath, "# admin rule\nregulus-ssh ALL=(ALL) ALL\n", 0o440)
	f.write(DropInPath, "stale\n", 0o644)
	if _, err := Reassert(ctx, f); err != nil {
		t.Fatal(err)
	}
	if got, ok := f.read(SudoersPath); !ok || got != "# admin rule\nregulus-ssh ALL=(ALL) ALL\n" {
		t.Errorf("host-sync touched admin sudoers file: ok=%v got=%q", ok, got)
	}

	// A failing check puts the old file back.
	f.write(DropInPath, "stale2\n", 0o644)
	f.fail["/usr/sbin/sshd -t"] = errors.New("exit 255")
	if _, err := Reassert(ctx, f); err == nil {
		t.Fatal("want an error")
	}
	if got, _ := f.read(DropInPath); got != "stale2\n" {
		t.Errorf("the old drop-in was not put back: %q", got)
	}
}

func TestDetectAgentDataDir(t *testing.T) {
	f := newHost(t)
	if got := DetectAgentDataDir(f); got != "/var/lib/regulus-agent" {
		t.Errorf("agent server: %s", got)
	}
	_ = os.Remove(f.Path("/var/lib/regulus-agent"))
	if got := DetectAgentDataDir(f); got != "/var/lib/regulus" {
		t.Errorf("hub machine: %s", got)
	}
	f.write("/etc/regulus/agent.yaml", "hub: h:8443\ndata_dir: /srv/agent\n", 0o600)
	if got := DetectAgentDataDir(f); got != "/srv/agent" {
		t.Errorf("configured: %s", got)
	}
}

func TestHandoffRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if _, ok, err := ReadHandoff(dir); ok || err != nil {
		t.Fatalf("empty dir: %v %v", ok, err)
	}
	if err := os.WriteFile(filepath.Join(dir, HandoffFile), []byte(`{"username":"u"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadHandoff(dir); err == nil {
		t.Error("an incomplete handoff must be an error")
	}
	if err := RemoveHandoff(dir); err != nil {
		t.Fatal(err)
	}
	if err := RemoveHandoff(dir); err != nil {
		t.Fatalf("removing twice: %v", err)
	}
}

func TestAccessEnabled(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "authorized_keys")
	if AccessEnabled(p) {
		t.Error("missing file")
	}
	_ = os.WriteFile(p, nil, 0o644)
	if AccessEnabled(p) {
		t.Error("empty file")
	}
	_ = os.WriteFile(p, []byte("x"), 0o644)
	if !AccessEnabled(p) {
		t.Error("non-empty file")
	}
}

func TestEnableTestsTheLoginWithTheNewKey(t *testing.T) {
	f := newHost(t)
	res, err := Enable(context.Background(), f, opts())
	if err != nil {
		t.Fatal(err)
	}
	if len(f.selfTests) != 1 || f.selfTests[0] != "127.0.0.1:2222" {
		t.Fatalf("self-test calls: %v", f.selfTests)
	}
	if !strings.Contains(strings.Join(res.Changes, "; "), "tested a real login") {
		t.Errorf("changes: %v", res.Changes)
	}
}

func TestEnableRollsBackWhenTheTestLoginFails(t *testing.T) {
	f := newHost(t)
	f.selfTestErr = errors.New("the key was refused")
	_, err := Enable(context.Background(), f, opts())
	if err == nil || !strings.Contains(err.Error(), "test login") {
		t.Fatalf("error = %v, want the failed test login", err)
	}
	if _, ok := f.read(AuthorizedKeysPath); ok {
		t.Error("the authorized key was left behind")
	}
	if _, ok := f.read(DropInPath); ok {
		t.Error("the sshd drop-in was left behind")
	}
	if _, ok := f.read(SudoersPath); ok {
		t.Error("the sudoers file was left behind")
	}
	if f.users[Username] {
		t.Error("the account was left behind")
	}
	if _, ok := f.read(filepath.Join(opts().AgentDataDir, HandoffFile)); ok {
		t.Error("the handoff file was left behind")
	}
	if !f.ran("systemctl reload ssh") {
		t.Error("the old configuration was not reloaded")
	}
}

func TestEnableRefusesMachinesItCannotSetUp(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*fakeHost)
		want  string
	}{
		{"no systemd", func(f *fakeHost) { _ = os.RemoveAll(f.Path("/run/systemd/system")) }, "systemd"},
		{"SELinux enforcing", func(f *fakeHost) {
			f.write("/sys/fs/selinux/enforce", "1\n", 0o644)
		}, "SELinux"},
		{"AppArmor sshd profile in enforce", func(f *fakeHost) {
			f.write("/sys/kernel/security/apparmor/profiles", "/usr/sbin/sshd (enforce)\n", 0o644)
		}, "AppArmor"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newHost(t)
			c.setup(f)
			_, err := Enable(context.Background(), f, opts())
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error = %v, want %q", err, c.want)
			}
			if f.ran("useradd") {
				t.Error("the account was created before the refusal")
			}
		})
	}
}

func TestEnableWithSocketActivatedSSHD(t *testing.T) {
	f := newHost(t)
	delete(f.active, "ssh")
	f.active["ssh.socket"] = true
	if _, err := Enable(context.Background(), f, opts()); err != nil {
		t.Fatal(err)
	}
	if f.ran("systemctl reload") {
		t.Error("a socket-activated sshd has no service to reload")
	}
}

func TestSelfTestLogsInWithTheKey(t *testing.T) {
	hostKey := nodesshtest.NewKeyPair(t)
	key := nodesshtest.NewKeyPair(t)
	srv := nodesshtest.New(hostKey.Signer, Username, key.Signer.PublicKey())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go srv.Serve(ln)

	if err := (realHost{}).SelfTest(context.Background(), ln.Addr().String(), key.PrivatePEM, hostKey.PublicLine); err != nil {
		t.Fatalf("correct key: %v", err)
	}
	if srv.Logins() != 1 {
		t.Errorf("logins = %d, want 1", srv.Logins())
	}
	wrong := nodesshtest.NewKeyPair(t)
	if err := (realHost{}).SelfTest(context.Background(), ln.Addr().String(), wrong.PrivatePEM, hostKey.PublicLine); err == nil {
		t.Fatal("a wrong key must fail the test")
	}
	if err := (realHost{}).SelfTest(context.Background(), ln.Addr().String(), key.PrivatePEM, wrong.PublicLine); err == nil {
		t.Fatal("a different host key must fail the test")
	}
}

func TestSshdStateSaysMissingStoppedOrRunning(t *testing.T) {
	f := newHost(t)
	if got := SshdState(context.Background(), f); got != SshdRunning {
		t.Errorf("installed and running: %q", got)
	}
	f.active = map[string]bool{}
	if got := SshdState(context.Background(), f); got != SshdStopped {
		t.Errorf("installed, not running: %q", got)
	}
	_ = os.Remove(f.Path("/usr/sbin/sshd"))
	if got := SshdState(context.Background(), f); got != SshdMissing {
		t.Errorf("not installed: %q", got)
	}
}

// A sudoers file without Regulus' marker is the administrator's: Disable leaves
// it and says so (UPD-6).
func TestDisableLeavesAnAdministratorsSudoersFile(t *testing.T) {
	f := newHost(t)
	if _, err := Enable(context.Background(), f, opts()); err != nil {
		t.Fatal(err)
	}
	const mine = "regulus-ssh ALL=(ALL) ALL\n"
	f.write(SudoersPath, mine, 0o440)
	res, err := Disable(context.Background(), f, opts())
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := f.read(SudoersPath); !ok || got != mine {
		t.Errorf("the administrator's sudoers file changed: %v %q", ok, got)
	}
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[len(res.Warnings)-1], SudoersPath) {
		t.Errorf("warnings = %v", res.Warnings)
	}
}
