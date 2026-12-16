package plugin

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const checkManifest = `id: hello
version: 0.1.0
name: Hello
api: 1
requires: ">=0.3.0 <0.5.0"
components:
  hub:
    command: bin/hello
  ui:
    module: ui/widgets.js
`

// checkDir writes a plugin directory with a built program and a ui module.
func checkDir(t *testing.T, manifest string) string {
	t.Helper()
	dir := t.TempDir()
	for name, mode := range map[string]os.FileMode{"plugin.yaml": 0o644, "bin/hello": 0o755, "ui/widgets.js": 0o644} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		content := "x"
		if name == "plugin.yaml" {
			content = manifest
		}
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCheckAcceptsAGoodPlugin(t *testing.T) {
	dir := checkDir(t, checkManifest)
	m, err := Check(dir, CheckOptions{CoreVersion: "0.4.0", RequireBuilt: true})
	if err != nil || m.ID != "hello" {
		t.Fatalf("m=%+v err=%v", m, err)
	}
}

// A source tree has no built programs: that is fine unless asked for.
func TestCheckAcceptsAnUnbuiltTreeUnlessBuiltIsRequired(t *testing.T) {
	dir := checkDir(t, checkManifest)
	if err := os.Remove(filepath.Join(dir, "bin/hello")); err != nil {
		t.Fatal(err)
	}
	if _, err := Check(dir, CheckOptions{}); err != nil {
		t.Fatalf("unbuilt: %v", err)
	}
	_, err := Check(dir, CheckOptions{RequireBuilt: true})
	var ce *CheckError
	if !errors.As(err, &ce) || ce.Key != "components.hub.command" {
		t.Fatalf("err = %v", err)
	}
}

func TestCheckRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		manifest, core string
		change         func(t *testing.T, dir string)
		key, want      string
	}{
		"manifest rule of the parser": {manifest: strings.Replace(checkManifest, "id: hello", "id: Hello", 1), want: "id"},
		"unknown key":                 {manifest: checkManifest + "autostart: true\n", want: "autostart"},
		"api not spoken":              {manifest: strings.Replace(checkManifest, "api: 1", "api: 9", 1), key: "api", want: "plugin API 9"},
		"requires excludes the core":  {manifest: checkManifest, core: "0.5.0", key: "requires", want: "needs Regulus"},
		"command not executable": {manifest: checkManifest, key: "components.hub.command", want: "not an executable",
			change: func(t *testing.T, dir string) {
				if err := os.Chmod(filepath.Join(dir, "bin/hello"), 0o644); err != nil {
					t.Fatal(err)
				}
			}},
		"command leads outside": {manifest: checkManifest, key: "components.hub.command", want: "outside",
			change: func(t *testing.T, dir string) {
				outside := filepath.Join(t.TempDir(), "evil")
				if err := os.WriteFile(outside, []byte("x"), 0o755); err != nil {
					t.Fatal(err)
				}
				p := filepath.Join(dir, "bin/hello")
				_ = os.Remove(p)
				if err := os.Symlink(outside, p); err != nil {
					t.Fatal(err)
				}
			}},
		"ui module missing": {manifest: checkManifest, key: "components.ui.module", want: "does not exist",
			change: func(t *testing.T, dir string) {
				if err := os.Remove(filepath.Join(dir, "ui/widgets.js")); err != nil {
					t.Fatal(err)
				}
			}},
		"ui module outside": {manifest: checkManifest, key: "components.ui.module", want: "not inside",
			change: func(t *testing.T, dir string) {
				outside := filepath.Join(t.TempDir(), "w.js")
				if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
				p := filepath.Join(dir, "ui/widgets.js")
				_ = os.Remove(p)
				if err := os.Symlink(outside, p); err != nil {
					t.Fatal(err)
				}
			}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := checkDir(t, tc.manifest)
			if tc.change != nil {
				tc.change(t, dir)
			}
			core := tc.core
			if core == "" {
				core = "0.4.0"
			}
			_, err := Check(dir, CheckOptions{CoreVersion: core})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want one mentioning %q", err, tc.want)
			}
			var ce *CheckError
			if !errors.As(err, &ce) || ce.Key != tc.key {
				t.Errorf("key = %+v, want %q", ce, tc.key)
			}
			if tc.key != "" && !strings.HasPrefix(err.Error(), tc.key+":") {
				t.Errorf("the message %q does not start with its key", err)
			}
		})
	}
}

func TestCheckNoManifest(t *testing.T) {
	if _, err := Check(t.TempDir(), CheckOptions{}); err == nil {
		t.Fatal("a directory with no plugin.yaml was accepted")
	}
}

// The example plugin of this repository must pass its own check.
func TestCheckAcceptsTheExamplePlugin(t *testing.T) {
	if _, err := Check("../../plugins/example-hello", CheckOptions{CoreVersion: "0.4.0"}); err != nil {
		t.Fatal(err)
	}
}

// plugin check is about a new manifest: an agent component is refused, with
// the key.
func TestCheckRefusesAnAgentComponent(t *testing.T) {
	dir := checkDir(t, strings.Replace(checkManifest, "components:\n", "components:\n  agent:\n    command: bin/hello\n", 1))
	_, err := Check(dir, CheckOptions{CoreVersion: "0.4.0"})
	var ce *CheckError
	if !errors.As(err, &ce) || ce.Key != "components.agent" || !errors.Is(err, ErrAgentComponent) {
		t.Fatalf("err = %v", err)
	}
}
