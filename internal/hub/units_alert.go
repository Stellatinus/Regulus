// units_alert.go says which units of this version each machine lacks, for the
// units_behind alert (#691, docs/alerts.md): the hub's own, compared as the
// Updates page does (internal/hostsync), and those an agent reported (#643).
// It only reads; nothing is rewritten on any machine.

package hub

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/alerts"
	"github.com/CodexCircle/Regulus/internal/hostsync"
	"github.com/CodexCircle/Regulus/internal/update"
	"github.com/CodexCircle/Regulus/packaging"
)

// hubUpdatePath is the unit of an installation that installs its updates from
// the dashboard: without it no update can have left a unit behind.
const hubUpdatePath = "regulus-update.path"

const (
	hostSyncCommand = "sudo regulus host-sync"
	releaseDownload = "https://github.com/Stellatinus/Regulus/releases/download"
)

// WithHostOptions changes where the hub looks for what this version needs on
// its machine; tests point it at a directory of their own.
func WithHostOptions(change func(*hostsync.Options)) Option {
	return func(h *Hub) { h.changeHostOptions = change }
}

func (h *Hub) hostOptions() hostsync.Options {
	o := hostsync.Defaults(packaging.Units)
	// The directory this hub really uses, which the helper's units must watch (#378).
	o.HubDataDir = h.cfg.DataDir
	if h.changeHostOptions != nil {
		h.changeHostOptions(&o)
	}
	return o
}

// installCommand runs install.sh of one version (the command of the Updates
// page, dashboard/src/updates/HostCheck.tsx).
func installCommand(version string) string {
	return fmt.Sprintf("curl -fsSLO %s/v%s/install.sh && sh install.sh --version %s", releaseDownload, version, version)
}

// hubUnitsCheck is what the hub knows about its own units; known is false for
// a development build and for a machine that does not install updates from
// the dashboard, where nothing is compared.
func (h *Hub) hubUnitsCheck(ctx context.Context) (alerts.UnitsCheck, bool) {
	v, release := update.ParseBuildVersion(h.version)
	if !release || !h.cfg.Updates.Apply {
		return alerts.UnitsCheck{}, false
	}
	o := h.hostOptions()
	if !slices.ContainsFunc(o.UnitDirs, func(dir string) bool { return fileExists(dir, hubUpdatePath) }) {
		return alerts.UnitsCheck{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	drift := hostsync.UnitDrift(o)
	units := slices.Concat(drift.Differ, drift.Missing)
	fixable := map[string]bool{}
	for _, it := range hostsync.Check(ctx, o) {
		if it.Kind != hostsync.KindUnit || it.Status != hostsync.StatusMissing {
			continue
		}
		units = append(units, it.Name)
		fixable[it.Name] = it.Fixable
	}
	slices.Sort(units)
	units = slices.Compact(units)
	var sync, install bool
	for _, u := range units {
		if fixable[u] {
			sync = true
		} else {
			install = true
		}
	}
	return alerts.UnitsCheck{Name: "hub", Units: strings.Join(units, ", "), Command: unitCommands(sync, install, installCommand(v.String())), Version: v.String()}, true
}

func unitCommands(sync, install bool, installer string) string {
	var out []string
	if sync {
		out = append(out, hostSyncCommand)
	}
	if install {
		out = append(out, installer)
	}
	return strings.Join(out, "\n")
}

// agentUnitsCheck is what an agent said about its units, as an alert needs it;
// known is false while it says nothing (not connected, older, unmanaged).
// The agent is not trusted with the text (ARCH-4): only units this version
// knows are named, and the version goes into the command only as parsed.
func agentUnitsCheck(info AgentInfo, name string) (alerts.UnitsCheck, bool) {
	if info.UpdateOnly || info.Units == nil || !info.Units.Managed {
		return alerts.UnitsCheck{}, false
	}
	version := "VERSION"
	if v, ok := update.ParseBuildVersion(info.Version); ok {
		version = v.String()
	}
	known := hostsync.AgentUnitNames()
	var units []string
	var sync, install bool
	for _, it := range info.Units.Items {
		// What an update leaves behind: a unit that is not there or not this
		// version's. One that is not active is an administrator's matter.
		if it.Status != hostsync.StatusMissing && it.Status != hostsync.StatusDiffers || !slices.Contains(known, it.Name) {
			continue
		}
		units = append(units, it.Name)
		if it.Fixable && it.Status == hostsync.StatusMissing {
			sync = true
		} else {
			install = true
		}
	}
	slices.Sort(units)
	units = slices.Compact(units)
	installer := installCommand(version) + " --role agent --hub HOST:PORT --token TOKEN --ca-fingerprint sha256:FINGERPRINT"
	return alerts.UnitsCheck{AgentID: info.ID, Name: name, Units: strings.Join(units, ", "), Command: unitCommands(sync, install, installer), Version: version}, true
}

func fileExists(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}
