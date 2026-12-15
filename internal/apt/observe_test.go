package apt

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRunner answers commands from a table keyed by the command line, and
// records every command it was asked to run, so a test can check what ran and
// in which order.
type fakeRunner struct {
	mu    sync.Mutex
	out   map[string]string
	err   map[string]error
	calls []string
}

func (f *fakeRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	f.mu.Lock()
	f.calls = append(f.calls, line)
	out, err := f.out[line], f.err[line]
	f.mu.Unlock()
	// A command that is not in the table does not exist on this "machine".
	if _, ok := f.out[line]; !ok && err == nil {
		err = fmt.Errorf("unexpected command %q", line)
	}
	return []byte(out), err
}

func (f *fakeRunner) ran(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

const (
	cmdList = "apt list --upgradable"
	cmdHold = "apt-mark showhold"
	cmdSim  = "apt-get -s -o Debug::NoLocking=true upgrade"
)

func haveApt(string) (string, error) { return "/usr/bin/x", nil }

func observer(t *testing.T, f *fakeRunner) Observer {
	t.Helper()
	dir := t.TempDir()
	return Observer{
		Run: f, LookPath: haveApt,
		RebootFile: filepath.Join(dir, "reboot-required"),
		StampFile:  filepath.Join(dir, "update-success-stamp"),
		ListsDir:   filepath.Join(dir, "lists"),
	}
}

func TestObserveUbuntu(t *testing.T) {
	f := &fakeRunner{out: map[string]string{cmdList: ubuntuList, cmdHold: "nginx\n", cmdSim: ubuntuSim}}
	o := observer(t, f)
	stamp := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	if err := os.WriteFile(o.StampFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(o.StampFile, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(o.RebootFile, []byte("*** System restart required ***\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := o.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !st.Supported || !st.RebootRequired {
		t.Errorf("supported=%v reboot=%v", st.Supported, st.RebootRequired)
	}
	// The simulation says three packages would be upgraded (libssl3 and
	// openssh-server from -security, tzdata from -updates). linux-generic is
	// listed as upgradable but kept back, and nginx is held: both count as held.
	if st.Upgradable != 3 || st.Security != 2 {
		t.Errorf("upgradable=%d security=%d, want 3 and 2", st.Upgradable, st.Security)
	}
	if st.Held != 4 { // nginx, linux-generic, linux-headers-generic, linux-image-generic
		t.Errorf("held = %d, want 4", st.Held)
	}
	if !st.RefreshedAt.Equal(stamp) {
		t.Errorf("refreshed at %v, want %v", st.RefreshedAt, stamp)
	}
	// Security first, then by name.
	var names []string
	for _, p := range st.Packages {
		names = append(names, p.Name)
	}
	if strings.Join(names, ",") != "libssl3,openssh-server,tzdata" {
		t.Errorf("packages = %v", names)
	}
	if p := st.Packages[0]; p.Old != "3.0.2-0ubuntu1.15" || p.New != "3.0.2-0ubuntu1.18" || !p.Security {
		t.Errorf("first package = %+v", p)
	}
	// Nothing that changes the machine ran, and the simulation never needs root.
	for _, c := range f.calls {
		if strings.HasPrefix(c, "apt-get ") && !strings.Contains(c, " -s ") {
			t.Errorf("a command that is not a simulation ran: %s", c)
		}
	}
}

func TestObserveDebianNoStampUsesLists(t *testing.T) {
	f := &fakeRunner{out: map[string]string{cmdList: debianList, cmdHold: "", cmdSim: debianSim}}
	o := observer(t, f)
	if err := os.MkdirAll(o.ListsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	recent := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	for name, mt := range map[string]time.Time{"deb.debian.org_dists_bookworm_InRelease": old, "deb.debian.org_dists_bookworm-updates_InRelease": recent, "lock": time.Now()} {
		p := filepath.Join(o.ListsDir, name)
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	st, err := o.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Upgradable != 3 || st.Security != 2 || st.Held != 0 || st.RebootRequired {
		t.Errorf("state = %+v", st)
	}
	// The lock file's time is not a refresh.
	if !st.RefreshedAt.Equal(recent) {
		t.Errorf("refreshed at %v, want %v (the newest list file, not the lock)", st.RefreshedAt, recent)
	}
}

func TestObserveWithoutAptIsUnsupported(t *testing.T) {
	f := &fakeRunner{}
	o := Observer{Run: f, LookPath: func(string) (string, error) { return "", errors.New("not found") }}
	st, err := o.Observe(context.Background())
	if err != nil || st.Supported {
		t.Fatalf("state = %+v, err = %v", st, err)
	}
	if len(f.calls) != 0 {
		t.Errorf("commands ran on a machine without apt: %v", f.calls)
	}
}

func TestObserveSimulationFailsFallsBackToList(t *testing.T) {
	f := &fakeRunner{
		out: map[string]string{cmdList: ubuntuList, cmdHold: "linux-generic\n", cmdSim: "E: Unable to lock"},
		err: map[string]error{cmdSim: errors.New("exit status 100")},
	}
	st, err := observer(t, f).Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Five listed, one of them (linux-generic, a security update) on hold.
	if st.Upgradable != 4 || st.Security != 2 || st.Held != 1 {
		t.Errorf("state = %+v", st)
	}
}

func TestObserveListFailure(t *testing.T) {
	f := &fakeRunner{out: map[string]string{cmdList: "E: The package lists are broken"}, err: map[string]error{cmdList: errors.New("exit status 100")}}
	st, err := observer(t, f).Observe(context.Background())
	if err == nil || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("err = %v", err)
	}
	if !st.Supported {
		t.Error("a machine with apt whose list failed is still a machine with apt")
	}
}

func TestObserveCapsTheList(t *testing.T) {
	var list, sim strings.Builder
	list.WriteString("Listing...\n")
	for i := 0; i < MaxPackages+50; i++ {
		fmt.Fprintf(&list, "pkg%03d/jammy-updates 2 amd64 [upgradable from: 1]\n", i)
		fmt.Fprintf(&sim, "Inst pkg%03d [1] (2 Ubuntu:22.04/jammy-updates [amd64])\n", i)
	}
	f := &fakeRunner{out: map[string]string{cmdList: list.String(), cmdHold: "", cmdSim: sim.String()}}
	st, err := observer(t, f).Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Upgradable != MaxPackages+50 || len(st.Packages) != MaxPackages {
		t.Errorf("upgradable=%d listed=%d", st.Upgradable, len(st.Packages))
	}
}

func TestObserveUsesHelperRefreshedStamp(t *testing.T) {
	f := &fakeRunner{out: map[string]string{cmdList: debianList, cmdHold: "", cmdSim: debianSim}}
	o := observer(t, f)
	o.Dir = t.TempDir()
	// Even if /var/lib/apt/lists is older, a newer helper refresh stamp wins.
	if err := os.MkdirAll(o.ListsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	listFile := filepath.Join(o.ListsDir, "deb.debian.org_dists_bookworm_InRelease")
	if err := os.WriteFile(listFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(listFile, old, old); err != nil {
		t.Fatal(err)
	}
	refreshed := time.Now().Add(-5 * time.Second).Truncate(time.Second)
	stamp := filepath.Join(o.Dir, refreshedStampName)
	if err := os.WriteFile(stamp, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(stamp, refreshed, refreshed); err != nil {
		t.Fatal(err)
	}
	st, err := o.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !st.RefreshedAt.Equal(refreshed) {
		t.Errorf("refreshed at %v, want %v", st.RefreshedAt, refreshed)
	}
}

