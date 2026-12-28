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
	"regulus-apt.path",
	"regulus-apt.service",
	"regulus-power.path",
	"regulus-power.service",
	"regulus-apps.path",
	"regulus-apps.service",
	"regulus-smart.path",
	"regulus-smart.service",
}

// agentUnits are the units of an agent that installs its updates from the
// dashboard: the service, the update helper, and the helpers of the system
// packages, the power commands and the apps. The agent checks them itself
// (CheckAgent) and reports the result to the hub (#643); a hub's are hubUnits.
var agentUnits = []string{
	"regulus-agent.service",
	"regulus-agent-update.path",
	"regulus-agent-update.service",
	"regulus-agent-apt.path",
	"regulus-agent-apt.service",
	"regulus-agent-power.path",
	"regulus-agent-power.service",
	"regulus-agent-apps.path",
	"regulus-agent-apps.service",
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

// AgentUnitNames are the units an agent's check can name.
func AgentUnitNames() []string { return slices.Clone(agentUnits) }

// UnitDrift compares the units this version ships (o.Units) with the installed
// ones. It only reads, needs no privilege, and writes nothing: rewriting a unit
// as root would put a copy in /etc/systemd/system that shadows the package's
// from then on, and would override what an administrator may have chosen, so
// the answer to a difference is to say so (#254,
// docs/decisions/updates/host-state/0254-updates-what-update-leaves-behind-shown-not-rewritten.md).
//
// A unit that has a copy in /etc/systemd/system is left alone and not reported:
// it is an administrator's choice, or a file host-sync wrote, and either way it
// is what systemd uses. Only the package's copy (PackageDirs) is compared, the
// first one found.
func UnitDrift(o Options) Drift {
	var d Drift
	for _, name := range hubUnits {
		switch unitCompare(o, name) {
		case cmpMissing:
			d.Missing = append(d.Missing, name)
		case cmpDiffers:
			d.Differ = append(d.Differ, name)
		}
	}
	slices.Sort(d.Differ)
	slices.Sort(d.Missing)
	return d
}

const (
	cmpSame = iota
	cmpMissing
	cmpDiffers
)

// unitCompare compares the installed copy of a unit with the one this version
// ships. An administrator-edited copy in WriteDir is left alone (UPD-6); a
// copy written by host-sync with an unmodified marker+hash is compared by body.
func unitCompare(o Options, name string) int {
	want, err := fs.ReadFile(o.Units, name)
	if err != nil {
		return cmpSame
	}
	if existing, err := os.ReadFile(filepath.Join(o.WriteDir, name)); err == nil {
		body, ok := ParseManagedUnit(existing)
		if !ok {
			return cmpSame
		}
		if bytes.Equal(body, want) {
			return cmpSame
		}
		return cmpDiffers
	}
	for _, dir := range o.PackageDirs {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			if bytes.Equal(b, want) {
				return cmpSame
			}
			return cmpDiffers
		}
	}
	return cmpMissing
}

// packageDiffers reports whether the package's copy of an installed unit is
// not the one this version ships.
func packageDiffers(o Options, name string) bool { return unitCompare(o, name) == cmpDiffers }
