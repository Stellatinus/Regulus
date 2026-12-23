package hostsync

import (
	"context"
	"testing"

	"github.com/CodexCircle/Regulus/packaging"
)

// Why the notice of #254 vanished (#691): the Updates page read the difference
// between this version and the machine at each load, and host-sync, which the
// update helper runs after the new hub is already up, writes the missing
// units. What was listed at the first load is not listed at the next one, and
// nothing kept it.
func TestHostSyncAfterAnUpdateEmptiesWhatUnitDriftListed(t *testing.T) {
	root := t.TempDir()
	o := Options{
		WriteDir: root + "/etc", UnitDirs: []string{root + "/etc"}, PackageDirs: []string{root + "/pkg"},
		PluginsDir: root + "/lib/plugins", EnvFile: root + "/env", ConfigFile: root + "/config.yaml",
		Units: packaging.Units,
		Run:   func(context.Context, string, ...string) error { return nil },
	}
	before := UnitDrift(o)
	if _, err := Sync(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	after := UnitDrift(o)
	if len(before.Missing) == 0 || len(after.Missing) >= len(before.Missing) {
		t.Fatalf("before = %v, after = %v", before.Missing, after.Missing)
	}
}
