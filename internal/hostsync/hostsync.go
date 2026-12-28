package hostsync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/CodexCircle/Regulus/internal/nodeaccess"
	"github.com/CodexCircle/Regulus/internal/noderole"
)

// Options say where things are; Defaults is what a package installs.
type Options struct {
	// UnitDirs are the places a package or an administrator puts units; a unit
	// found in any of them is left alone.
	UnitDirs []string
	// WriteDir is where a missing unit is written.
	WriteDir string
	// PackageDirs are the places a package installs its units, in the order
	// systemd looks in them; UnitDrift compares the first copy found.
	PackageDirs []string
	// PluginsDir is the plugins directory the store's helper writes (root
	// owned); it is also the value given to plugins_dir.
	PluginsDir string
	// AdoptPlugins, when set, adopts existing plugins without an install
	// record during host-sync (#1129).
	AdoptPlugins func(pluginsDir string) ([]string, error)
	// EnvFile is the hub's environment file (EnvironmentFile of the service).
	EnvFile string
	// ConfigFile is the hub's configuration file, read only to see whether
	// plugins_dir is set there.
	ConfigFile string
	// AgentEnvFile and AgentConfigFile are the same two files for an agent
	// (/etc/regulus/agent.env, agent.yaml), read for its data_dir.
	AgentEnvFile    string
	AgentConfigFile string
	// HubDataDir, when set, is the data directory the running hub uses (its
	// configuration, as loaded); host-sync as root leaves it empty and reads the
	// environment file and the configuration file the way the service does.
	HubDataDir string
	// Units holds the embedded unit files (packaging.Units).
	Units fs.FS
	// Run runs a command (systemctl); nil uses the real one.
	Run func(ctx context.Context, name string, args ...string) error
	// NodeAccess re-asserts the sshd drop-in of SSH access
	// on a node where it is already on, and does nothing where it is off
	// (nodeaccess.Reassert). Nil skips the step.
	NodeAccess func(ctx context.Context) ([]string, error)
}

// Defaults are the paths of a package installation.
func Defaults(units fs.FS) Options {
	return Options{
		UnitDirs:    []string{"/etc/systemd/system", "/usr/lib/systemd/system", "/lib/systemd/system"},
		WriteDir:    "/etc/systemd/system",
		PackageDirs: []string{"/usr/lib/systemd/system", "/lib/systemd/system"},
		PluginsDir:  "/usr/local/lib/regulus/plugins",
		EnvFile:     "/etc/regulus/regulus.env",
		ConfigFile:  "/etc/regulus/config.yaml",
		Units:       units,

		AgentEnvFile:    "/etc/regulus/agent.env",
		AgentConfigFile: "/etc/regulus/agent.yaml",
		NodeAccess: func(ctx context.Context) ([]string, error) {
			return nodeaccess.Reassert(ctx, nodeaccess.RealHost())
		},
	}
}

const (
	hubUpdateUnit   = "regulus-update.path"
	agentUpdateUnit = "regulus-agent-update.path"
	hubService      = "regulus.service"
	pluginsEnv      = "REGULUS_PLUGINS_DIR"
)

// The root helper of the system packages (#451), for a hub and for an agent:
// each is a path unit and the service it starts.
var (
	aptHubUnits   = []string{"regulus-apt.path", "regulus-apt.service"}
	aptAgentUnits = []string{"regulus-agent-apt.path", "regulus-agent-apt.service"}
)

// The root helper of the apps (Docker and the lifecycle of an app, #737 to
// #739), for a hub's server and for an agent.
var (
	appsHubUnits   = []string{"regulus-apps.path", "regulus-apps.service"}
	appsAgentUnits = []string{"regulus-agent-apps.path", "regulus-agent-apps.service"}
)

// The root helper of the power commands (restart and shut down a node from the
// dashboard, #705), for a hub and for an agent.
var (
	powerHubUnits   = []string{"regulus-power.path", "regulus-power.service"}
	powerAgentUnits = []string{"regulus-agent-power.path", "regulus-agent-power.service"}
)

// The root helper of disk health (S.M.A.R.T., #149), for a hub's server and
// for an agent. Unlike the others it is written and never enabled: reading the
// disks is a grant the administrator gives (docs/disk-health.md).
var (
	smartHubUnits   = []string{"regulus-smart.path", "regulus-smart.service"}
	smartAgentUnits = []string{"regulus-agent-smart.path", "regulus-agent-smart.service"}
)

// pluginUnits is the isolated plugin template unit (#1125); plugin install,
// update, remove, repair and rollback run through the unified root helper (#1010).
var pluginUnits = []string{"regulus-plugin@.service"}

// helperUnits are the files of the unified Go root helper (#60, #1013).
var helperUnits = []string{"regulus-helper.socket", "regulus-helper.service"}

func run(ctx context.Context, name string, args ...string) error {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Sync brings the machine up to date and returns one line for each thing it
// changed (none when everything was right). It tries every step even when one
// fails, and returns the failures joined; the caller must not let them fail an
// update.
//
// Today: on a hub that installs its updates (units, the plugins directory,
// plugins_dir, the plugin store's helper enabled), on a hub and on an agent that
// install theirs the root helper of the system packages (#451), a drop-in for
// each helper unit when data_dir is not the default (#378), and, on any
// node where SSH access is already on, its sshd drop-in (and removes the old sudoers file).
func Sync(ctx context.Context, o Options) (changes []string, err error) {
	return repair(ctx, o, scope{all: true})
}

// scope says what a run may change: everything (Sync, after an update) or only
// the items an administrator chose (Repair, from the dashboard).
type scope struct {
	all bool
	ids map[string]bool
}

func (s scope) has(id string) bool { return s.all || s.ids[id] }

// repair is Sync and Repair: the steps are the same, so a thing a version needs
// is listed once, and what Check reports is what a run fixes.
func repair(ctx context.Context, o Options, sc scope) (changes []string, err error) {
	if o.Run == nil {
		o.Run = run
	}
	var errs []error
	note := func(format string, a ...any) { changes = append(changes, fmt.Sprintf(format, a...)) }
	fail := func(e error) { errs = append(errs, e) }
	// Independent of the hub's helpers: it applies to a server that runs only
	// the agent too. Where SSH access is off it creates nothing.
	if o.NodeAccess != nil && sc.all {
		nc, nerr := o.NodeAccess(ctx)
		for _, c := range nc {
			note("ssh access: %s", c)
		}
		if nerr != nil {
			fail(fmt.Errorf("ssh access: %w", nerr))
		}
	}
	// Only a machine that installs updates from the dashboard has the root
	// helpers; the installer and the package decide the same way.
	isHub, isAgent := roles(ctx, o)
	// The units of the helpers follow a data_dir other than the default, after
	// the units exist (#378).
	if isHub {
		syncPlugins(ctx, o, sc, note, fail)
		syncApt(ctx, o, sc, aptHubUnits, note, fail)
		syncApt(ctx, o, sc, powerHubUnits, note, fail)
		syncApt(ctx, o, sc, appsHubUnits, note, fail)
		syncDataDir(ctx, o, sc, true, note, fail)
		syncUnits(ctx, o, sc, smartHubUnits, false, note, fail)
		if sc.all {
			syncNodeState(o, true, note, fail)
		}
	}
	if isAgent {
		syncApt(ctx, o, sc, aptAgentUnits, note, fail)
		syncApt(ctx, o, sc, powerAgentUnits, note, fail)
		syncApt(ctx, o, sc, appsAgentUnits, note, fail)
		syncDataDir(ctx, o, sc, false, note, fail)
		syncUnits(ctx, o, sc, smartAgentUnits, false, note, fail)
		if sc.all {
			syncNodeState(o, false, note, fail)
		}
	}
	if isHub || isAgent {
		syncUnits(ctx, o, sc, helperUnits, true, note, fail)
		syncChangedUnits(ctx, o, sc, isHub, isAgent, note, fail)
		syncNetlink(ctx, o, isHub, isAgent, sc, note, fail)
	}
	return changes, errors.Join(errs...)
}

// syncNodeState creates node-state.json in the node's data directory when
// missing (#1069, UPD-1) and leaves an existing file untouched (UPD-6).
func syncNodeState(o Options, hub bool, note func(string, ...any), fail func(error)) {
	dir := dataDirOf(o, hub)
	if hub {
		dir = hubDataDir(o)
	}
	if !validDataDir(dir) {
		return
	}
	// Only initialize when the data directory already exists so unit tests with
	// synthetic default paths do not touch /var/lib/regulus on the host.
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return
	}
	created, err := noderole.EnsureStateFile(dir)
	if err != nil {
		fail(fmt.Errorf("node state: %w", err))
		return
	}
	if created {
		note("wrote %s", filepath.Join(dir, noderole.StateFileName))
	}
}

// syncApt puts the units of a root helper (the system packages' one, #451, or
// the power commands' one, #705) on the machine when it has none of them, and
// enables the path unit then. A unit that exists, from
// the package or an administrator, is left alone, and so is whether it is
// enabled: an administrator who disabled the helper keeps it disabled. The
// directory the agent and the helper share is made by the agent itself.
func syncApt(ctx context.Context, o Options, sc scope, names []string, note func(string, ...any), fail func(error)) {
	syncUnits(ctx, o, sc, names, true, note, fail)
}

// syncUnits writes the units of a root helper that the machine has none of;
// with enable it also enables the first (the path unit) then. Without it the
// units are only put there, off, for a helper the administrator turns on
// (disk health, #149): it never enables one, and never disables one either.
func syncUnits(ctx context.Context, o Options, sc scope, names []string, enable bool, note func(string, ...any), fail func(error)) {
	wrote := false
	for _, name := range names {
		if !sc.has(unitID(name)) {
			continue
		}
		// If it exists in PackageDirs and matches o.Units, nothing to write.
		// If it exists in WriteDir, writeManagedUnit updates only unmodified
		// host-sync copies and refuses admin-edited ones (UPD-6).
		if _, err := os.Stat(filepath.Join(o.WriteDir, name)); err != nil && unitExists(o.UnitDirs, name) {
			continue
		}
		data, rerr := fs.ReadFile(o.Units, name)
		if rerr != nil {
			fail(fmt.Errorf("the embedded %s: %w", name, rerr))
			continue
		}
		written, refused, werr := writeManagedUnit(o, name, data)
		if werr != nil {
			fail(werr)
			continue
		}
		if refused {
			note("kept %s (administrator-edited)", filepath.Join(o.WriteDir, name))
			continue
		}
		if written {
			wrote = true
			note("wrote %s", filepath.Join(o.WriteDir, name))
		}
	}
	if !wrote {
		return
	}
	if rerr := o.Run(ctx, "systemctl", "daemon-reload"); rerr != nil {
		fail(rerr)
	}
	if !enable {
		return
	}
	if eerr := o.Run(ctx, "systemctl", "enable", "--now", names[0]); eerr != nil {
		fail(eerr)
	} else {
		note("enabled %s", names[0])
	}
}

// syncChangedUnits updates package-owned systemd units that changed in the new
// release (#1356, UPD-1) by writing a marked copy to WriteDir unless an
// administrator created or edited the WriteDir copy (UPD-6).
func syncChangedUnits(ctx context.Context, o Options, sc scope, isHub, isAgent bool, note func(string, ...any), fail func(error)) {
	if o.Units == nil {
		return
	}
	var names []string
	if isHub {
		names = append(names, hubUnits...)
	}
	if isAgent {
		names = append(names, agentUnits...)
	}
	var changed []string
	for _, name := range names {
		if !sc.has(unitID(name)) {
			continue
		}
		if unitCompare(o, name) != cmpDiffers {
			continue
		}
		data, rerr := fs.ReadFile(o.Units, name)
		if rerr != nil {
			continue
		}
		written, refused, werr := writeManagedUnit(o, name, data)
		if werr != nil {
			fail(werr)
			continue
		}
		if refused {
			note("kept %s (administrator-edited)", filepath.Join(o.WriteDir, name))
			continue
		}
		if written {
			changed = append(changed, name)
			note("updated %s", filepath.Join(o.WriteDir, name))
		}
	}
	if len(changed) == 0 {
		return
	}
	if rerr := o.Run(ctx, "systemctl", "daemon-reload"); rerr != nil {
		fail(rerr)
		return
	}
	for _, name := range changed {
		switch name {
		case hubService, "regulus-agent.service", "regulus-update.service", "regulus-agent-update.service", "regulus-helper.service":
			// Never restart the service running the update or host-sync itself.
			continue
		}
		if err := o.Run(ctx, "systemctl", "is-active", "--quiet", name); err == nil {
			if rerr := o.Run(ctx, "systemctl", "try-restart", name); rerr != nil {
				fail(rerr)
			}
		}
	}
}

// syncPlugins is the plugin store's helper of a hub that installs its updates:
// its units, the plugins directory, plugins_dir, and the helper enabled.
func syncPlugins(ctx context.Context, o Options, sc scope, note func(string, ...any), fail func(error)) {
	wroteUnit := false
	for _, name := range pluginUnits {
		if !sc.has(unitID(name)) {
			continue
		}
		if _, err := os.Stat(filepath.Join(o.WriteDir, name)); err != nil && unitExists(o.UnitDirs, name) {
			continue
		}
		data, rerr := fs.ReadFile(o.Units, name)
		if rerr != nil {
			fail(fmt.Errorf("the embedded %s: %w", name, rerr))
			continue
		}
		written, refused, werr := writeManagedUnit(o, name, data)
		if werr != nil {
			fail(werr)
			continue
		}
		if refused {
			note("kept %s (administrator-edited)", filepath.Join(o.WriteDir, name))
			continue
		}
		if written {
			wroteUnit = true
			note("wrote %s", filepath.Join(o.WriteDir, name))
		}
	}

	// The plugins directory and the directory above it must be readable and
	// searchable by the hub's user: this runs under UMask=0077 (the update
	// helper's), so a directory created here with 0755 would be 0700 and the
	// hub could not read the plugins ("permission denied"), and an installation
	// updated by an earlier version already has them that way.
	for _, dir := range []string{filepath.Dir(o.PluginsDir), o.PluginsDir} {
		if !sc.has(dirID(dir)) {
			continue
		}
		msg, derr := ensureReadableDir(dir)
		if derr != nil {
			fail(derr)
		} else if msg != "" {
			note("%s", msg)
		}
	}

	envChanged := false
	if sc.has(settingPluginsDir) && !pluginsDirSet(o) {
		if aerr := appendEnv(o.EnvFile, pluginsEnv+"="+o.PluginsDir); aerr != nil {
			fail(aerr)
		} else {
			envChanged = true
			note("set %s=%s in %s", pluginsEnv, o.PluginsDir, o.EnvFile)
		}
	}

	if wroteUnit {
		if rerr := o.Run(ctx, "systemctl", "daemon-reload"); rerr != nil {
			fail(rerr)
		}
	}
	// Retire the legacy path-unit helper on Sync (#1010): plugin operations now
	// run through the unified root helper (regulus-helper.socket).
	if sc.all && o.Run(ctx, "systemctl", "is-enabled", "--quiet", "regulus-plugin-apply.path") == nil {
		if derr := o.Run(ctx, "systemctl", "disable", "--now", "regulus-plugin-apply.path"); derr != nil {
			fail(derr)
		} else {
			note("disabled legacy regulus-plugin-apply.path")
		}
	}
	// The hub reads plugins_dir once, when it starts.
	if envChanged {
		if rerr := o.Run(ctx, "systemctl", "try-restart", hubService); rerr != nil {
			fail(rerr)
		} else {
			note("restarted %s to read plugins_dir", hubService)
		}
	}

	if sc.all && o.AdoptPlugins != nil && o.PluginsDir != "" {
		notes, err := o.AdoptPlugins(o.PluginsDir)
		if err != nil {
			fail(err)
		}
		for _, n := range notes {
			note("%s", n)
		}
	}
}

// ensureReadableDir creates dir when it is missing (0755, whatever the umask)
// and, when it exists, adds the read and search bits for group and others that
// it lacks. It never removes a permission and never touches the owner: what an
// administrator made stricter than 0755 in another way (a group) is kept.
func ensureReadableDir(dir string) (string, error) {
	st, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		if err := os.Chmod(dir, 0o755); err != nil { // not the umask's
			return "", err
		}
		return fmt.Sprintf("created %s (owned by root: whatever is in it runs as the hub's user)", dir), nil
	}
	if err != nil {
		return "", err
	}
	if !st.IsDir() {
		return "", fmt.Errorf("%s is not a directory", dir)
	}
	perm := st.Mode().Perm()
	if want := perm | 0o055; want != perm {
		if err := os.Chmod(dir, want); err != nil {
			return "", err
		}
		return fmt.Sprintf("made %s readable by the hub's user (mode %o, was %o)", dir, want, perm), nil
	}
	return "", nil
}

func unitExists(dirs []string, name string) bool {
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join(d, name)); err == nil {
			return true
		}
	}
	return false
}

func writeFile(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// pluginsDirSet reports whether the administrator (or an earlier run) already
// decided plugins_dir: a line for it in the environment file, even an empty
// one, or the key in the configuration file. The process environment is not
// looked at: this runs under systemd's helper unit, not the hub's.
func pluginsDirSet(o Options) bool {
	if data, err := os.ReadFile(o.EnvFile); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			l := strings.TrimSpace(line)
			l = strings.TrimPrefix(l, "export ")
			if strings.HasPrefix(l, pluginsEnv+"=") {
				return true
			}
		}
	}
	if data, err := os.ReadFile(o.ConfigFile); err == nil {
		var m map[string]any
		if yaml.Unmarshal(data, &m) == nil {
			if _, ok := m["plugins_dir"]; ok {
				return true
			}
		}
	}
	return false
}

// appendEnv adds a line to the environment file, keeping its owner and mode;
// a file that does not exist is created for root and the service's group.
func appendEnv(path, line string) error {
	existing, err := os.ReadFile(path)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return err
	}
	var b bytes.Buffer
	if len(existing) > 0 && !bytes.HasSuffix(existing, []byte("\n")) {
		b.WriteByte('\n')
	}
	b.WriteString(line + "\n")
	if missing {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o640)
	if err != nil {
		return err
	}
	if _, err := f.Write(b.Bytes()); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if missing {
		if g, gerr := user.LookupGroup("regulus"); gerr == nil {
			if gid, cerr := strconv.Atoi(g.Gid); cerr == nil {
				_ = os.Chown(path, 0, gid)
			}
		}
	}
	return nil
}
