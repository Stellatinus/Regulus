package hostsync

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/fstest"
)

func driftRig(t *testing.T, shipped map[string]string) (Options, string, string) {
	t.Helper()
	root := t.TempDir()
	etc := filepath.Join(root, "etc")
	pkg := filepath.Join(root, "usr-lib")
	lib := filepath.Join(root, "lib")
	for _, d := range []string{etc, pkg, lib} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	units := fstest.MapFS{}
	for name, body := range shipped {
		units[name] = &fstest.MapFile{Data: []byte(body)}
	}
	return Options{WriteDir: etc, UnitDirs: []string{etc, pkg, lib}, PackageDirs: []string{pkg, lib}, Units: units}, etc, pkg
}

func put(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A unit that a release changed (the dashboard replaced only the executable)
// is reported, one that is the same is not, and one that is installed nowhere is
// reported as missing (#254). Nothing is written.
func TestUnitDriftSaysWhatAnUpdateLeftBehind(t *testing.T) {
	o, etc, pkg := driftRig(t, map[string]string{
		"regulus.service":                "new service",
		"regulus-update.path":            "same path",
		"regulus-update.service":         "new update service",
		"regulus-plugin-apply.path":      "plugin path",
		"regulus-agent.service":          "agent: not looked at",
		"regulus-update-recover.service": "recover",
	})
	put(t, pkg, "regulus.service", "old service")
	put(t, pkg, "regulus-update.path", "same path")
	put(t, pkg, "regulus-update.service", "old update service")
	// regulus-plugin-apply.path and regulus-update-recover.service: not installed.
	got := UnitDrift(o)
	want := Drift{Differ: []string{"regulus-update.service", "regulus.service"}, Missing: []string{"regulus-plugin-apply.path", "regulus-update-recover.service"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("drift = %+v, want %+v", got, want)
	}
	if !got.Any() {
		t.Error("Any is false for a drift")
	}
	if b, _ := os.ReadFile(filepath.Join(pkg, "regulus.service")); string(b) != "old service" {
		t.Error("UnitDrift changed a unit")
	}
	if entries, _ := os.ReadDir(etc); len(entries) != 0 {
		t.Errorf("UnitDrift wrote into %s: %v", etc, entries)
	}
}

// A copy in /etc/systemd/system is what systemd uses, an administrator's choice
// or a file host-sync wrote: it is left alone and not reported, whatever the
// package's copy says.
func TestUnitDriftLeavesACopyInEtcAlone(t *testing.T) {
	o, etc, pkg := driftRig(t, map[string]string{"regulus.service": "shipped"})
	put(t, pkg, "regulus.service", "old")
	put(t, etc, "regulus.service", "the administrator's own")
	if d := UnitDrift(o); d.Any() {
		t.Fatalf("a copy in /etc was reported: %+v", d)
	}
}

func TestUnitDriftIsEmptyWhenEverythingMatches(t *testing.T) {
	o, _, pkg := driftRig(t, map[string]string{"regulus.service": "x", "regulus-update.path": "y"})
	put(t, pkg, "regulus.service", "x")
	put(t, pkg, "regulus-update.path", "y")
	if d := UnitDrift(o); d.Any() {
		t.Fatalf("drift = %+v, want none (units a version does not ship are not asked about)", d)
	}
}

// Every unit the hub is asked about is a file of the package, so a unit that is
// renamed or removed there cannot silently stay in the list.
func TestHubUnitsAreFilesOfThePackage(t *testing.T) {
	for _, name := range hubUnits {
		if _, err := os.Stat(filepath.Join("..", "..", "packaging", name)); err != nil {
			t.Errorf("hubUnits lists %s, which packaging/ does not have: %v", name, err)
		}
	}
}
