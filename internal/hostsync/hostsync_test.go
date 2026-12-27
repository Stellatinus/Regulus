package hostsync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
)

var units = fstest.MapFS{
	"regulus-plugin-apply.path":    {Data: []byte("[Path]\n")},
	"regulus-plugin-apply.service": {Data: []byte("[Service]\n")},
	"regulus-plugin@.service":      {Data: []byte("[Service]\n")},
	"regulus-apt.path":             {Data: []byte("[Path]\n")},
	"regulus-apt.service":          {Data: []byte("[Service]\n")},
	"regulus-agent-apt.path":       {Data: []byte("[Path]\n")},
	"regulus-agent-apt.service":    {Data: []byte("[Service]\n")},
	"regulus-power.path":           {Data: []byte("[Path]\n")},
	"regulus-power.service":        {Data: []byte("[Service]\n")},
	"regulus-agent-power.path":     {Data: []byte("[Path]\n")},
	"regulus-agent-power.service":  {Data: []byte("[Service]\n")},
	"regulus-apps.path":            {Data: []byte("[Path]\n")},
	"regulus-apps.service":         {Data: []byte("[Service]\n")},
	"regulus-agent-apps.path":      {Data: []byte("[Path]\n")},
	"regulus-agent-apps.service":   {Data: []byte("[Service]\n")},
	"regulus-smart.path":           {Data: []byte("[Path]\n")},
	"regulus-smart.service":        {Data: []byte("[Service]\n")},
	"regulus-agent-smart.path":     {Data: []byte("[Path]\n")},
	"regulus-agent-smart.service":  {Data: []byte("[Service]\n")},
	"regulus-helper.socket":        {Data: []byte("[Socket]\n")},
	"regulus-helper.service":       {Data: []byte("[Service]\n")},
}

type rig struct {
	o       Options
	dir     string
	calls   []string
	enabled map[string]bool
}

// newRig is a hub that installs its updates (regulus-update.path enabled) and
// has nothing of the plugin store, as one updated from the first release.
func newRig(t *testing.T) *rig {
	t.Helper()
	dir := t.TempDir()
	r := &rig{dir: dir, enabled: map[string]bool{hubUpdateUnit: true}}
	r.o = Options{
		UnitDirs:   []string{filepath.Join(dir, "etc-systemd"), filepath.Join(dir, "usr-systemd")},
		WriteDir:   filepath.Join(dir, "etc-systemd"),
		PluginsDir: filepath.Join(dir, "lib", "plugins"),
		EnvFile:    filepath.Join(dir, "etc", "regulus.env"),
		ConfigFile: filepath.Join(dir, "etc", "config.yaml"),
		Units:      units,
		Run: func(_ context.Context, name string, args ...string) error {
			r.calls = append(r.calls, name+" "+strings.Join(args, " "))
			if len(args) >= 3 && args[0] == "is-enabled" {
				if r.enabled[args[2]] {
					return nil
				}
				return errors.New("disabled")
			}
			if len(args) >= 3 && args[0] == "enable" {
				r.enabled[args[2]] = true
			}
			return nil
		},
	}
	return r
}

func (r *rig) called(prefix string) bool {
	for _, c := range r.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

func TestAnOldInstallationGetsTheHelper(t *testing.T) {
	r := newRig(t)
	if err := os.MkdirAll(filepath.Dir(r.o.EnvFile), 0o755); err != nil {
		t.Fatal(err)
	}
	// An environment file without a newline at its end, as an editor may leave it.
	if err := os.WriteFile(r.o.EnvFile, []byte("REGULUS_UPDATES_APPLY=true"), 0o640); err != nil {
		t.Fatal(err)
	}
	changes, err := Sync(context.Background(), r.o)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range pluginUnits {
		if _, err := os.Stat(filepath.Join(r.o.WriteDir, name)); err != nil {
			t.Errorf("%s was not written: %v", name, err)
		}
	}
	if st, err := os.Stat(r.o.PluginsDir); err != nil || !st.IsDir() || st.Mode().Perm() != 0o755 {
		t.Errorf("the plugins directory: %v, %v", st, err)
	}
	env, _ := os.ReadFile(r.o.EnvFile)
	if string(env) != "REGULUS_UPDATES_APPLY=true\nREGULUS_PLUGINS_DIR="+r.o.PluginsDir+"\n" {
		t.Errorf("the environment file is %q", env)
	}
	if st, _ := os.Stat(r.o.EnvFile); st.Mode().Perm() != 0o640 {
		t.Errorf("the environment file's mode changed to %v", st.Mode().Perm())
	}
	for _, want := range []string{"systemctl daemon-reload", "systemctl enable --now regulus-helper.socket", "systemctl try-restart regulus.service"} {
		if !r.called(want) {
			t.Errorf("did not run %q (ran %v)", want, r.calls)
		}
	}
	// The system packages' helper (#451): its two units written, and enabled.
	for _, name := range aptHubUnits {
		if _, err := os.Stat(filepath.Join(r.o.WriteDir, name)); err != nil {
			t.Errorf("%s was not written: %v", name, err)
		}
	}
	if !r.called("systemctl enable --now regulus-apt.path") {
		t.Errorf("did not enable regulus-apt.path (ran %v)", r.calls)
	}
	// The power commands' helper (#705): its two units written, and enabled.
	for _, name := range powerHubUnits {
		if _, err := os.Stat(filepath.Join(r.o.WriteDir, name)); err != nil {
			t.Errorf("%s was not written: %v", name, err)
		}
	}
	if !r.called("systemctl enable --now regulus-power.path") {
		t.Errorf("did not enable regulus-power.path (ran %v)", r.calls)
	}
	// The apps' helper (#737): its two units written, and enabled.
	for _, name := range appsHubUnits {
		if _, err := os.Stat(filepath.Join(r.o.WriteDir, name)); err != nil {
			t.Errorf("%s was not written: %v", name, err)
		}
	}
	if !r.called("systemctl enable --now regulus-apps.path") {
		t.Errorf("did not enable regulus-apps.path (ran %v)", r.calls)
	}
	// The disk health helper (#149): its two units written and NOT enabled,
	// since reading S.M.A.R.T. is a grant the administrator gives.
	for _, name := range smartHubUnits {
		if _, err := os.Stat(filepath.Join(r.o.WriteDir, name)); err != nil {
			t.Errorf("%s was not written: %v", name, err)
		}
	}
	for _, c := range r.calls {
		if strings.Contains(c, "smart") {
			t.Errorf("the disk health helper must stay off, ran %q", c)
		}
	}
	if len(changes) != 19 { // regulus-plugin@.service (1), the two directories, plugins_dir, the restart, the apt units (2) and enabling them, the power units (2) and enabling them, the apps units (2) and enabling them, the disk health units (2), the unified root helper units (2) and enabling socket
		t.Errorf("changes = %v", changes)
	}
}

func TestSecondRunChangesNothing(t *testing.T) {
	r := newRig(t)
	if _, err := Sync(context.Background(), r.o); err != nil {
		t.Fatal(err)
	}
	r.calls = nil
	changes, err := Sync(context.Background(), r.o)
	if err != nil || len(changes) != 0 {
		t.Fatalf("second run: %v, %v", changes, err)
	}
	for _, c := range r.calls {
		if !strings.HasPrefix(c, "systemctl is-enabled") {
			t.Errorf("a second run ran %q", c)
		}
	}
}

func TestNeverOverridesWhatTheAdministratorChose(t *testing.T) {
	cases := map[string]func(*rig){
		"a line in the environment file, even an empty one": func(r *rig) {
			_ = os.MkdirAll(filepath.Dir(r.o.EnvFile), 0o755)
			_ = os.WriteFile(r.o.EnvFile, []byte("REGULUS_PLUGINS_DIR=\n"), 0o640)
		},
		"another directory in the environment file": func(r *rig) {
			_ = os.MkdirAll(filepath.Dir(r.o.EnvFile), 0o755)
			_ = os.WriteFile(r.o.EnvFile, []byte("export REGULUS_PLUGINS_DIR=/opt/plugins\n"), 0o640)
		},
		"the key in config.yaml": func(r *rig) {
			_ = os.MkdirAll(filepath.Dir(r.o.ConfigFile), 0o755)
			_ = os.WriteFile(r.o.ConfigFile, []byte("listen: 127.0.0.1:8080\nplugins_dir: /opt/plugins\n"), 0o640)
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			setup(r)
			before, _ := os.ReadFile(r.o.EnvFile)
			if _, err := Sync(context.Background(), r.o); err != nil {
				t.Fatal(err)
			}
			after, _ := os.ReadFile(r.o.EnvFile)
			if string(before) != string(after) {
				t.Errorf("the environment file changed: %q -> %q", before, after)
			}
			if r.called("systemctl try-restart") {
				t.Error("restarted the hub though no setting changed")
			}
		})
	}
}

func TestACommentedKeyIsNotAChoice(t *testing.T) {
	r := newRig(t)
	_ = os.MkdirAll(filepath.Dir(r.o.ConfigFile), 0o755)
	// The packaged config.yaml has the line commented out.
	_ = os.WriteFile(r.o.ConfigFile, []byte("# plugins_dir: /usr/local/lib/regulus/plugins\n"), 0o640)
	if _, err := Sync(context.Background(), r.o); err != nil {
		t.Fatal(err)
	}
	if env, _ := os.ReadFile(r.o.EnvFile); !strings.Contains(string(env), "REGULUS_PLUGINS_DIR=") {
		t.Errorf("plugins_dir was not set: %q", env)
	}
}

func TestAUnitFromThePackageIsNotCopied(t *testing.T) {
	r := newRig(t)
	pkg := r.o.UnitDirs[1]
	_ = os.MkdirAll(pkg, 0o755)
	all := append(append(append([]string{}, pluginUnits...), aptHubUnits...), powerHubUnits...)
	all = append(append(all, appsHubUnits...), smartHubUnits...)
	all = append(all, helperUnits...)
	for _, name := range all {
		_ = os.WriteFile(filepath.Join(pkg, name), []byte("from the package\n"), 0o644)
	}
	if _, err := Sync(context.Background(), r.o); err != nil {
		t.Fatal(err)
	}
	for _, name := range all {
		if _, err := os.Stat(filepath.Join(r.o.WriteDir, name)); err == nil {
			t.Errorf("%s was written next to the package's", name)
		}
	}
	if r.called("systemctl daemon-reload") {
		t.Error("reloaded systemd though no unit was written")
	}
}

func TestOnlyAHubThatInstallsItsUpdates(t *testing.T) {
	r := newRig(t)
	r.enabled[hubUpdateUnit] = false // an agent, or a hub whose updates are by hand
	changes, err := Sync(context.Background(), r.o)
	if err != nil || len(changes) != 0 {
		t.Fatalf("%v, %v", changes, err)
	}
	if _, err := os.Stat(r.o.PluginsDir); err == nil {
		t.Error("created the plugins directory on a machine that is not such a hub")
	}
	if len(r.calls) != 2 { // is the hub's update unit enabled, is the agent's
		t.Errorf("ran %v", r.calls)
	}
}

func TestAFailureDoesNotStopTheOtherSteps(t *testing.T) {
	r := newRig(t)
	good := r.o.Run
	r.o.Run = func(ctx context.Context, name string, args ...string) error {
		if len(args) > 0 && args[0] == "daemon-reload" {
			return errors.New("no bus")
		}
		return good(ctx, name, args...)
	}
	changes, err := Sync(context.Background(), r.o)
	if err == nil || !strings.Contains(err.Error(), "no bus") {
		t.Fatalf("the failure was not returned: %v", err)
	}
	if !r.called("systemctl enable --now regulus-helper.socket") || len(changes) == 0 {
		t.Errorf("the steps after the failure did not run: %v %v", changes, r.calls)
	}
}

// Run under the update helper's UMask=0077 (what really happens), a directory
// created with 0755 must still come out 0755: the hub's user reads it.
func TestTheDirectoriesAreReadableWhateverTheUmask(t *testing.T) {
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	r := newRig(t)
	if _, err := Sync(context.Background(), r.o); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{filepath.Dir(r.o.PluginsDir), r.o.PluginsDir} {
		if st, err := os.Stat(d); err != nil || st.Mode().Perm() != 0o755 {
			t.Errorf("%s: %v, %v", d, st, err)
		}
	}
}

// An installation updated by a version that had the bug has both directories
// at 0700: the next sync repairs them, adds nothing else, removes nothing, and
// a second run changes nothing.
func TestAnInstallationWithUnreadableDirectoriesIsRepaired(t *testing.T) {
	r := newRig(t)
	parent := filepath.Dir(r.o.PluginsDir)
	for _, d := range []string{parent, r.o.PluginsDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(r.o.PluginsDir, 0o750); err != nil { // group read kept, others added
		t.Fatal(err)
	}
	if _, err := Sync(context.Background(), r.o); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(parent); st.Mode().Perm() != 0o755 {
		t.Errorf("parent mode %o", st.Mode().Perm())
	}
	if st, _ := os.Stat(r.o.PluginsDir); st.Mode().Perm() != 0o755 {
		t.Errorf("plugins mode %o", st.Mode().Perm())
	}
	changes, err := Sync(context.Background(), r.o)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range changes {
		if strings.Contains(c, "readable") {
			t.Errorf("a second run changed modes again: %q", c)
		}
	}
}

// An agent that installs its updates (regulus-agent-update.path enabled) and was
// updated from the dashboard has no unit for the system packages' helper: the
// sync writes the agent's two, not the hub's, and enables the path unit (#451).
func TestAnAgentGetsTheAptHelper(t *testing.T) {
	r := newRig(t)
	r.enabled[hubUpdateUnit] = false
	r.enabled[agentUpdateUnit] = true
	changes, err := Sync(context.Background(), r.o)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range aptAgentUnits {
		if _, err := os.Stat(filepath.Join(r.o.WriteDir, name)); err != nil {
			t.Errorf("%s was not written: %v", name, err)
		}
	}
	for _, name := range aptHubUnits {
		if _, err := os.Stat(filepath.Join(r.o.WriteDir, name)); err == nil {
			t.Errorf("%s (the hub's) was written on an agent", name)
		}
	}
	if !r.called("systemctl enable --now regulus-agent-apt.path") || !r.called("systemctl daemon-reload") {
		t.Errorf("ran %v", r.calls)
	}
	for _, name := range powerAgentUnits {
		if _, err := os.Stat(filepath.Join(r.o.WriteDir, name)); err != nil {
			t.Errorf("%s was not written: %v", name, err)
		}
	}
	for _, name := range powerHubUnits {
		if _, err := os.Stat(filepath.Join(r.o.WriteDir, name)); err == nil {
			t.Errorf("%s (the hub's) was written on an agent", name)
		}
	}
	if !r.called("systemctl enable --now regulus-agent-power.path") {
		t.Errorf("ran %v", r.calls)
	}
	// The apps' helper: the agent's own pair, never the hub's.
	for _, name := range appsAgentUnits {
		if _, err := os.Stat(filepath.Join(r.o.WriteDir, name)); err != nil {
			t.Errorf("%s was not written: %v", name, err)
		}
	}
	for _, name := range appsHubUnits {
		if _, err := os.Stat(filepath.Join(r.o.WriteDir, name)); err == nil {
			t.Errorf("%s was written on an agent", name)
		}
	}
	if !r.called("systemctl enable --now regulus-agent-apps.path") {
		t.Errorf("ran %v", r.calls)
	}
	for _, name := range smartAgentUnits {
		if _, err := os.Stat(filepath.Join(r.o.WriteDir, name)); err != nil {
			t.Errorf("%s was not written: %v", name, err)
		}
	}
	if r.called("systemctl enable --now regulus-agent-smart.path") {
		t.Error("the disk health helper must stay off until the administrator turns it on")
	}
	if len(changes) != 14 { // two units and enabling the path, for the apt, the power and the apps helper; two units, off, for disk health; two units and enabling socket for unified root helper
		t.Errorf("changes = %v", changes)
	}
	// Nothing of the hub's: no plugins directory, no setting, no restart.
	if _, err := os.Stat(r.o.PluginsDir); err == nil {
		t.Error("created the plugins directory on an agent")
	}
	if r.called("systemctl try-restart") {
		t.Error("restarted a service on an agent")
	}
}

// The helper of an installation that already has its units is not touched, and
// an administrator who disabled it keeps it disabled; a second run is silent.
func TestAptHelperRespectsTheAdministratorAndIsIdempotent(t *testing.T) {
	r := newRig(t)
	if _, err := Sync(context.Background(), r.o); err != nil {
		t.Fatal(err)
	}
	r.enabled["regulus-apt.path"] = false // the administrator turned it off
	r.calls = nil
	changes, err := Sync(context.Background(), r.o)
	if err != nil || len(changes) != 0 {
		t.Fatalf("second run: %v, %v", changes, err)
	}
	if r.called("systemctl enable") {
		t.Errorf("enabled again what an administrator disabled: %v", r.calls)
	}
}

func TestSyncNodeState(t *testing.T) {
	r := newRig(t)
	dataDir := filepath.Join(r.dir, "data")
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		t.Fatal(err)
	}
	r.o.HubDataDir = dataDir
	// Populate the default units referenced by syncDataDir so Sync completes.
	m := fstest.MapFS{}
	for k, v := range units {
		m[k] = v
	}
	m["regulus-update.path"] = &fstest.MapFile{Data: []byte("[Path]\nPathExists=/var/lib/regulus/update/request.json\n")}
	m["regulus-update.service"] = &fstest.MapFile{Data: []byte("[Service]\nExecStart=/usr/bin/regulus --data-dir=/var/lib/regulus\n")}
	r.o.Units = m

	changes, err := Sync(context.Background(), r.o)
	if err != nil {
		t.Fatal(err)
	}
	wantPath := filepath.Join(dataDir, "node-state.json")
	if _, err := os.Stat(wantPath); err != nil {
		t.Fatalf("node-state.json was not created: %v (changes=%v)", err, changes)
	}
	// Second run is silent and preserves whatever content the node stored.
	custom := []byte(`{"schema_version":1,"role":"hub","term":9}` + "\n")
	if err := os.WriteFile(wantPath, custom, 0o640); err != nil {
		t.Fatal(err)
	}
	changes, err = Sync(context.Background(), r.o)
	if err != nil || len(changes) != 0 {
		t.Fatalf("second run: changes=%v err=%v", changes, err)
	}
	got, err := os.ReadFile(wantPath)
	if err != nil || string(got) != string(custom) {
		t.Fatalf("existing node-state.json was modified: %q (err=%v)", got, err)
	}
}

func TestHostSyncInstallsHelperSocketAndRetiresLegacyPluginApply(t *testing.T) {
	r := newRig(t)
	r.enabled["regulus-plugin-apply.path"] = true
	r.o.Run = func(_ context.Context, name string, args ...string) error {
		r.calls = append(r.calls, name+" "+strings.Join(args, " "))
		if len(args) >= 3 && args[0] == "is-enabled" {
			if r.enabled[args[2]] {
				return nil
			}
			return errors.New("disabled")
		}
		if len(args) >= 3 && args[0] == "enable" {
			r.enabled[args[2]] = true
		}
		if len(args) >= 3 && args[0] == "disable" {
			r.enabled[args[2]] = false
		}
		return nil
	}

	changes, err := Sync(context.Background(), r.o)
	if err != nil {
		t.Fatalf("Sync: %v (changes=%v)", err, changes)
	}
	for _, name := range helperUnits {
		if _, err := os.Stat(filepath.Join(r.o.WriteDir, name)); err != nil {
			t.Errorf("%s was not written: %v", name, err)
		}
	}
	if !r.enabled["regulus-helper.socket"] {
		t.Errorf("regulus-helper.socket was not enabled (calls=%v)", r.calls)
	}
	if r.enabled["regulus-plugin-apply.path"] {
		t.Errorf("legacy regulus-plugin-apply.path was not disabled (calls=%v)", r.calls)
	}
}
