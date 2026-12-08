package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeApp(t *testing.T, manifest string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func ntfyManifest(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "internal", "apps", "testdata", "ntfy-app.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAppCheckAcceptsAnOfficialManifest(t *testing.T) {
	dir := writeApp(t, ntfyManifest(t))
	var out, errb bytes.Buffer
	if code := appCheckCmd([]string{dir}, &out, &errb); code != 0 || !strings.Contains(out.String(), "ok:") {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errb.String())
	}
}

func TestAppCheckRefusesWithTheCode(t *testing.T) {
	dir := writeApp(t, strings.Replace(ntfyManifest(t), "    command: [\"serve\"]\n", "    command: [\"serve\"]\n    privileged: true\n", 1))
	var out, errb bytes.Buffer
	if code := appCheckCmd([]string{dir}, &out, &errb); code != 1 || !strings.Contains(errb.String(), "[refused_key]") || out.Len() != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errb.String())
	}
}

func TestAppCheckJSONAndFile(t *testing.T) {
	dir := writeApp(t, ntfyManifest(t))
	var out, errb bytes.Buffer
	if code := appCheckCmd([]string{"--json", filepath.Join(dir, "app.yaml")}, &out, &errb); code != 0 {
		t.Fatalf("code=%d err=%q", code, errb.String())
	}
	var res appCheckResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.ID != "ntfy" || res.Findings == nil {
		t.Fatalf("result: %+v", res)
	}
}

func TestAppCheckUsageAndMissingFile(t *testing.T) {
	var out, errb bytes.Buffer
	if code := appCheckCmd(nil, &out, &errb); code != 2 {
		t.Fatalf("no argument: code=%d", code)
	}
	if code := appCheckCmd([]string{t.TempDir()}, &out, &errb); code != 1 {
		t.Fatalf("no app.yaml: code=%d", code)
	}
}
