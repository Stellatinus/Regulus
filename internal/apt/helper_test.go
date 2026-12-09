package apt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func helperIn(t *testing.T, f *fakeRunner) Helper {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "apt-apply")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return Helper{Dir: dir, Run: f}
}

func ask(t *testing.T, h Helper, op string) {
	t.Helper()
	if err := WriteRequest(h.Dir, Request{ID: "r1", Op: op, RequestedBy: "agent", RequestedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
}

func TestHelperIsAFixedList(t *testing.T) {
	for _, op := range []string{OpUpdate, OpUpgrade, OpUpgradeSecurity, OpUpgradeSelected} {
		if !ValidOp(op) {
			t.Errorf("%q should be an operation", op)
		}
	}
	for _, op := range []string{"", "apt.install", "apt.remove", "apt.dist_upgrade", "apt-get install x", "apt.update; reboot", "shell", "APT.UPDATE"} {
		if ValidOp(op) {
			t.Errorf("%q must not be an operation", op)
		}
	}
}

func TestHelperUpdateRunsOnlyUpdate(t *testing.T) {
	f := &fakeRunner{out: map[string]string{"apt-get -q -o DPkg::Lock::Timeout=120 update": "Hit:1 http://archive.ubuntu.com/ubuntu jammy InRelease\nReading package lists...\n"}}
	h := helperIn(t, f)
	ask(t, h, OpUpdate)
	res, err := h.Apply(context.Background())
	if err != nil || res.Outcome != OutcomeDone || res.ID != "r1" || res.Op != OpUpdate {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if len(f.calls) != 1 {
		t.Errorf("commands = %v", f.calls)
	}
	// The request was taken (the path unit must not start the helper again),
	// and the result is on disk for the agent.
	if RequestPending(h.Dir) {
		t.Error("the request was left in place")
	}
	got, ok := ReadResult(h.Dir)
	if !ok || got.Outcome != OutcomeDone || !strings.Contains(got.Output, "Reading package lists") {
		t.Errorf("result on disk = %+v (ok %v)", got, ok)
	}
}

func TestHelperUpgradeIsPlainUpgrade(t *testing.T) {
	want := "apt-get -q -y -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold -o DPkg::Lock::Timeout=120 upgrade"
	f := &fakeRunner{out: map[string]string{cmdRootSim: ubuntuSim, want: "3 upgraded, 0 newly installed, 0 to remove and 0 not upgraded.\n"}}
	h := helperIn(t, f)
	ask(t, h, OpUpgrade)
	res, err := h.Apply(context.Background())
	if err != nil || res.Outcome != OutcomeDone {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	for _, c := range f.calls {
		for _, banned := range []string{"dist-upgrade", "full-upgrade", "install", "remove", "purge", "autoremove", "do-release-upgrade", "reboot"} {
			if strings.Contains(c, banned) {
				t.Errorf("command %q contains %q", c, banned)
			}
		}
	}
}

func TestHelperSecurityUpgradeNamesComeFromApt(t *testing.T) {
	// The list has a security update on hold (linux-generic is in the sample
	// list and held here), which must not be passed to apt-get install: apt
	// refuses to change a held package.
	install := "apt-get -q -y -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold -o DPkg::Lock::Timeout=120 --only-upgrade --no-remove install libssl3 openssh-server"
	f := &fakeRunner{out: map[string]string{cmdList: ubuntuList, cmdHold: "linux-generic\n", install: "2 upgraded.\n"}}
	h := helperIn(t, f)
	ask(t, h, OpUpgradeSecurity)
	res, err := h.Apply(context.Background())
	if err != nil || res.Outcome != OutcomeDone {
		t.Fatalf("res = %+v, err = %v (calls %v)", res, err, f.calls)
	}
	if !f.ran("apt-get -q -y") {
		t.Errorf("the install did not run: %v", f.calls)
	}
}

func TestHelperSecurityUpgradeRefusesStrangeNames(t *testing.T) {
	// Even from apt, a name that is not a package name never reaches the command line.
	list := "Listing...\n--force-yes/jammy-security 2 amd64 [upgradable from: 1]\nok-pkg/jammy-security 2 amd64 [upgradable from: 1]\n"
	install := "apt-get -q -y -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold -o DPkg::Lock::Timeout=120 --only-upgrade --no-remove install ok-pkg"
	f := &fakeRunner{out: map[string]string{cmdList: list, cmdHold: "", install: ""}}
	h := helperIn(t, f)
	ask(t, h, OpUpgradeSecurity)
	if res, err := h.Apply(context.Background()); err != nil || res.Outcome != OutcomeDone {
		t.Fatalf("res = %+v, err = %v (calls %v)", res, err, f.calls)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "force-yes") {
			t.Errorf("a name that is an option reached the command line: %s", c)
		}
	}
}

func TestHelperSecurityUpgradeWithNothingToDo(t *testing.T) {
	f := &fakeRunner{out: map[string]string{cmdList: "Listing... Done\ntzdata/stable-updates 2 all [upgradable from: 1]\n", cmdHold: ""}}
	h := helperIn(t, f)
	ask(t, h, OpUpgradeSecurity)
	res, err := h.Apply(context.Background())
	if err != nil || res.Outcome != OutcomeDone || res.Code != CodeNothingSecurity {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if f.ran("apt-get") {
		t.Errorf("apt-get ran with nothing to install: %v", f.calls)
	}
}

func TestHelperRefusesAnUnknownOperation(t *testing.T) {
	f := &fakeRunner{}
	h := helperIn(t, f)
	ask(t, h, "apt.install\x1b[31m curl")
	res, err := h.Apply(context.Background())
	if err == nil || res.Outcome != OutcomeFailed || res.Code != CodeUnknownOp {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if len(f.calls) != 0 {
		t.Errorf("a command ran for an unknown operation: %v", f.calls)
	}
	if strings.ContainsRune(res.Args["op"], 0x1b) {
		t.Errorf("a control character was kept in the result: %q", res.Args["op"])
	}
}

func TestHelperFailureKeepsTheEndOfTheOutput(t *testing.T) {
	cmd := "apt-get -q -o DPkg::Lock::Timeout=120 update"
	f := &fakeRunner{out: map[string]string{cmd: "Err:1 http://example.invalid jammy InRelease\nE: Failed to fetch\n"}, err: map[string]error{cmd: errors.New("exit status 100")}}
	h := helperIn(t, f)
	ask(t, h, OpUpdate)
	res, err := h.Apply(context.Background())
	if err == nil || res.Outcome != OutcomeFailed || res.Code != CodeFailed {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if res.Args["detail"] != "E: Failed to fetch" || res.Args["op"] != OpUpdate {
		t.Errorf("args = %v", res.Args)
	}
	got, _ := ReadResult(h.Dir)
	if got.Outcome != OutcomeFailed {
		t.Errorf("result on disk = %+v", got)
	}
}

func TestHelperWithoutARequest(t *testing.T) {
	h := helperIn(t, &fakeRunner{})
	if _, err := h.Apply(context.Background()); !errors.Is(err, ErrNoRequest) {
		t.Fatalf("err = %v", err)
	}
}

func TestHelperRemovesWhatIsNotARequest(t *testing.T) {
	f := &fakeRunner{}
	h := helperIn(t, f)
	path := filepath.Join(h.Dir, "request.json")
	for name, setup := range map[string]func() error{
		"garbage": func() error { return os.WriteFile(path, []byte("{not json"), 0o600) },
		"large":   func() error { return os.WriteFile(path, []byte(strings.Repeat("a", 70<<10)), 0o600) },
		"link":    func() error { return os.Symlink("/etc/passwd", path) },
	} {
		if err := setup(); err != nil {
			t.Fatal(err)
		}
		res, err := h.Apply(context.Background())
		if err == nil || res.Code != CodeInvalidRequest {
			t.Errorf("%s: res = %+v, err = %v", name, res, err)
		}
		if _, lerr := os.Lstat(path); lerr == nil {
			t.Errorf("%s: left in place", name)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("commands ran: %v", f.calls)
	}
}

func TestRequestDirIsUnderTheDataDir(t *testing.T) {
	if got := Dir("/var/lib/regulus"); got != "/var/lib/regulus/apt-apply" {
		t.Errorf("Dir = %q", got)
	}
	if a, b := NewID(), NewID(); a == b {
		t.Error("two requests got the same id")
	}
}
