package hostsync

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// hubUnits are the units a hub that installs its updates from the dashboard
// should have: the service, the update helper and its recovery, and the plugin
// store's helper. Units of the agent are not looked at here (see UnitDrift).
var hubUnits = []string{
	"regulus.service",
	"regulus-update.path",
	"regulus-update.service",
	"regulus-update-recover.service",
	"regulus-update-confirm.service",
	"regulus-plugin-apply.path",
	"regulus-plugin-apply.service",
	"regulus-apt.path",
	"regulus-apt.service",
	"regulus-power.path",
	"regulus-power.service",
	"regulus-apps.path",
	"regulus-apps.service",
	"regulus-smart.path",
	"regulus-smart.service",
}

// Drift is what an update from the dashboard left behind: it replaces only the
// executable, so a release that changed a unit, or added one, is not on the
// machine until the package or install.sh puts it there (#254).
type Drift struct {
	// Differ are units whose installed copy is not the one this version ships.
	Differ []string `json:"differ,omitempty"`
	// Missing are units this version ships for a hub that are installed
	// nowhere. host-sync writes the plugin store's units itself, so those are
	// listed only until it has run.
	Missing []string `json:"missing,omitempty"`
}

// Any reports whether there is anything to tell.
func (d Drift) Any() bool { return len(d.Differ) > 0 || len(d.Missing) > 0 }

// UnitDrift compares the units this version ships (o.Units) with the installed
// ones. It only reads, needs no privilege, and writes nothing: rewriting a unit
// as root would put a copy in /etc/systemd/system that shadows the package's
// from then on, and would override what an administrator may have chosen, so
// the answer to a difference is to say so (docs/decisions.md, #254).
//
// A unit that has a copy in /etc/systemd/system is left alone and not reported:
// it is an administrator's choice, or a file host-sync wrote, and either way it
// is what systemd uses. Only the package's copy (PackageDirs) is compared, the
// first one found.
func UnitDrift(o Options) Drift {
	var d Drift
	for _, name := range hubUnits {
		want, err := fs.ReadFile(o.Units, name)
		if err != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(o.WriteDir, name)); err == nil {
			continue
		}
		var have []byte
		found := false
		for _, dir := range o.PackageDirs {
			if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
				have, found = b, true
				break
			}
		}
		switch {
		case !found:
			d.Missing = append(d.Missing, name)
		case !bytes.Equal(have, want):
			d.Differ = append(d.Differ, name)
		}
	}
	slices.Sort(d.Differ)
	slices.Sort(d.Missing)
	return d
}
