package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePlugin(t *testing.T, manifest string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

const cmdManifest = "id: hello\nversion: 0.1.0\nname: Hello\napi: 1\nrequires: \">=0.3.0 <0.5.0\"\ncomponents:\n  hub:\n    command: bin/hello\n"

func TestPluginCheckAcceptsAndRefuses(t *testing.T) {
	good := writePlugin(t, cmdManifest)
	var out, errb bytes.Buffer
	if code := pluginCheckCmd([]string{"--regulus", "0.4.0", good}, "dev", &out, &errb); code != 0 || !strings.Contains(out.String(), "ok:") {
		t.Fatalf("good: code=%d out=%q err=%q", code, out.String(), errb.String())
	}

	bad := writePlugin(t, cmdManifest+"autostart: true\n")
	out.Reset()
	errb.Reset()
	if code := pluginCheckCmd([]string{bad}, "dev", &out, &errb); code != 1 || !strings.Contains(errb.String(), "autostart") || out.Len() != 0 {
		t.Fatalf("bad: code=%d out=%q err=%q", code, out.String(), errb.String())
	}
}

func TestPluginCheckJSON(t *testing.T) {
	dir := writePlugin(t, cmdManifest)
	var out, errb bytes.Buffer
	if code := pluginCheckCmd([]string{"--json", "--regulus", "0.5.0", dir}, "dev", &out, &errb); code != 1 {
		t.Fatalf("code = %d", code)
	}
	var res pluginCheckResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.OK || res.Key != "requires" || res.ID != "hello" || !strings.Contains(res.Error, "needs Regulus") || errb.Len() != 0 {
		t.Fatalf("res = %+v, stderr %q", res, errb.String())
	}
	out.Reset()
	if code := pluginCheckCmd([]string{"--json", "--regulus", "0.4.0", dir}, "dev", &out, &errb); code != 0 {
		t.Fatalf("code = %d", code)
	}
	res = pluginCheckResult{}
	if err := json.Unmarshal(out.Bytes(), &res); err != nil || !res.OK || res.Key != "" {
		t.Fatalf("res = %+v err=%v", res, err)
	}
}

func TestPluginCheckUsesTheBuildVersionAndBuiltFlag(t *testing.T) {
	dir := writePlugin(t, cmdManifest)
	var out, errb bytes.Buffer
	// The binary's own version is the default: a release outside the range is refused.
	if code := pluginCheckCmd([]string{dir}, "0.6.0", &out, &errb); code != 1 {
		t.Errorf("0.6.0: code = %d", code)
	}
	// --built needs the program.
	out.Reset()
	errb.Reset()
	if code := pluginCheckCmd([]string{"--built", dir}, "dev", &out, &errb); code != 1 || !strings.Contains(errb.String(), "components.hub.command") {
		t.Errorf("--built: code=%d err=%q", code, errb.String())
	}
}

func TestPluginCheckUsage(t *testing.T) {
	var out, errb bytes.Buffer
	if code := pluginCheckCmd(nil, "dev", &out, &errb); code != 2 {
		t.Errorf("no directory: code = %d", code)
	}
	if code := pluginCheckCmd([]string{"--nope"}, "dev", &out, &errb); code != 2 {
		t.Errorf("bad flag: code = %d", code)
	}
}
