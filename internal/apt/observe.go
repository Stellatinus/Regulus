package apt

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"
)

// MaxPackages is how many upgradable packages a State lists. The count of all
// of them is kept in Upgradable.
const MaxPackages = 200

// Runner runs a command and returns what it wrote (standard output and error
// together). The real one is ExecRunner; the tests use a fake, so nothing here
// needs apt.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

// ExecRunner runs real commands, in a fixed environment: the C locale, so that
// the output can be read, and no questions asked.
type ExecRunner struct{}

func execEnv() []string {
	return []string{
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"LC_ALL=C",
		"LANG=C",
		"DEBIAN_FRONTEND=noninteractive",
		"APT_LISTCHANGES_FRONTEND=none",
	}
}

// Run implements Runner.
func (ExecRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = execEnv()
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.Bytes(), err
}

// Package is one upgradable package of a State.
type Package struct {
	Name     string
	Old      string
	New      string
	Security bool
}

// State is what an agent knows about the packages of its machine.
type State struct {
	// Supported is false on a machine without apt: nothing else is set.
	Supported bool
	// RefreshedAt is when the package lists were last refreshed; zero when that
	// cannot be told.
	RefreshedAt time.Time
	// Upgradable is how many packages "apt-get upgrade" would install now, and
	// Security how many of them come from a security pocket.
	Upgradable int
	Security   int
	// Held is how many packages are on hold or would be kept back.
	Held int
	// RebootRequired: /var/run/reboot-required exists.
	RebootRequired bool
	// Packages lists the upgradable ones, security first, at most MaxPackages.
	Packages []Package
}

// refreshedStampName is written in the shared apt helper directory whenever
// OpUpdate succeeds, so refreshed_at advances even when mirrors return 304.
const refreshedStampName = "refreshed"

// Observer reads a State. The zero value reads this machine.
type Observer struct {
	// Run runs commands; nil uses ExecRunner.
	Run Runner
	// LookPath finds a program; nil uses exec.LookPath.
	LookPath func(string) (string, error)
	// RebootFile, StampFile, ListsDir and Dir are the files that say a restart
	// is required and when the lists were refreshed; empty uses the standard ones.
	RebootFile string
	StampFile  string
	ListsDir   string
	Dir        string
	// Root is the directory UnattendedUpgrades looks for files under; empty
	// means "/".
	Root string
}

func (o Observer) runner() Runner {
	if o.Run != nil {
		return o.Run
	}
	return ExecRunner{}
}

func orDefault(s, def string) string {
	if s != "" {
		return s
	}
	return def
}

// Supported reports whether this machine has apt: Linux, with apt-get and the
// dpkg database.
func (o Observer) Supported() bool {
	if runtime.GOOS != "linux" && o.LookPath == nil {
		return false
	}
	look := o.LookPath
	if look == nil {
		look = exec.LookPath
	}
	for _, p := range []string{"apt-get", "apt"} {
		if _, err := look(p); err != nil {
			return false
		}
	}
	return true
}

// Observe reads the state. It changes nothing and needs no privilege. An error
// means the packages could not be listed at all; a simulation that fails but
// leaves the list readable is not an error (the list is used without it).
func (o Observer) Observe(ctx context.Context) (State, error) {
	if !o.Supported() {
		return State{}, nil
	}
	run := o.runner()
	st := State{Supported: true}

	listOut, listErr := run.Run(ctx, "apt", "list", "--upgradable")
	if listErr != nil {
		return State{Supported: true}, fmt.Errorf("apt list --upgradable: %w: %s", listErr, tail(string(listOut), 300))
	}
	listed := ParseUpgradable(string(listOut))

	holdOut, holdErr := run.Run(ctx, "apt-mark", "showhold")
	var holds []string
	if holdErr == nil {
		holds = ParseHolds(string(holdOut))
	}
	held := map[string]bool{}
	for _, h := range holds {
		held[h] = true
	}

	// The simulation says what "apt-get upgrade" would really do. Without root
	// it works with the locks off.
	simOut, simErr := run.Run(ctx, "apt-get", "-s", "-o", "Debug::NoLocking=true", "upgrade")
	byName := map[string]Upgradable{}
	for _, u := range listed {
		byName[u.Name] = u
	}
	var pkgs []Package
	keptBack := append([]string(nil), holds...)
	if simErr == nil {
		sim := ParseSimulation(string(simOut))
		keptBack = append(keptBack, sim.KeptBack...)
		for _, p := range sim.Inst {
			if p.Old == "" {
				continue // a new package: "upgrade" never does that; only what is installed counts
			}
			sec := p.Security()
			if u, ok := byName[p.Name]; ok && u.Security() {
				sec = true
			}
			pkgs = append(pkgs, Package{Name: p.Name, Old: p.Old, New: p.New, Security: sec})
		}
	} else {
		for _, u := range listed {
			if held[u.Name] {
				continue
			}
			pkgs = append(pkgs, Package{Name: u.Name, Old: u.Old, New: u.New, Security: u.Security()})
		}
	}
	// The package named "regulus" is never offered (#683, rule of #298): it is
	// shown as left alone, like a held package.
	pkgs = slices.DeleteFunc(pkgs, func(p Package) bool {
		if Protected(p.Name) {
			keptBack = append(keptBack, p.Name)
			return true
		}
		return false
	})
	st.Held = len(sortedUnique(keptBack))
	sort.SliceStable(pkgs, func(i, j int) bool {
		if pkgs[i].Security != pkgs[j].Security {
			return pkgs[i].Security
		}
		return pkgs[i].Name < pkgs[j].Name
	})
	st.Upgradable = len(pkgs)
	for _, p := range pkgs {
		if p.Security {
			st.Security++
		}
	}
	if len(pkgs) > MaxPackages {
		pkgs = pkgs[:MaxPackages]
	}
	st.Packages = pkgs

	_, err := os.Stat(orDefault(o.RebootFile, "/var/run/reboot-required"))
	st.RebootRequired = err == nil
	st.RefreshedAt = o.refreshedAt()
	return st, nil
}

// refreshedAt is when "apt-get update" last succeeded: the stamp file that
// Debian and Ubuntu touch after it, or else the newest list file apt keeps. It
// is the zero time when neither says.
func (o Observer) refreshedAt() time.Time {
	var newest time.Time
	if fi, err := os.Stat(orDefault(o.StampFile, "/var/lib/apt/periodic/update-success-stamp")); err == nil && fi.Mode().IsRegular() {
		newest = fi.ModTime()
	}
	if o.Dir != "" {
		if fi, err := os.Stat(filepath.Join(o.Dir, refreshedStampName)); err == nil && fi.Mode().IsRegular() && fi.ModTime().After(newest) {
			newest = fi.ModTime()
		}
	}
	dir := orDefault(o.ListsDir, "/var/lib/apt/lists")
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return newest
	}
	for _, e := range entries {
		if e.IsDir() || e.Name() == "lock" || strings.HasSuffix(e.Name(), ".lock") {
			continue
		}
		if fi, err := os.Stat(filepath.Join(dir, e.Name())); err == nil && fi.Mode().IsRegular() && fi.ModTime().After(newest) {
			newest = fi.ModTime()
		}
	}
	return newest
}

// tail returns the last n bytes of s, cut at a line when it can.
func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	s = s[len(s)-n:]
	if i := strings.IndexByte(s, '\n'); i >= 0 && i < len(s)-1 {
		s = s[i+1:]
	}
	return s
}
