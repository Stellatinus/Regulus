package hostsync

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The kinds and states of an Item.
const (
	KindUnit      = "unit"
	KindDirectory = "directory"
	KindSetting   = "setting"

	StatusOK      = "ok"
	StatusMissing = "missing"
	// StatusInactive is a path unit of an agent that is installed and not
	// active: its helper never starts, so the feature it serves does not work.
	// Repair never changes it (an administrator may have disabled it on
	// purpose); `sudo systemctl enable --now <unit>` does.
	StatusInactive = "inactive"
	// StatusDiffers is a unit of an agent whose installed package copy is not
	// the one this version ships (#254, #643). Fixable via host-sync unless an
	// administrator created or edited the WriteDir copy (#1418).
	StatusDiffers = "differs"
	// StatusWrong is a directory that exists but that the hub's user cannot
	// read or search.
	StatusWrong = "wrong"
)

const settingPluginsDir = "setting:plugins_dir"

func unitID(name string) string { return "unit:" + name }
func dirID(path string) string  { return "dir:" + path }

// The features an Item serves, so a person can tell what stops working when it
// is missing. The dashboard translates them (`updates.host.feature.<id>`).
const (
	FeatureService  = "service"  // the hub or the agent itself
	FeatureUpdates  = "updates"  // updating Regulus from the dashboard
	FeaturePackages = "packages" // the system packages (apt)
	FeaturePower    = "power"    // restart and shut down
	FeatureApps     = "apps"     // Docker and the apps
	FeaturePlugins  = "plugins"  // the plugin store
)

// Item is one thing this version expects outside its executable, and whether
// the machine has it. Fixable says whether Repair can put it right (an item
// that is missing and that host-sync writes); an item that is not (a unit of
// the update helper itself, a unit that is inactive or that differs) needs
// install.sh or a systemctl command. Feature is what the item serves; an older
// hub or agent sends none.
type Item struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Fixable bool   `json:"fixable"`
	Feature string `json:"feature,omitempty"`
}

// Problem reports whether the item needs attention.
func (i Item) Problem() bool { return i.Status != StatusOK }

// Roles says whether this machine has the packaging units of a hub or an agent
// enabled (regulus-update.path and regulus-agent-update.path). This selects
// which systemd units are installed and checked on disk; the node's cluster
// role comes from the hub registry (NODE-1, NODE-3).
func Roles(ctx context.Context, o Options) (isHub, isAgent bool) { return roles(ctx, o) }

// roles says whether this machine installs the updates of a hub and of an
// agent from the dashboard; the installer and the package decide the same way.
func roles(ctx context.Context, o Options) (isHub, isAgent bool) {
	if o.Run == nil {
		o.Run = run
	}
	isHub = o.Run(ctx, "systemctl", "is-enabled", "--quiet", hubUpdateUnit) == nil
	isAgent = o.Run(ctx, "systemctl", "is-enabled", "--quiet", agentUpdateUnit) == nil
	return isHub, isAgent
}

// repairable is the units Repair (and Sync) can write: every item of this list
// that is missing has a fix.
func repairable(isHub, isAgent bool) []string {
	var names []string
	if isHub {
		names = append(names, pluginUnits...)
		names = append(names, aptHubUnits...)
		names = append(names, powerHubUnits...)
		names = append(names, appsHubUnits...)
		names = append(names, smartHubUnits...)
	}
	if isAgent {
		names = append(names, aptAgentUnits...)
		names = append(names, powerAgentUnits...)
		names = append(names, appsAgentUnits...)
		names = append(names, smartAgentUnits...)
	}
	if isHub || isAgent {
		names = append(names, helperUnits...)
	}
	return names
}

// Check lists what this version expects on this machine and what it has. It
// only reads and needs no privilege. The list follows the role of the
// machine, like Sync: a hub that installs its updates (the units of the
// helpers, the plugins directory, plugins_dir), an agent that installs its own
// (its helpers' units). The units of a hub that Sync does not write (the
// service and the update helper) are listed too, as not fixable, so the page
// can say that install.sh is needed for them.
func Check(ctx context.Context, o Options) []Item {
	isHub, isAgent := roles(ctx, o)
	return check(ctx, o, isHub, isAgent)
}

// CheckAgent is the check an agent makes of its own units and reports to the
// hub (#643, #707, #791): the units of the agent's role only, with the states
// missing, inactive and differs, never the hub's. managed is false when this
// machine does not install its agent updates through systemd (regulus-agent-
// update.path is not enabled, or systemctl cannot be asked): there is then no
// list to compare with, which the hub shows as "nothing to check", never as
// "ok". It only reads and needs no privilege.
func CheckAgent(ctx context.Context, o Options) (items []Item, managed bool) {
	_, isAgent := roles(ctx, o)
	if !isAgent {
		return nil, false
	}
	for _, it := range check(ctx, o, false, true) {
		if it.Kind == KindUnit && slices.Contains(agentUnits, it.Name) {
			items = append(items, it)
		}
	}
	return items, true
}

func check(ctx context.Context, o Options, isHub, isAgent bool) []Item {
	if o.Run == nil {
		o.Run = run
	}
	var items []Item
	fixable := repairable(isHub, isAgent)
	add := func(name string) {
		st := unitStatus(ctx, o, name)
		isFixable := (st == StatusMissing && slices.Contains(fixable, name)) ||
			(st == StatusDiffers && canSyncChangedUnit(o, name))
		items = append(items, Item{
			ID: unitID(name), Kind: KindUnit, Name: name, Status: st,
			Fixable: isFixable,
			Feature: featureOf(name),
		})
	}
	if isHub {
		for _, n := range hubUnits {
			add(n)
		}
	}
	if isAgent {
		for _, n := range agentUnits {
			add(n)
		}
	}
	for _, n := range fixable {
		if !slices.ContainsFunc(items, func(i Item) bool { return i.Name == n }) {
			add(n)
		}
	}
	if isHub {
		for _, dir := range []string{filepath.Dir(o.PluginsDir), o.PluginsDir} {
			items = append(items, Item{ID: dirID(dir), Kind: KindDirectory, Name: dir, Status: dirStatus(dir), Fixable: true, Feature: FeaturePlugins})
		}
		st := StatusOK
		if !pluginsDirSet(o) {
			st = StatusMissing
		}
		items = append(items, Item{ID: settingPluginsDir, Kind: KindSetting, Name: "plugins_dir", Status: st, Fixable: true, Feature: FeaturePlugins})
		if it, ok := dataDirItem(o, true); ok {
			items = append(items, it)
		}
	}
	if isAgent {
		if it, ok := dataDirItem(o, false); ok {
			items = append(items, it)
		}
	}
	return items
}

// unitStatus is the state of one unit. A hub's units are missing or ok. A unit
// of an agent also says whether its path unit is active, and whether the
// package's copy differs from the one this version ships: the first is what
// stops a feature, so it is said first.
func unitStatus(ctx context.Context, o Options, name string) string {
	if !unitExists(o.UnitDirs, name) {
		return StatusMissing
	}
	if !slices.Contains(agentUnits, name) {
		return StatusOK
	}
	if strings.HasSuffix(name, ".path") && o.Run(ctx, "systemctl", "is-active", "--quiet", name) != nil {
		return StatusInactive
	}
	if packageDiffers(o, name) {
		return StatusDiffers
	}
	return StatusOK
}

// featureOf is what a unit serves.
func featureOf(name string) string {
	switch {
	case name == "regulus.service" || name == "regulus-agent.service":
		return FeatureService
	case strings.Contains(name, "plugin"):
		return FeaturePlugins
	case strings.Contains(name, "apt"):
		return FeaturePackages
	case strings.Contains(name, "power"):
		return FeaturePower
	case strings.Contains(name, "apps"):
		return FeatureApps
	}
	return FeatureUpdates
}

func dirStatus(dir string) string {
	st, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return StatusMissing
	case err != nil || !st.IsDir():
		return StatusWrong
	case st.Mode().Perm()|0o055 != st.Mode().Perm():
		return StatusWrong
	}
	return StatusOK
}

// ErrNotRepairable is returned by Repair for an id that is not a problem this
// machine has and that Repair can fix. Nothing is changed in that case.
var ErrNotRepairable = errors.New("not something that is missing and can be repaired")

// Repair creates the items with the given ids that Check reports as a problem
// and that it says are fixable, does what each needs (reload systemd, enable
// the path unit, restart the hub for a setting it added), and returns one line
// for each change. It needs root. An id that is not one of those is refused
// before anything is changed: whoever asks (the hub's unprivileged user, through
// the update helper) never names a path or a command, only an id from Check.
// It never rewrites a unit that exists and never overrides an administrator's
// choice, like Sync.
func Repair(ctx context.Context, o Options, ids []string) ([]string, error) {
	problems := map[string]bool{}
	for _, it := range Check(ctx, o) {
		if it.Problem() && it.Fixable {
			problems[it.ID] = true
		}
	}
	sc := scope{ids: map[string]bool{}}
	for _, id := range ids {
		if !problems[id] {
			return nil, fmt.Errorf("%q: %w", id, ErrNotRepairable)
		}
		sc.ids[id] = true
	}
	return repair(ctx, o, sc)
}
