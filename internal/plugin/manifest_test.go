package plugin

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/CodexCircle/Regulus/internal/update"
)

const goodManifest = `
id: docker
version: 0.3.1
name: Docker
description: Containers of each server.
api: 1
requires: ">=0.3.0 <0.5.0"
components:
  hub:
    command: bin/docker-hub
    args: [--quiet]
  ui:
    module: ui/widgets.js
permissions:
  - id: docker.containers.read
    description: See the containers.
  - id: docker.containers.restart
    description: Restart a container.
`

func TestParseManifest(t *testing.T) {
	m, err := ParseManifest(strings.NewReader(goodManifest))
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "docker" || m.Version != "0.3.1" || m.API != 1 || m.Program(RoleHub).Command != "bin/docker-hub" ||
		m.Program(RoleHub).Args[0] != "--quiet" || m.Program(RoleAgent) != nil || m.Components.UI.Module != "ui/widgets.js" || len(m.Permissions) != 2 {
		t.Errorf("manifest = %+v", m)
	}
}

func TestManifestRefusals(t *testing.T) {
	for name, tc := range map[string]struct{ from, to, want string }{
		"unknown key":             {"api: 1", "api: 1\nautostart: true", "autostart"},
		"upper-case id":           {"id: docker", "id: Docker", "id"},
		"id with two hyphens":     {"id: docker", "id: dock--er", "id"},
		"version with a v":        {"version: 0.3.1", "version: v0.3.1", "version"},
		"version not semver":      {"version: 0.3.1", "version: three", "version"},
		"no name":                 {"name: Docker", "name: ' '", "name"},
		"no api":                  {"api: 1", "api: 0", "api"},
		"bad range":               {`requires: ">=0.3.0 <0.5.0"`, `requires: "0.3"`, "requires"},
		"absolute command":        {"command: bin/docker-hub", "command: /usr/bin/docker", "relative"},
		"command leaves the dir":  {"command: bin/docker-hub", "command: ../other/bin", "inside"},
		"unclean command":         {"command: bin/docker-hub", "command: bin/../bin/docker-agent", "clean"},
		"ui not js":               {"module: ui/widgets.js", "module: ui/widgets.html", ".js"},
		"permission of another":   {"id: docker.containers.read", "id: other.containers.read", "start with the plugin id"},
		"permission twice":        {"id: docker.containers.restart", "id: docker.containers.read", "twice"},
		"permission without text": {"description: Restart a container.", "description: ''", "description"},
		"unknown kind":            {"name: Docker", "name: Docker\nkind: plugin", "kind"},
		"unknown audience":        {"name: Docker", "name: Docker\naudience: root", "audience"},
		"provides no major":       {"name: Docker", "name: Docker\nprovides: [mail.send]", "provides"},
		"provides upper case":     {"name: Docker", "name: Docker\nprovides: [Mail.Send@1]", "provides"},
		"provides twice":          {"name: Docker", "name: Docker\nprovides: [mail.send@1, mail.send@1]", "twice"},
		"need no major":           {"name: Docker", "name: Docker\nneeds: [{capability: mail.send}]", "needs"},
		"need twice":              {"name: Docker", "name: Docker\nneeds: [{capability: mail.send@1}, {capability: mail.send@1}]\nprovides: [mail.other@1]", "twice"},
		"need without name":       {"name: Docker", "name: Docker\nneeds: [{optional: true}]", "needs"},
		"needs what it provides":  {"name: Docker", "name: Docker\nprovides: [mail.send@1]\nneeds: [{capability: mail.send@1}]", "its own need"},
	} {
		t.Run(name, func(t *testing.T) {
			src := strings.Replace(goodManifest, tc.from, tc.to, 1)
			if src == goodManifest {
				t.Fatal("the test did not change the manifest")
			}
			_, err := ParseManifest(strings.NewReader(src))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want one mentioning %q", err, tc.want)
			}
		})
	}
	if _, err := ParseManifest(strings.NewReader("id: x1\nversion: 0.1.0\nname: X\napi: 1\n")); err == nil || !strings.Contains(err.Error(), "components") {
		t.Errorf("no component: %v", err)
	}
	if _, err := ParseManifest(strings.NewReader("")); err == nil {
		t.Error("an empty manifest was accepted")
	}
	if _, err := ParseManifest(strings.NewReader(strings.Repeat("#", maxManifest+1))); err == nil {
		t.Error("a huge manifest was accepted")
	}
}

// A plugin says what it is for, who it is meant for, and what it offers and
// needs from other plugins (#464). Optional keys only: api stays 1.
func TestKindAudienceAndCapabilities(t *testing.T) {
	src := goodManifest + `kind: manager
audience: everyone
provides:
  - mail.send@1
  - hello.greet@2
needs:
  - capability: store.read@1
  - capability: sms.send@1
    optional: true
`
	m, err := ParseManifest(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	if m.Kind != KindManager || m.Audience != AudienceEveryone {
		t.Errorf("kind = %q, audience = %q", m.Kind, m.Audience)
	}
	if len(m.Provides) != 2 || m.Provides[0] != "mail.send@1" {
		t.Errorf("provides = %v", m.Provides)
	}
	if len(m.Needs) != 2 || m.Needs[0] != (Need{Capability: "store.read@1"}) || !m.Needs[1].Optional {
		t.Errorf("needs = %+v", m.Needs)
	}
	// A plugin that says nothing is an admin plugin of no particular kind, and
	// the keys are optional: the manifest of an older release still parses.
	base, err := ParseManifest(strings.NewReader(goodManifest))
	if err != nil || base.Kind != "" || base.Audience != "" || len(base.Provides) != 0 || len(base.Needs) != 0 {
		t.Errorf("base = %+v, %v", base, err)
	}
	for _, kind := range []string{KindManager, KindIntegration, KindFeature} {
		if _, err := ParseManifest(strings.NewReader(goodManifest + "kind: " + kind + "\naudience: admin\n")); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
}

func TestRange(t *testing.T) {
	r, err := ParseRange(">=0.3.0, <0.5.0")
	if err != nil {
		t.Fatal(err)
	}
	for v, want := range map[string]bool{"0.2.9": false, "0.3.0": true, "0.4.7": true, "0.5.0-alpha.1": false, "0.5.0": false} {
		if got := r.Contains(mustVersion(t, v)); got != want {
			t.Errorf("%s: %v, want %v", v, got, want)
		}
	}
	if r, _ := ParseRange(""); !r.Contains(mustVersion(t, "9.9.9")) {
		t.Error("an empty range must contain every version")
	}
	if r, _ := ParseRange("=0.3.0"); r.Contains(mustVersion(t, "0.3.1")) || !r.Contains(mustVersion(t, "0.3.0")) {
		t.Error("=")
	}
}

func TestCompatible(t *testing.T) {
	m, _ := ParseManifest(strings.NewReader(goodManifest))
	if err := m.Compatible("0.4.0"); err != nil {
		t.Errorf("0.4.0: %v", err)
	}
	if err := m.Compatible("0.5.0"); err == nil || !strings.Contains(err.Error(), "needs Regulus") {
		t.Errorf("0.5.0: %v", err)
	}
	if err := m.Compatible("dev"); err != nil {
		t.Errorf("a development build runs any plugin of its API: %v", err)
	}
	m.API = APIVersion + 1
	if err := m.Compatible("0.4.0"); err == nil || !strings.Contains(err.Error(), "plugin API") {
		t.Errorf("newer API: %v", err)
	}
}

func mustVersion(t *testing.T, s string) update.Version {
	t.Helper()
	v, err := update.ParseVersion(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestATestOnlyPluginMustSayItInItsName(t *testing.T) {
	const base = "id: broken\nversion: 0.1.0\nname: %s\napi: 1\ntest_only: true\ncomponents:\n  ui:\n    module: ui/x.js\n"
	ok, err := ParseManifest(strings.NewReader(fmt.Sprintf(base, "Broken (test only)")))
	if err != nil || !ok.TestOnly {
		t.Fatalf("a marked fixture: %v, %+v", err, ok)
	}
	if _, err := ParseManifest(strings.NewReader(fmt.Sprintf(base, "Broken"))); err == nil || !strings.Contains(err.Error(), "test only") {
		t.Errorf("a test_only plugin with an innocent name was accepted: %v", err)
	}
	// A normal plugin is not test_only.
	m, err := ParseManifest(strings.NewReader("id: disks\nversion: 0.1.0\nname: Disks\napi: 1\ncomponents:\n  ui:\n    module: ui/x.js\n"))
	if err != nil || m.TestOnly {
		t.Errorf("%v %+v", err, m)
	}
}

func TestDescriptionStringOrBilingualMap(t *testing.T) {
	y := `id: disks
version: 0.1.0
name: Disks
description:
  en: Physical disks
  it: Dischi fisici
api: 1
components:
  ui:
    module: ui/disks.js
permissions:
  - id: disks.read
    description:
      en: See disks
      it: Vedi i dischi
  - id: disks.other
    description: Other
`
	m, err := ParseManifest(strings.NewReader(y))
	if err != nil {
		t.Fatalf("ParseManifest: %v", err)
	}
	if m.Description.For("en") != "Physical disks" || m.Description.For("it") != "Dischi fisici" {
		t.Fatalf("description = %+v", m.Description)
	}
	if m.Permissions[0].Description.For("it") != "Vedi i dischi" || m.Permissions[1].Description.For("it") != "Other" {
		t.Fatalf("permissions = %+v", m.Permissions)
	}
	// Unknown language key is rejected.
	badLang := strings.Replace(y, "it: Dischi fisici", "fr: Disques", 1)
	if _, err := ParseManifest(strings.NewReader(badLang)); err == nil || !strings.Contains(err.Error(), "unknown language") {
		t.Errorf("unknown language accepted: %v", err)
	}
	// Missing English permission description is rejected.
	noEN := strings.Replace(y, "en: See disks\n", "", 1)
	if _, err := ParseManifest(strings.NewReader(noEN)); err == nil || !strings.Contains(err.Error(), "English description") {
		t.Errorf("missing English description accepted: %v", err)
	}
}

// agentManifest is a manifest of an older release: it declares an agent
// component, which nothing starts (ECO-2, #1060).
var agentManifest = strings.Replace(goodManifest, "components:\n", "components:\n  agent:\n    command: bin/docker-agent\n", 1)

// A NEW manifest that declares an agent component is refused with a clear
// error (ECO-2).
func TestNewManifestRefusesAnAgentComponent(t *testing.T) {
	_, err := ParseManifest(strings.NewReader(agentManifest))
	if !errors.Is(err, ErrAgentComponent) {
		t.Fatalf("err = %v, want ErrAgentComponent", err)
	}
	if !strings.Contains(err.Error(), "components.agent") || !strings.Contains(err.Error(), "hubs only") {
		t.Errorf("the error does not say what to do: %v", err)
	}
	// An agent component alone is refused for the agent, not for "no component".
	only := strings.Replace(agentManifest, "  hub:\n    command: bin/docker-hub\n    args: [--quiet]\n  ui:\n    module: ui/widgets.js\n", "", 1)
	if _, err := ParseManifest(strings.NewReader(only)); !errors.Is(err, ErrAgentComponent) {
		t.Errorf("agent only: err = %v", err)
	}
}

// A manifest that is already installed keeps loading, with a warning that the
// agent component is ignored (UPD-4).
func TestInstalledManifestToleratesAnAgentComponent(t *testing.T) {
	m, err := ParseInstalledManifest(strings.NewReader(agentManifest))
	if err != nil {
		t.Fatal(err)
	}
	w := m.Warnings()
	if len(w) != 1 || !strings.Contains(w[0], "components.agent is ignored") {
		t.Errorf("warnings = %v", w)
	}
	if good, _ := ParseManifest(strings.NewReader(goodManifest)); len(good.Warnings()) != 0 {
		t.Errorf("a manifest without an agent component has warnings: %v", good.Warnings())
	}
}
