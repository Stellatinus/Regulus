package hostsync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CodexCircle/Regulus/packaging"
)

// A data_dir other than /var/lib/regulus (#378): the units of the helpers are
// made to follow it, from an installation that has the default ones, without
// touching the package's units or an administrator's drop-ins.

// dataDirRig is newRig with the real embedded units and a configured data_dir.
func dataDirRig(t *testing.T, dataDir string) *rig {
	t.Helper()
	r := newRig(t)
	r.o.Units = packaging.Units
	r.o.AgentEnvFile = filepath.Join(r.dir, "etc", "agent.env")
	r.o.AgentConfigFile = filepath.Join(r.dir, "etc", "agent.yaml")
	if err := os.MkdirAll(filepath.Join(r.dir, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if dataDir != "" {
		write(t, r.o.ConfigFile, "listen: 127.0.0.1:8080\ndata_dir: "+dataDir+"\n")
	}
	return r
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) dropIn(t *testing.T, unit string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(r.o.WriteDir, unit+".d", dropInFile))
	if err != nil {
		return ""
	}
	return string(b)
}

func dataDirItems(items []Item) []Item {
	var out []Item
	for _, it := range items {
		if it.ID == SettingDataDir || it.ID == settingAgentDataDir {
			out = append(out, it)
		}
	}
	return out
}

func TestACustomDataDirMakesTheUnitsFollowIt(t *testing.T) {
	r := dataDirRig(t, "/srv/regulus")
	// Before: the page is told, and the repair button cannot do it (its own
	// request would be left where nothing watches).
	items := dataDirItems(Check(context.Background(), r.o))
	if len(items) != 1 || items[0].Status != StatusMissing || items[0].Fixable || items[0].Name != "data_dir" {
		t.Fatalf("before: items = %+v", items)
	}
	if _, err := Repair(context.Background(), r.o, []string{SettingDataDir}); !errors.Is(err, ErrNotRepairable) {
		t.Errorf("repair of the data_dir item: %v", err)
	}

	changes, err := Sync(context.Background(), r.o)
	if err != nil {
		t.Fatal(err)
	}

	path := r.dropIn(t, "regulus-update.path")
	if !strings.HasPrefix(path, dropInMark+"\n") || !strings.Contains(path, "[Path]\nPathExists=\nPathExists=/srv/regulus/update-apply/request.json\n") {
		t.Errorf("regulus-update.path drop-in:\n%s", path)
	}
	svc := r.dropIn(t, "regulus-update.service")
	for _, want := range []string{
		"[Service]\nExecStart=\nExecStart=/usr/bin/regulus update-apply --data-dir /srv/regulus --state-dir /var/lib/regulus-update --unit regulus.service\n",
		"ReadWritePaths=-/srv/regulus\n",
	} {
		if !strings.Contains(svc, want) {
			t.Errorf("regulus-update.service drop-in lacks %q:\n%s", want, svc)
		}
	}
	// The directory of the update helper's own state is not the data directory.
	if strings.Contains(svc, "--state-dir /srv") || strings.Contains(svc, "regulus-update/") {
		t.Errorf("the state directory was changed:\n%s", svc)
	}
	// Every helper of a hub follows, the apps helper keeps its own directory.
	apps := r.dropIn(t, "regulus-apps.service")
	if !strings.Contains(apps, "--data-dir /srv/regulus --state-dir /var/lib/regulus-update --apps-dir /var/lib/regulus-apps") {
		t.Errorf("regulus-apps.service drop-in:\n%s", apps)
	}
	plugin := r.dropIn(t, "regulus-plugin-apply.service")
	if !strings.Contains(plugin, "--data-dir /srv/regulus ") || !strings.Contains(plugin, "\nReadWritePaths=/srv/regulus\n") {
		t.Errorf("regulus-plugin-apply.service drop-in:\n%s", plugin)
	}
	for _, u := range dataDirHubUnits {
		if r.dropIn(t, u) == "" {
			t.Errorf("no drop-in for %s", u)
		}
	}
	// The package's own units were not written or changed.
	if _, err := os.Stat(filepath.Join(r.o.WriteDir, "regulus-update.path")); err == nil {
		t.Error("regulus-update.path was written")
	}
	if !r.called("systemctl daemon-reload") || !r.called("systemctl try-restart regulus-update.path") || !r.called("systemctl try-restart regulus-apps.path") {
		t.Errorf("systemd was not told (ran %v)", r.calls)
	}
	if !containsPrefix(changes, "wrote ") {
		t.Errorf("changes = %v", changes)
	}
	if got := dataDirItems(Check(context.Background(), r.o)); len(got) != 0 {
		t.Errorf("after: items = %+v", got)
	}

	// Idempotent: a second run changes nothing and restarts nothing.
	r.calls = nil
	again, err := Sync(context.Background(), r.o)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range again {
		if strings.Contains(c, "data_dir") {
			t.Errorf("a second run changed %q", c)
		}
	}
	if r.called("systemctl try-restart regulus-update.path") {
		t.Errorf("a second run restarted the path unit (ran %v)", r.calls)
	}
}

func containsPrefix(lines []string, p string) bool {
	for _, l := range lines {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	return false
}

func TestTheDefaultDataDirWritesNothing(t *testing.T) {
	for _, dir := range []string{"", "/var/lib/regulus", "/var/lib/regulus/"} {
		r := dataDirRig(t, dir)
		if _, err := Sync(context.Background(), r.o); err != nil {
			t.Fatal(err)
		}
		if got := r.dropIn(t, "regulus-update.path"); got != "" {
			t.Errorf("data_dir %q: a drop-in was written:\n%s", dir, got)
		}
		if got := dataDirItems(Check(context.Background(), r.o)); len(got) != 0 {
			t.Errorf("data_dir %q: items = %+v", dir, got)
		}
	}
}

func TestTheEnvironmentFileOverridesTheConfigurationFile(t *testing.T) {
	r := dataDirRig(t, "/srv/from-config")
	write(t, r.o.EnvFile, "REGULUS_UPDATES_APPLY=true\nREGULUS_DATA_DIR=\"/srv/from-env\"\n")
	if _, err := Sync(context.Background(), r.o); err != nil {
		t.Fatal(err)
	}
	if got := r.dropIn(t, "regulus-update.path"); !strings.Contains(got, "/srv/from-env/update-apply/request.json") {
		t.Errorf("drop-in:\n%s", got)
	}
}

// The directory the running hub says it uses wins over the files, for the page.
func TestTheHubSaysWhichDataDirItUses(t *testing.T) {
	r := dataDirRig(t, "")
	r.o.HubDataDir = "/srv/live"
	items := dataDirItems(Check(context.Background(), r.o))
	if len(items) != 1 || items[0].Status != StatusMissing {
		t.Fatalf("items = %+v", items)
	}
}

func TestAnAdministratorsDropInIsNeverOverridden(t *testing.T) {
	r := dataDirRig(t, "/srv/regulus")
	// The workaround the documentation used to describe: systemctl edit.
	mine := filepath.Join(r.o.WriteDir, "regulus-update.path.d", "override.conf")
	write(t, mine, "[Path]\nPathExists=\nPathExists=/srv/regulus/update-apply/request.json\n")
	// A file of our name that is not ours.
	theirs := filepath.Join(r.o.WriteDir, "regulus-apt.service.d", dropInFile)
	write(t, theirs, "[Service]\nExecStart=\nExecStart=/bin/true\n")

	if _, err := Sync(context.Background(), r.o); err != nil {
		t.Fatal(err)
	}
	if got := r.dropIn(t, "regulus-update.path"); got != "" {
		t.Errorf("a drop-in was added next to the administrator's:\n%s", got)
	}
	if b, _ := os.ReadFile(theirs); string(b) != "[Service]\nExecStart=\nExecStart=/bin/true\n" {
		t.Errorf("a file that is not ours was rewritten: %q", b)
	}
	// The other units still follow.
	if r.dropIn(t, "regulus-update.service") == "" {
		t.Error("regulus-update.service has no drop-in")
	}
	// And the page does not report the administrator's units as missing.
	if got := dataDirItems(Check(context.Background(), r.o)); len(got) != 0 {
		t.Errorf("items = %+v", got)
	}
}

func TestAStaleDropInIsRewrittenAndTheDefaultRemovesIt(t *testing.T) {
	r := dataDirRig(t, "/srv/one")
	if _, err := Sync(context.Background(), r.o); err != nil {
		t.Fatal(err)
	}
	write(t, r.o.ConfigFile, "data_dir: /srv/two\n")
	if got := dataDirItems(Check(context.Background(), r.o)); len(got) != 1 {
		t.Fatalf("a changed data_dir is not reported: %+v", got)
	}
	if _, err := Sync(context.Background(), r.o); err != nil {
		t.Fatal(err)
	}
	if got := r.dropIn(t, "regulus-update.path"); !strings.Contains(got, "/srv/two/update-apply") || strings.Contains(got, "/srv/one") {
		t.Errorf("not rewritten:\n%s", got)
	}
	// Back to the default: ours go, an administrator's stay.
	keep := filepath.Join(r.o.WriteDir, "regulus-update.service.d", "99-mine.conf")
	write(t, keep, "[Service]\nNice=5\n")
	write(t, r.o.ConfigFile, "data_dir: /var/lib/regulus\n")
	if _, err := Sync(context.Background(), r.o); err != nil {
		t.Fatal(err)
	}
	for _, u := range dataDirHubUnits {
		if got := r.dropIn(t, u); got != "" {
			t.Errorf("%s still has our drop-in:\n%s", u, got)
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("an administrator's drop-in was removed: %v", err)
	}
	if got := dataDirItems(Check(context.Background(), r.o)); len(got) != 0 {
		t.Errorf("items = %+v", got)
	}
}

// A directory that cannot be copied into a unit file is not guessed at: the
// page says it cannot, and nothing is written.
func TestAnUnsafeDataDirIsRefused(t *testing.T) {
	for _, dir := range []string{"/srv/my data", "relative/dir", "/srv/50%", "/srv/$x", "/srv/\"q\""} {
		r := dataDirRig(t, "")
		write(t, r.o.ConfigFile, "data_dir: '"+strings.ReplaceAll(dir, "'", "")+"'\n")
		items := dataDirItems(Check(context.Background(), r.o))
		if len(items) != 1 || items[0].Status != StatusUnsafe || items[0].Fixable {
			t.Errorf("data_dir %q: items = %+v", dir, items)
		}
		_, err := Sync(context.Background(), r.o)
		if err == nil || !strings.Contains(err.Error(), "cannot be put in a systemd unit") {
			t.Errorf("data_dir %q: error = %v", dir, err)
		}
		if got := r.dropIn(t, "regulus-update.path"); got != "" {
			t.Errorf("data_dir %q: a drop-in was written:\n%s", dir, got)
		}
	}
}

func TestAnAgentFollowsItsOwnDataDir(t *testing.T) {
	r := dataDirRig(t, "")
	r.enabled = map[string]bool{agentUpdateUnit: true}
	write(t, r.o.AgentConfigFile, "hub: hub.example:8443\ndata_dir: /srv/agent\n")
	items := dataDirItems(Check(context.Background(), r.o))
	if len(items) != 1 || items[0].ID != settingAgentDataDir || items[0].Status != StatusMissing {
		t.Fatalf("items = %+v", items)
	}
	if _, err := Sync(context.Background(), r.o); err != nil {
		t.Fatal(err)
	}
	if got := r.dropIn(t, "regulus-agent-update.path"); !strings.Contains(got, "PathExists=/srv/agent/update-apply/request.json") {
		t.Errorf("agent path drop-in:\n%s", got)
	}
	svc := r.dropIn(t, "regulus-agent-update.service")
	if !strings.Contains(svc, "update-apply --agent --data-dir /srv/agent --state-dir /var/lib/regulus-update --unit regulus-agent.service") || !strings.Contains(svc, "ReadWritePaths=-/srv/agent") {
		t.Errorf("agent service drop-in:\n%s", svc)
	}
	// The hub's units are not touched on a machine that runs only the agent.
	if r.dropIn(t, "regulus-update.path") != "" {
		t.Error("a hub unit was written on an agent")
	}
}
