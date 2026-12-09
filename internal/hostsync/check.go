package hostsync

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// The kinds and states of an Item.
const (
	KindUnit      = "unit"
	KindDirectory = "directory"
	KindSetting   = "setting"

	StatusOK      = "ok"
	StatusMissing = "missing"
	// StatusWrong is a directory that exists but that the hub's user cannot
	// read or search.
	StatusWrong = "wrong"
)

const settingPluginsDir = "setting:plugins_dir"

func unitID(name string) string { return "unit:" + name }
func dirID(path string) string  { return "dir:" + path }

// Item is one thing this version expects outside its executable, and whether
// the machine has it. Fixable says whether Repair can put it right; an item
// that is not (a unit of the update helper itself, for example) needs
// install.sh.
type Item struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Fixable bool   `json:"fixable"`
}

// Problem reports whether the item needs attention.
func (i Item) Problem() bool { return i.Status != StatusOK }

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
	}
	if isAgent {
		names = append(names, aptAgentUnits...)
		names = append(names, powerAgentUnits...)
		names = append(names, appsAgentUnits...)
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
	var items []Item
	fixable := repairable(isHub, isAgent)
	add := func(name string) {
		st := StatusOK
		if !unitExists(o.UnitDirs, name) {
			st = StatusMissing
		}
		items = append(items, Item{ID: unitID(name), Kind: KindUnit, Name: name, Status: st, Fixable: slices.Contains(fixable, name)})
	}
	if isHub {
		for _, n := range hubUnits {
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
			items = append(items, Item{ID: dirID(dir), Kind: KindDirectory, Name: dir, Status: dirStatus(dir), Fixable: true})
		}
		st := StatusOK
		if !pluginsDirSet(o) {
			st = StatusMissing
		}
		items = append(items, Item{ID: settingPluginsDir, Kind: KindSetting, Name: "plugins_dir", Status: st, Fixable: true})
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
