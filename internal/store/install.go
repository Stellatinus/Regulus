package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/plugin"
	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/update"
)

// Audit events of the lifecycle.
const (
	EventInstalled     = "plugin_installed"
	EventUpdated       = "plugin_updated"
	EventRemoved       = "plugin_removed"
	EventRepaired      = "plugin_repaired"
	EventRolledBack    = "plugin_rolled_back"
	EventPinned        = "plugin_pinned"
	EventUnpinned      = "plugin_unpinned"
	EventInstallFailed = "plugin_change_failed"
)

// PinStore keeps the pinned version of each plugin (#517). *Hub implements it
// with the settings table, so pins survive a restart and are backed up with
// the database.
type PinStore interface {
	Pinned(ctx context.Context, id string) (version string, pinned bool, err error)
	Pin(ctx context.Context, id, version string) error
	Unpin(ctx context.Context, id string) error
}

// Installer is the hub's half of installing, updating, removing, rolling back
// and pinning plugins: it decides which version, downloads the package, checks
// it against the signed index, stages it, asks the root helper and waits for
// its answer. It does nothing the helper does not check again. The automatic
// mode is not built.
type Installer struct {
	Service *Service
	// DataDir is the hub's data directory; the staged files and the request
	// are in it (StageDir, ApplyDir).
	DataDir string
	// PluginsDir is plugins_dir; empty means plugins are off.
	PluginsDir string
	// Client downloads packages; nil uses a client with a long timeout.
	Client *http.Client
	// Wait is how long to wait for the helper (default 2 minutes) and Poll how
	// often to look (default 200 ms).
	Wait, Poll time.Duration
	// UnitDirs are where the root helper's units are looked for (Readiness);
	// empty means the directories systemd reads them from.
	UnitDirs []string
	// Health reports the state of a plugin the hub runs, as the supervisor
	// knows it: the state ("starting", "running", "restarting", "failed",
	// "incompatible", "invalid", "loaded"), its last error, and whether the
	// plugin is listed at all. After an install or an update the installer
	// waits (HealthWait) until it is running or loaded, or has failed (#567).
	// Nil: the step is skipped.
	Health func(id string) (state, lastError string, found bool)
	// HealthWait is how long to wait for a healthy plugin (default 15 seconds)
	// and HealthPoll how often to look (default 200 ms).
	HealthWait, HealthPoll time.Duration
	// Reload makes the hub read the plugins directory again after a change.
	Reload func()
	// Pins keeps the pinned version of each plugin; nil means pinning is not
	// available (the hub always sets it).
	Pins PinStore
	// HelperClient sends plugin.install/remove/repair/rollback to the unified
	// root helper (#466, ARCH-3). When nil, legacy ApplyDir polling is used.
	HelperClient *roothelper.Client
	// Audit records an event; may be nil.
	Audit func(ctx context.Context, actor, event, target, detail string)

	mu sync.Mutex
	// progress is where the operation in progress is (Progress, #530).
	progress tracker
}

// Progress returns the install, update or removal in progress, or the last one
// for a minute after it ended; false when there is none. It is what
// GET /api/store/progress answers, so it is the same for every administrator
// and survives a reload of the page.
func (i *Installer) Progress() (Progress, bool) { return i.progress.get() }

// Outcome is what a successful request did.
type Outcome struct {
	Plugin  string `json:"plugin"`
	Action  string `json:"action"`
	Version string `json:"version,omitempty"`
	From    string `json:"from,omitempty"`
	Source  string `json:"source,omitempty"`
	// Findings and Actions are what a repair found and did (Repair).
	Findings []Finding `json:"findings,omitempty"`
	Actions  []string  `json:"actions,omitempty"`
}

func (i *Installer) installed() []plugin.Installed { return plugin.ListInstalled(i.PluginsDir) }

func (i *Installer) find(id string) (plugin.Installed, bool) {
	for _, p := range i.installed() {
		if p.ID == id {
			return p, true
		}
	}
	return plugin.Installed{}, false
}

// Install installs a plugin that is not installed. version and source may be
// empty (the newest offered version; the only source that offers it).
func (i *Installer) Install(ctx context.Context, by, id, version, source string) (Outcome, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if err := i.ready(); err != nil {
		return Outcome{}, err
	}
	if _, ok := i.find(id); ok {
		return Outcome{}, errf(ErrCodeAlreadyInstalled, "%s is installed already: update it, or remove it first", id)
	}
	offer, err := i.Service.Resolve(ctx, id, version, source)
	if err != nil {
		return Outcome{}, err
	}
	_, all := installedRequirements(i.PluginsDir)
	if e := checkChange(requirementFromIndex(id, offer.Version), nil, requirementsExcept(all, id)); e != nil {
		return Outcome{}, e
	}
	return i.run(ctx, by, EventInstalled, ActionInstall, offer, "")
}

// Update installs a newer version of an installed plugin, from the source it
// was installed from and no other. version may be empty.
func (i *Installer) Update(ctx context.Context, by, id, version string) (Outcome, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if err := i.ready(); err != nil {
		return Outcome{}, err
	}
	cur, ok := i.find(id)
	if !ok {
		return Outcome{}, errf(ErrCodeNotInstalled, "%s is not installed", id)
	}
	if err := i.refusePinned(ctx, id); err != nil {
		return Outcome{}, err
	}
	if cur.Source == "" {
		return Outcome{}, errf(ErrCodeNoSource, "%s was put in the plugins directory by hand, so no source updates it: remove it and install it from a source", id)
	}
	offer, err := i.Service.Resolve(ctx, id, version, cur.Source)
	if err != nil {
		return Outcome{}, err
	}
	have, _ := update.ParseVersion(cur.Version)
	want, _ := update.ParseVersion(offer.Version.Version)
	if want.Compare(have) <= 0 {
		return Outcome{}, errf(ErrCodeUpToDate, "%s %s is the newest version %s offers on this channel", id, cur.Version, cur.Source)
	}
	byID, all := installedRequirements(i.PluginsDir)
	var old *plugin.Requirement
	if r, ok := byID[id]; ok {
		old = &r
	}
	if e := checkChange(requirementFromIndex(id, offer.Version), old, requirementsExcept(all, id)); e != nil {
		return Outcome{}, e
	}
	return i.run(ctx, by, EventUpdated, ActionInstall, offer, cur.Version)
}

// refusePinned returns plugin_pinned when id is pinned (#517).
func (i *Installer) refusePinned(ctx context.Context, id string) error {
	if i.Pins == nil {
		return nil
	}
	pin, ok, err := i.Pins.Pinned(ctx, id)
	if err != nil {
		return fmt.Errorf("reading the pinned version of %s: %w", id, err)
	}
	if !ok || pin == "" {
		return nil
	}
	return &Error{CodeStr: ErrCodePinned, Msg: fmt.Sprintf("%s is pinned to version %s: unpin it before changing the version", id, pin),
		Extra: map[string]any{"plugin": id, "version": pin}}
}

// Pin pins the installed version of id so updates and rolls back leave it
// alone until it is unpinned (#517).
func (i *Installer) Pin(ctx context.Context, by, id string) (Outcome, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if err := i.ready(); err != nil {
		return Outcome{}, err
	}
	cur, ok := i.find(id)
	if !ok {
		return Outcome{}, errf(ErrCodeNotInstalled, "%s is not installed", id)
	}
	if i.Pins == nil {
		return Outcome{}, fmt.Errorf("pinning plugins is not available on this hub")
	}
	old, pinned, err := i.Pins.Pinned(ctx, id)
	if err != nil {
		return Outcome{}, fmt.Errorf("reading the pinned version of %s: %w", id, err)
	}
	if !pinned || old != cur.Version {
		if err := i.Pins.Pin(ctx, id, cur.Version); err != nil {
			return Outcome{}, fmt.Errorf("saving the pinned version of %s: %w", id, err)
		}
		i.audit(ctx, by, EventPinned, id, "version "+cur.Version)
	}
	return Outcome{Plugin: id, Action: "pin", Version: cur.Version}, nil
}

// Unpin lets id be updated or rolled back again (#517).
func (i *Installer) Unpin(ctx context.Context, by, id string) (Outcome, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if err := i.ready(); err != nil {
		return Outcome{}, err
	}
	cur, ok := i.find(id)
	if !ok {
		return Outcome{}, errf(ErrCodeNotInstalled, "%s is not installed", id)
	}
	if i.Pins == nil {
		return Outcome{}, fmt.Errorf("pinning plugins is not available on this hub")
	}
	pin, pinned, err := i.Pins.Pinned(ctx, id)
	if err != nil {
		return Outcome{}, fmt.Errorf("reading the pinned version of %s: %w", id, err)
	}
	if pinned {
		if err := i.Pins.Unpin(ctx, id); err != nil {
			return Outcome{}, fmt.Errorf("clearing the pinned version of %s: %w", id, err)
		}
		i.audit(ctx, by, EventUnpinned, id, "version "+pin)
		return Outcome{Plugin: id, Action: "unpin", Version: pin}, nil
	}
	return Outcome{Plugin: id, Action: "unpin", Version: cur.Version}, nil
}

// Rollback switches an installed plugin back to the previous version kept on
// disk (#517). The hub tests it like an update; a version that does not become
// healthy is rolled forward again and the action fails with rollback_unhealthy.
func (i *Installer) Rollback(ctx context.Context, by, id string) (Outcome, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if err := i.ready(); err != nil {
		return Outcome{}, err
	}
	cur, ok := i.find(id)
	if !ok {
		return Outcome{}, errf(ErrCodeNotInstalled, "%s is not installed", id)
	}
	if err := i.refusePinned(ctx, id); err != nil {
		return Outcome{}, err
	}
	if cur.Previous == "" {
		return Outcome{}, &Error{CodeStr: ErrCodeNoPrevious, Msg: fmt.Sprintf("%s has no previous version kept on disk to roll back to", id),
			Extra: map[string]any{"plugin": id}}
	}
	prevDir := filepath.Join(i.PluginsDir, id, cur.Previous)
	prevM, err := plugin.ReadManifestDir(prevDir)
	if err != nil || prevM.ID != id || prevM.Version != cur.Previous {
		return Outcome{}, &Error{CodeStr: ErrCodeNoPrevious, Msg: fmt.Sprintf("the previous version %s of %s is not usable on disk", cur.Previous, id),
			Extra: map[string]any{"plugin": id}}
	}
	curM, err := plugin.ReadManifestDir(cur.Dir)
	if err != nil {
		return Outcome{}, fmt.Errorf("reading the manifest of %s %s: %w", id, cur.Version, err)
	}
	oldReq, newReq := plugin.RequirementOf(curM), plugin.RequirementOf(prevM)
	_, all := installedRequirements(i.PluginsDir)
	if e := checkChange(newReq, &oldReq, requirementsExcept(all, id)); e != nil {
		return Outcome{}, e
	}
	i.progress.begin(id, "rollback", cur.Previous)
	i.progress.step(StepRollingBack, -1)
	fail := func(err error) (Outcome, error) {
		i.progress.finish(err)
		i.audit(ctx, by, EventInstallFailed, id, "rollback: "+err.Error())
		return Outcome{}, err
	}
	res, err := i.ask(ctx, by, Request{Action: ActionRollback, Plugin: id})
	if err != nil {
		return fail(err)
	}
	if res.Version != "" && res.Version != cur.Previous {
		return fail(fmt.Errorf("the helper switched %s to %s, not to the expected previous version %s", id, res.Version, cur.Previous))
	}
	i.reload()
	i.progress.step(StepTesting, -1)
	if herr := i.waitHealthy(ctx, id, cur.Previous); herr != nil {
		reason := herr.Error()
		if he, ok := herr.(*Error); ok {
			if r, ok := he.Extra["reason"].(string); ok && r != "" {
				reason = r
			}
		}
		// The rollback did not become healthy: switch back to the version
		// that was running (the helper swapped previous and current, so a
		// rollback action now returns to it).
		i.progress.step(StepRollingBack, -1)
		if _, uerr := i.ask(ctx, by, Request{Action: ActionRollback, Plugin: id}); uerr != nil {
			msg := fmt.Sprintf("rolling %s back to %s failed (%s), and restoring version %s failed too: %v", id, cur.Previous, reason, cur.Version, uerr)
			return fail(&Error{CodeStr: ErrCodeRollbackUnhealthy, Msg: msg,
				Extra: map[string]any{"plugin": id, "version": cur.Previous, "reason": reason}})
		}
		i.reload()
		msg := fmt.Sprintf("rolling %s back to %s failed (%s); version %s was restored", id, cur.Previous, reason, cur.Version)
		return fail(&Error{CodeStr: ErrCodeRollbackUnhealthy, Msg: msg,
			Extra: map[string]any{"plugin": id, "version": cur.Previous, "reason": reason, "restored": cur.Version}})
	}
	i.progress.finish(nil)
	i.audit(ctx, by, EventRolledBack, id, fmt.Sprintf("from %s to %s", cur.Version, cur.Previous))
	return Outcome{Plugin: id, Action: "rollback", Version: cur.Previous, From: cur.Version, Source: cur.Source}, nil
}

// Remove removes an installed plugin: its directory, with every version kept.
// Its data directory is left alone by default (ECO-5), so installing it again
// finds its state.
func (i *Installer) Remove(ctx context.Context, by, id string) (Outcome, error) {
	return i.RemoveWithOptions(ctx, by, id, false)
}

// RemoveWithOptions removes an installed plugin and, when deleteData is true,
// requests deletion of its state directory as well (#1126, ECO-5).
func (i *Installer) RemoveWithOptions(ctx context.Context, by, id string, deleteData bool) (Outcome, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if err := i.ready(); err != nil {
		return Outcome{}, err
	}
	// Presence on disk, not a usable manifest: a half-installed plugin is
	// removed all the same (#573), so the administrator is never stuck.
	if !Diagnose(i.PluginsDir, id).Present {
		return Outcome{}, errf(ErrCodeNotInstalled, "%s is not installed", id)
	}
	byID, all := installedRequirements(i.PluginsDir)
	if target, ok := byID[id]; ok {
		if e := checkRemoval(target, requirementsExcept(all, id)); e != nil {
			return Outcome{}, e
		}
	}
	cur, _ := i.find(id)
	req := Request{Action: ActionRemove, Plugin: id, DeleteData: deleteData}
	i.progress.begin(id, "remove", "")
	i.progress.step(StepRemoving, -1)
	res, err := i.ask(ctx, by, req)
	if err != nil {
		i.progress.finish(err)
		i.audit(ctx, by, EventInstallFailed, id, "remove: "+err.Error())
		return Outcome{}, err
	}
	i.progress.finish(nil)
	i.reload()
	if i.Pins != nil {
		if pin, pinned, perr := i.Pins.Pinned(ctx, id); perr == nil && pinned {
			if uerr := i.Pins.Unpin(ctx, id); uerr == nil && pin != "" {
				i.audit(ctx, by, EventUnpinned, id, "version "+pin+" (plugin removed)")
			}
		}
	}
	i.audit(ctx, by, EventRemoved, id, "version "+cur.Version)
	return Outcome{Plugin: id, Action: "remove", From: res.From}, nil
}

// Diagnose says what state the plugin directory of id is in, so the
// administrator sees what Repair would do before it does anything. It reads
// the directory as the hub's user and changes nothing.
func (i *Installer) Diagnose(id string) (Diagnosis, error) {
	if i.PluginsDir == "" {
		return Diagnosis{}, errf(ErrCodePluginsOff, "plugins are off: set plugins_dir (a directory owned by root) in the hub's configuration")
	}
	if !idRE.MatchString(id) || len(id) < 2 || len(id) > 40 {
		return Diagnosis{}, errf(ErrCodeNotInstalled, "%s is not a plugin id", id)
	}
	return Diagnose(i.PluginsDir, id), nil
}

// Repair gets a plugin out of a state the store cannot act on (#573). It
// diagnoses first and leaves a healthy plugin alone. What the root helper can
// fix on the spot (a link that points nowhere, a record that disagrees, a
// mode the hub cannot read, leftovers) it fixes; when the plugin cannot be
// used without its package, it downloads and verifies the version again from
// the signed source and only then lets the helper remove what was left and
// install it. It never removes a plugin put there by hand.
func (i *Installer) Repair(ctx context.Context, by, id string) (Outcome, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if err := i.ready(); err != nil {
		return Outcome{}, err
	}
	d, err := i.Diagnose(id)
	if err != nil {
		return Outcome{}, err
	}
	if !d.Present {
		return Outcome{}, errf(ErrCodeNotInstalled, "%s is not installed", id)
	}
	out := Outcome{Plugin: id, Action: "repair", Findings: d.Findings}
	if d.Healthy() {
		return out, nil
	}
	fail := func(err error) (Outcome, error) {
		i.progress.finish(err)
		i.audit(ctx, by, EventInstallFailed, id, "repair: "+err.Error())
		return out, err
	}
	i.progress.begin(id, "repair", "")
	i.progress.step(StepRepairing, -1)
	res, err := i.ask(ctx, by, Request{Action: ActionRepair, Plugin: id})
	if err != nil {
		return fail(err)
	}
	out.Actions = append(out.Actions, res.Actions...)
	after := Diagnose(i.PluginsDir, id)
	if !after.needsReinstall() {
		i.progress.finish(nil)
		i.reload()
		i.audit(ctx, by, EventRepaired, id, strings.Join(out.Actions, "; "))
		return out, nil
	}
	// The package is needed again. The source is the one that installed it, or
	// the only one that offers the plugin.
	i.progress.finish(nil)
	offer, err := i.Service.Resolve(ctx, id, "", after.Source)
	if err != nil {
		return fail(err)
	}
	reinstall := func() error {
		res, err := i.ask(ctx, by, Request{Action: ActionRepair, Plugin: id, Reinstall: true})
		if err != nil {
			return err
		}
		out.Actions = append(out.Actions, res.Actions...)
		return nil
	}
	in, err := i.run(ctx, by, EventRepaired, ActionInstall, offer, "", reinstall)
	if err != nil {
		return out, err
	}
	out.Version, out.Source = in.Version, in.Source
	out.Actions = append(out.Actions, fmt.Sprintf("installed %s %s again from %s", id, in.Version, in.Source))
	return out, nil
}

// Readiness states of an installer (GET /api/store, installer.state).
const (
	// ReadyOK: plugins_dir is set and the helper's path unit is installed.
	ReadyOK = "ready"
	// ReadyPluginsOff: plugins_dir is not set, so plugins are off.
	ReadyPluginsOff = "plugins_off"
	// ReadyHelperMissing: the unit that picks up a request is not on this
	// machine (an installation made before the store, or one that was not set
	// up by the installer): an install would wait for nobody.
	ReadyHelperMissing = "helper_missing"
)

// Readiness is what GET /api/store says about being able to install.
type Readiness struct {
	State string `json:"state"`
}

// helperUnit is the unit that picks a request up.
const helperUnit = "regulus-plugin-apply.path"

// Readiness reports whether an install, update or removal can work: plugins_dir
// set, and the helper's unit present. It looks for the unit file and does not
// ask systemd (the hub has no right to), so a unit that exists but is disabled
// is still reported ready; the request then ends with helper_timeout.
func (i *Installer) Readiness() Readiness {
	if i == nil || i.PluginsDir == "" {
		return Readiness{State: ReadyPluginsOff}
	}
	dirs := i.UnitDirs
	if len(dirs) == 0 {
		dirs = []string{"/etc/systemd/system", "/usr/lib/systemd/system", "/lib/systemd/system"}
	}
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join(d, helperUnit)); err == nil {
			return Readiness{State: ReadyOK}
		}
	}
	return Readiness{State: ReadyHelperMissing}
}

func (i *Installer) ready() error {
	if i.PluginsDir == "" {
		return errf(ErrCodePluginsOff, "plugins are off: set plugins_dir (a directory owned by root) in the hub's configuration")
	}
	if RequestPending(ApplyDir(i.DataDir)) {
		return errf(ErrCodeBusy, "another change of plugins is waiting for the helper")
	}
	return nil
}

// run downloads, stages and installs. before, when set, runs once the package
// is verified and staged and before the helper installs: a repair removes what
// is left there, so a failed download never costs the administrator the plugin.
func (i *Installer) run(ctx context.Context, by, event, action string, o Offer, from string, before ...func() error) (Outcome, error) {
	id, version := o.Plugin.ID, o.Version.Version
	shown := "install" // what the administrator asked for; the helper knows only install
	if event == EventUpdated {
		shown = "update"
	}
	i.progress.begin(id, shown, version)
	i.progress.step(StepDownloading, 0)
	fail := func(err error) (Outcome, error) {
		i.progress.finish(err)
		i.audit(ctx, by, EventInstallFailed, id, fmt.Sprintf("%s %s: %v", action, version, err))
		return Outcome{}, err
	}
	sdir := stagedDir(i.DataDir, id, version)
	_ = os.RemoveAll(sdir)
	if err := os.MkdirAll(sdir, 0o700); err != nil {
		return fail(errf(ErrCodeDownload, "cannot stage the package: %v", err))
	}
	defer func() { _ = os.RemoveAll(sdir) }()
	if err := os.MkdirAll(ApplyDir(i.DataDir), 0o750); err != nil {
		return fail(errf(ErrCodeHelperFailed, "cannot create the request directory: %v", err))
	}
	if err := i.download(ctx, o.Artifact, filepath.Join(sdir, stagedPackage), func(percent int) { i.progress.step(StepDownloading, percent) }); err != nil {
		return fail(err)
	}
	// From here the root helper takes over; until it says more, it is verifying.
	i.progress.step(StepVerifying, -1)
	if err := writeFile(filepath.Join(sdir, stagedIndex), o.Index); err != nil {
		return fail(errf(ErrCodeDownload, "cannot stage the index: %v", err))
	}
	if err := writeFile(filepath.Join(sdir, stagedBundle), o.Bundle); err != nil {
		return fail(errf(ErrCodeDownload, "cannot stage the signature: %v", err))
	}
	for _, b := range before {
		if err := b(); err != nil {
			return fail(err)
		}
	}
	res, err := i.ask(ctx, by, Request{Action: action, Plugin: id, Version: version, Source: o.Source.Name})
	if err != nil {
		return fail(err)
	}
	i.reload()
	i.audit(ctx, by, event, id, fmt.Sprintf("version %s from %s", version, o.Source.Name))
	// The package is in place and the plugins are read again: test it. A
	// program that exits at once, or a manifest the supervisor refuses, ends the
	// bar in an error with the reason. An install or update stays installed
	// (Repair or Remove are on its card); a rollback is undone by Rollback.
	i.progress.step(StepTesting, -1)
	if err := i.waitHealthy(ctx, id, version); err != nil {
		return fail(err)
	}
	i.progress.finish(nil)
	if res.From != "" {
		from = res.From
	}
	return Outcome{Plugin: id, Action: action, Version: version, From: from, Source: o.Source.Name}, nil
}

// waitHealthy waits until the supervisor says the plugin runs (or is only a page
// in the dashboard), up to HealthWait. It fails at once when the supervisor
// says the plugin failed, cannot run here or is invalid.
func (i *Installer) waitHealthy(ctx context.Context, id, version string) error {
	if i.Health == nil {
		return nil
	}
	wait, poll := i.HealthWait, i.HealthPoll
	if wait == 0 {
		wait = 15 * time.Second
	}
	if poll == 0 {
		poll = 200 * time.Millisecond
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	tick := time.NewTicker(poll)
	defer tick.Stop()
	last := ""
	for {
		state, lastErr, found := i.Health(id)
		switch {
		case found && (state == "running" || state == "loaded"):
			return nil
		case found && (state == "failed" || state == "incompatible" || state == "invalid" || state == "unmet"):
			return unhealthy(id, version, state, lastErr)
		}
		if found {
			last = lastErr
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			if !found {
				return unhealthy(id, version, "unknown", "the hub does not list it")
			}
			return unhealthy(id, version, state, last)
		case <-tick.C:
		}
	}
}

func unhealthy(id, version, state, reason string) error {
	msg := fmt.Sprintf("%s %s was installed but is not healthy (%s)", id, version, state)
	if reason != "" {
		msg += ": " + reason
	}
	msg += "; it stays installed: repair or remove it"
	return &Error{CodeStr: ErrCodeUnhealthy, Msg: msg, Extra: map[string]any{"state": state, "reason": reason}}
}

func (i *Installer) reload() {
	if i.Reload != nil {
		i.Reload()
	}
}

func (i *Installer) audit(ctx context.Context, by, event, target, detail string) {
	if i.Audit != nil {
		i.Audit(ctx, by, event, target, detail)
	}
}

// ask leaves the request, waits for the helper's result and turns a failure
// into an Error with the helper's code.
func (i *Installer) ask(ctx context.Context, by string, req Request) (Result, error) {
	if i.HelperClient != nil {
		return i.askUnified(ctx, req)
	}
	dir := ApplyDir(i.DataDir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return Result{}, errf(ErrCodeHelperFailed, "cannot create the request directory: %v", err)
	}
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return Result{}, err
	}
	req.ID, req.RequestedBy, req.RequestedAt = hex.EncodeToString(nonce[:]), by, time.Now().UTC()
	if err := WriteRequest(dir, req); err != nil {
		return Result{}, errf(ErrCodeHelperFailed, "cannot leave the request: %v", err)
	}
	wait, poll := i.Wait, i.Poll
	if wait == 0 {
		wait = HelperTimeout
	}
	if poll == 0 {
		poll = 200 * time.Millisecond
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	tick := time.NewTicker(poll)
	defer tick.Stop()
	for {
		if res, ok := ReadResult(dir); ok && res.RequestID == req.ID {
			if res.Outcome == OutcomeApplied {
				return res, nil
			}
			return res, &Error{CodeStr: ErrCodeHelperFailed, Msg: res.Message, Helper: res.Code}
		}
		// The helper says which step it is in; an older file is for another request.
		if p, ok := ReadProgress(dir); ok && p.RequestID == req.ID && p.Step != "" {
			i.progress.step(p.Step, -1)
		}
		select {
		case <-ctx.Done():
			i.withdraw(dir)
			return Result{}, ctx.Err()
		case <-deadline.C:
			i.withdraw(dir)
			return Result{}, errf(ErrCodeHelperTimeout, "the helper did not answer in %s: is regulus-plugin-apply.path enabled? (the request was withdrawn)", wait)
		case <-tick.C:
		}
	}
}

// withdraw removes a request nobody took, so it cannot run later when the
// helper is switched on.
func (i *Installer) withdraw(dir string) { _ = os.Remove(filepath.Join(dir, requestName)) }

func (i *Installer) askUnified(ctx context.Context, req Request) (Result, error) {
	var op string
	switch req.Action {
	case ActionInstall:
		op = OpPluginInstall
	case ActionRemove:
		op = OpPluginRemove
	case ActionRepair:
		op = OpPluginRepair
	case ActionRollback:
		op = OpPluginRollback
	default:
		return Result{}, errf(ErrCodeHelperFailed, "unknown plugin action %q", req.Action)
	}
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return Result{}, err
	}
	reqID := hex.EncodeToString(nonce[:])

	type callResult struct {
		resp roothelper.Response
		err  error
	}
	done := make(chan callResult, 1)
	go func() {
		resp, err := i.HelperClient.Call(ctx, op, req.Plugin, HelperArgs{
			RequestID: reqID,
			Version:   req.Version,
			Source:    req.Source,
			Reinstall: req.Reinstall,

			DeleteData: req.DeleteData,
		})
		done <- callResult{resp: resp, err: err}
	}()

	dir := ApplyDir(i.DataDir)
	poll := i.Poll
	if poll == 0 {
		poll = 200 * time.Millisecond
	}
	tick := time.NewTicker(poll)
	defer tick.Stop()
	var cr callResult
waitLoop:
	for {
		select {
		case cr = <-done:
			break waitLoop
		case <-tick.C:
			if i.DataDir != "" {
				if p, ok := ReadProgress(dir); ok && p.RequestID == reqID && p.Step != "" {
					i.progress.step(p.Step, -1)
				}
			}
		}
	}
	if i.DataDir != "" {
		if p, ok := ReadProgress(dir); ok && p.RequestID == reqID && p.Step != "" {
			i.progress.step(p.Step, -1)
		}
	}

	if cr.err != nil {
		return Result{}, errf(ErrCodeHelperFailed, "unified root helper call failed: %v", cr.err)
	}
	resp := cr.resp
	var res Result
	if len(resp.Data) > 0 {
		_ = json.Unmarshal(resp.Data, &res)
	}
	if !resp.OK {
		helperCode := res.Code
		if helperCode == "" && len(resp.Args) > 0 {
			helperCode = resp.Args[0]
		}
		msg := res.Message
		if msg == "" {
			msg = resp.Message
		}
		return res, &Error{CodeStr: ErrCodeHelperFailed, Msg: msg, Helper: helperCode}
	}
	return res, nil
}

func writeFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0o600)
}

// download fetches the package of a and writes it to dst, checking the size
// and the SHA-256 that the signed index gives. HTTPS only, except for a
// loopback address (tests, a local mirror).
func (i *Installer) download(ctx context.Context, a Artifact, dst string, onPercent func(int)) error {
	if a.Size <= 0 || a.Size > MaxPackage || len(a.SHA256) != 64 {
		return errf(ErrCodeDownload, "the index gives no usable size and checksum for the package")
	}
	u, err := url.Parse(a.URL)
	if err != nil || u.Host == "" {
		return errf(ErrCodeDownload, "the package address is not a URL")
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !isLoopback(u.Hostname())) {
		return errf(ErrCodeDownload, "the package address is not https")
	}
	c := i.Client
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Minute}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return errf(ErrCodeDownload, "%v", err)
	}
	req.Header.Set("User-Agent", "regulus-hub-store")
	resp, err := c.Do(req)
	if err != nil {
		return errf(ErrCodeDownload, "downloading the package: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return errf(ErrCodeDownload, "the package server answered %s", resp.Status)
	}
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errf(ErrCodeDownload, "%v", err)
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h, &countWriter{total: a.Size, report: onPercent}), io.LimitReader(resp.Body, a.Size+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return errf(ErrCodeDownload, "downloading the package: %v", err)
	}
	if n != a.Size {
		return errf(ErrCodeDownload, "the package is not %d bytes, as the signed index says", a.Size)
	}
	if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(h.Sum(nil))), []byte(strings.ToLower(a.SHA256))) != 1 {
		return errf(ErrCodeDownload, "the package does not match the checksum of the signed index")
	}
	return nil
}

// countWriter reports the percentage of the download each time it changes
// (at most 100 times): the size is known, from the signed index.
type countWriter struct {
	total, done int64
	last        int
	report      func(int)
}

func (c *countWriter) Write(p []byte) (int, error) {
	c.done += int64(len(p))
	if c.report != nil && c.total > 0 {
		pc := int(c.done * 100 / c.total)
		if pc > 100 {
			pc = 100
		}
		if pc != c.last {
			c.last = pc
			c.report(pc)
		}
	}
	return len(p), nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
