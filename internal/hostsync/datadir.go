package hostsync

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// A data_dir other than the default (#378). The units of the root helpers
// carry /var/lib/regulus (a hub) or /var/lib/regulus-agent (an agent) in their
// text: the path units watch <data_dir>/<helper>-apply/request.json, and the
// services are started with --data-dir. With another data_dir nothing watches
// the place the hub writes to, so an Install button (and every other button
// that leaves a request) would wait for nothing.
//
// The package's units are not edited. For each of them host-sync writes a
// systemd drop-in, <unit>.d/10-regulus-data-dir.conf in /etc/systemd/system,
// made from the embedded unit with the default directory replaced by the
// configured one: the path unit gets its PathExists= reset and set again, the
// service its ExecStart= (and ReadWritePaths= entries, which add). A drop-in
// survives a package upgrade, and removing the file undoes it.
//
// It never overrides an administrator: a unit that already has a drop-in of
// another name that sets what ours would set (the workaround this page used to
// describe, `systemctl edit`) is left alone, and so is a drop-in of this name
// that lacks our first line. It writes nothing for a directory that cannot be
// carried safely into a unit file (a space, a quote, a % or $, a relative path).

const (
	// SettingDataDir and SettingAgentDataDir are the ids of the Check items for
	// the hub's and the agent's data directory.
	SettingDataDir      = "setting:data_dir"
	settingAgentDataDir = "setting:agent_data_dir"

	// StatusUnsafe is a data_dir that cannot be put into a unit file.
	StatusUnsafe = "unsafe"

	defaultHubDataDir   = "/var/lib/regulus"
	defaultAgentDataDir = "/var/lib/regulus-agent"

	dropInFile = "10-regulus-data-dir.conf"
	// dropInMark is the first line of a drop-in this package wrote: only a file
	// that has it is ever rewritten or removed.
	dropInMark = "# Written by `regulus host-sync` from data_dir. Delete this file to undo it (docs/updates.md, \"Custom data_dir\")."

	envDataDir      = "REGULUS_DATA_DIR"
	envAgentDataDir = "REGULUS_AGENT_DATA_DIR"
)

// The units that carry the data directory, in the order they are written.
var (
	dataDirHubUnits = []string{
		hubUpdateUnit, "regulus-update.service",
		"regulus-plugin-apply.path", "regulus-plugin-apply.service",
		"regulus-apt.path", "regulus-apt.service",
		"regulus-power.path", "regulus-power.service",
		"regulus-apps.path", "regulus-apps.service",
	}
	dataDirAgentUnits = []string{
		agentUpdateUnit, "regulus-agent-update.service",
		"regulus-agent-apt.path", "regulus-agent-apt.service",
		"regulus-agent-power.path", "regulus-agent-power.service",
		"regulus-agent-apps.path", "regulus-agent-apps.service",
	}
)

// safeDirRE is what a data directory may be made of to be copied into a unit
// file without quoting: an absolute path of letters, digits and . _ - /
var safeDirRE = regexp.MustCompile(`^/[A-Za-z0-9._/-]+$`)

// validDataDir says whether dir can be put in a unit file as it is.
func validDataDir(dir string) bool {
	return safeDirRE.MatchString(dir) && filepath.Clean(dir) == dir && dir != "/"
}

// dataDirOf is the data directory of a hub (hub true) or an agent that the
// machine is configured with: the environment file of the service, else the
// configuration file, else the default. It reads what the service reads and
// nothing else: a --data-dir in the unit is not looked at.
func dataDirOf(o Options, hub bool) string {
	env, cfgFile, key, def := o.EnvFile, o.ConfigFile, envDataDir, defaultHubDataDir
	if !hub {
		env, cfgFile, key, def = o.AgentEnvFile, o.AgentConfigFile, envAgentDataDir, defaultAgentDataDir
	}
	if v, ok := envValue(env, key); ok && v != "" {
		return filepath.Clean(v)
	}
	if cfgFile != "" {
		if data, err := os.ReadFile(cfgFile); err == nil {
			var m struct {
				DataDir string `yaml:"data_dir"`
			}
			if yaml.Unmarshal(data, &m) == nil && m.DataDir != "" {
				return filepath.Clean(m.DataDir)
			}
		}
	}
	return def
}

// hubDataDir is the hub's data directory: what the running hub said it uses
// (Options.HubDataDir), else what the machine is configured with.
func hubDataDir(o Options) string {
	if o.HubDataDir != "" {
		return filepath.Clean(o.HubDataDir)
	}
	return dataDirOf(o, true)
}

// envValue returns the last value of key in an environment file, without the
// quotes an installer may have put around it.
func envValue(path, key string) (string, bool) {
	if path == "" {
		return "", false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	val, found := "", false
	for _, line := range strings.Split(string(data), "\n") {
		l := strings.TrimPrefix(strings.TrimSpace(line), "export ")
		if v, ok := strings.CutPrefix(l, key+"="); ok {
			v = strings.TrimSpace(v)
			if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
				v = v[1 : len(v)-1]
			}
			val, found = v, true
		}
	}
	return val, found
}

// replaceDir returns value with the default directory replaced by dir when
// value is the default or a path below it, and false when it is something else
// (/var/lib/regulus-update is not below /var/lib/regulus).
func replaceDir(value, def, dir string) (string, bool) {
	if value == def {
		return dir, true
	}
	if rest, ok := strings.CutPrefix(value, def+"/"); ok {
		return dir + "/" + rest, true
	}
	return "", false
}

// dropInFor makes the drop-in of one unit for the directory dir, from the
// embedded unit; empty when the unit carries the default directory nowhere.
func dropInFor(o Options, name, def, dir string) (string, error) {
	data, err := fs.ReadFile(o.Units, name)
	if err != nil {
		return "", fmt.Errorf("the embedded %s: %w", name, err)
	}
	var path, service, rw []string
	for _, line := range strings.Split(string(data), "\n") {
		l := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(l, "PathExists="):
			if v, ok := replaceDir(strings.TrimPrefix(l, "PathExists="), def, dir); ok {
				path = append(path, "PathExists="+v)
			}
		case strings.HasPrefix(l, "ExecStart="):
			fields := strings.Fields(strings.TrimPrefix(l, "ExecStart="))
			changed := false
			for i := 0; i+1 < len(fields); i++ {
				if fields[i] == "--data-dir" {
					if v, ok := replaceDir(fields[i+1], def, dir); ok {
						fields[i+1], changed = v, true
					}
				}
			}
			if changed {
				service = append(service, "ExecStart="+strings.Join(fields, " "))
			}
		case strings.HasPrefix(l, "ReadWritePaths="):
			for _, tok := range strings.Fields(strings.TrimPrefix(l, "ReadWritePaths=")) {
				prefix := ""
				if strings.HasPrefix(tok, "-") {
					prefix, tok = "-", tok[1:]
				}
				if v, ok := replaceDir(tok, def, dir); ok {
					rw = append(rw, prefix+v)
				}
			}
		}
	}
	var b strings.Builder
	b.WriteString(dropInMark + "\n")
	switch {
	case len(path) > 0:
		// An empty assignment resets the list: the default path is dropped.
		b.WriteString("[Path]\nPathExists=\n" + strings.Join(path, "\n") + "\n")
	case len(service) > 0 || len(rw) > 0:
		b.WriteString("[Service]\n")
		if len(service) > 0 {
			b.WriteString("ExecStart=\n" + strings.Join(service, "\n") + "\n")
		}
		if len(rw) > 0 {
			// Adds to the unit's own list, which still names the default
			// directory; harmless, and the unit stays the package's.
			b.WriteString("ReadWritePaths=" + strings.Join(rw, " ") + "\n")
		}
	default:
		return "", nil
	}
	return b.String(), nil
}

// dataDirState is what a unit's drop-in directory holds.
type dataDirState int

const (
	ddAbsent  dataDirState = iota // nothing of ours, nothing of an administrator's
	ddOurs                        // our file, with this content
	ddStale                       // our file, with other content
	ddForeign                     // a file of the name without our first line, or another file that sets the same thing
)

// dropInState looks at <WriteDir>/<name>.d for the content want.
func dropInState(o Options, name, want string) dataDirState {
	dir := filepath.Join(o.WriteDir, name+".d")
	if data, err := os.ReadFile(filepath.Join(dir, dropInFile)); err == nil {
		switch {
		case !bytes.HasPrefix(data, []byte(dropInMark+"\n")):
			return ddForeign
		case string(data) == want:
			return ddOurs
		default:
			return ddStale
		}
	}
	// Another drop-in that sets what ours would set is an administrator's.
	ents, _ := os.ReadDir(dir)
	key := "ExecStart="
	if strings.HasSuffix(name, ".path") {
		key = "PathExists="
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".conf") || e.Name() == dropInFile {
			continue
		}
		if data, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil && bytes.Contains(data, []byte(key)) {
			return ddForeign
		}
	}
	return ddAbsent
}

// dataDirPlan is what one role needs: for each unit the drop-in wanted (empty:
// none, the default directory is in use).
type dataDirPlan struct {
	dir    string
	valid  bool
	custom bool
	want   map[string]string
}

func planDataDir(o Options, hub bool) (dataDirPlan, error) {
	names, def, dir := dataDirHubUnits, defaultHubDataDir, hubDataDir(o)
	if !hub {
		names, def, dir = dataDirAgentUnits, defaultAgentDataDir, dataDirOf(o, false)
	}
	p := dataDirPlan{dir: dir, valid: validDataDir(dir), custom: dir != def, want: map[string]string{}}
	if !p.custom || !p.valid {
		return p, nil
	}
	for _, n := range names {
		w, err := dropInFor(o, n, def, dir)
		if err != nil {
			return p, err
		}
		p.want[n] = w
	}
	return p, nil
}

// dataDirItem is the Check item for one role, or false when there is nothing
// to say (the default directory, or the units follow). Not fixable by Repair:
// the request of a repair is left in the data directory, which is exactly what
// nothing watches yet; `regulus host-sync` as root is the way.
func dataDirItem(o Options, hub bool) (Item, bool) {
	id, name := SettingDataDir, "data_dir"
	if !hub {
		id, name = settingAgentDataDir, "agent data_dir"
	}
	p, err := planDataDir(o, hub)
	if err != nil || (!p.custom && !hasOurDropIns(o, hub)) {
		return Item{}, false
	}
	if p.custom && !p.valid {
		return Item{ID: id, Kind: KindSetting, Name: name, Status: StatusUnsafe}, true
	}
	if !p.custom {
		return Item{ID: id, Kind: KindSetting, Name: name, Status: StatusMissing}, true // a drop-in of ours left for another directory
	}
	for n, w := range p.want {
		if w == "" {
			continue
		}
		if s := dropInState(o, n, w); s == ddAbsent || s == ddStale {
			return Item{ID: id, Kind: KindSetting, Name: name, Status: StatusMissing}, true
		}
	}
	return Item{}, false
}

// hasOurDropIns says whether a drop-in this package wrote is on the machine,
// for the directory that went back to the default.
func hasOurDropIns(o Options, hub bool) bool {
	names := dataDirHubUnits
	if !hub {
		names = dataDirAgentUnits
	}
	for _, n := range names {
		if data, err := os.ReadFile(filepath.Join(o.WriteDir, n+".d", dropInFile)); err == nil && bytes.HasPrefix(data, []byte(dropInMark+"\n")) {
			return true
		}
	}
	return false
}

// syncDataDir makes the drop-ins match the configured data directory for one
// role: writes the ones that are missing or stale, removes ours when the
// directory is the default again, leaves an administrator's alone, and reloads
// systemd and restarts the path units that changed (a path unit watches the
// path it was started with).
func syncDataDir(ctx context.Context, o Options, sc scope, hub bool, note func(string, ...any), fail func(error)) {
	id := SettingDataDir
	names := dataDirHubUnits
	if !hub {
		id, names = settingAgentDataDir, dataDirAgentUnits
	}
	if !sc.has(id) {
		return
	}
	p, err := planDataDir(o, hub)
	if err != nil {
		fail(err)
		return
	}
	if p.custom && !p.valid {
		fail(fmt.Errorf("data_dir %q cannot be put in a systemd unit as it is (only letters, digits and . _ - / in an absolute path): the dashboard's installs will not work until it is changed, or the units are edited by hand (docs/updates.md)", p.dir))
		return
	}
	var restart []string
	changed := false
	for _, n := range names {
		file := filepath.Join(o.WriteDir, n+".d", dropInFile)
		want := p.want[n] // empty for the default directory
		switch s := dropInState(o, n, want); {
		case want == "" && s != ddOurs && s != ddStale:
			continue
		case want != "" && (s == ddOurs || s == ddForeign):
			continue
		case want == "": // the default again: our file goes
			if rerr := os.Remove(file); rerr != nil {
				fail(rerr)
				continue
			}
			_ = os.Remove(filepath.Dir(file)) // only if it is empty
			note("removed %s (data_dir is the default again)", file)
		default:
			if werr := writeFile(file, []byte(want), 0o644); werr != nil {
				fail(werr)
				continue
			}
			note("wrote %s for data_dir %s", file, p.dir)
		}
		changed = true
		if strings.HasSuffix(n, ".path") {
			restart = append(restart, n)
		}
	}
	if !changed {
		return
	}
	if rerr := o.Run(ctx, "systemctl", "daemon-reload"); rerr != nil {
		fail(rerr)
	}
	for _, n := range restart {
		// try-restart: a path unit an administrator disabled stays stopped.
		if rerr := o.Run(ctx, "systemctl", "try-restart", n); rerr != nil {
			fail(rerr)
		}
	}
}
