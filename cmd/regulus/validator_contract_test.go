package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/CodexCircle/Regulus/internal/apps"
	"github.com/CodexCircle/Regulus/internal/automation"
)

// TestSingleValidatorAndComposeReaderContract verifies ECO-1 and ARCH-6 (#1056):
// the CLI commands `regulus app check`, `regulus app map`, and
// `regulus automation check` invoke the exact same core validators and Compose
// reader used by the hub.
func TestSingleValidatorAndComposeReaderContract(t *testing.T) {
	dir := t.TempDir()

	// 1. App manifest validator: regulus app check --json == apps.Parse.
	appYAML := `
x-regulus:
  id: demo
  version: 0.1.0
  regulus: ">=0.4.0"
  title:
    en: Demo
    it: Demo
  description:
    en: Demo app
    it: App demo
services:
  app:
    image: ghcr.io/example/demo@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
    ports:
      - "127.0.0.1:8080:8080"
`
	appFile := filepath.Join(dir, "app.yaml")
	if err := os.WriteFile(appFile, []byte(appYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	if code := appCheckCmd([]string{"--json", appFile}, &out, &errBuf); code != 0 {
		t.Fatalf("app check failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	var appRes appCheckResult
	if err := json.Unmarshal(out.Bytes(), &appRes); err != nil {
		t.Fatal(err)
	}
	directApp := apps.Parse([]byte(appYAML), apps.Official, "app.yaml")
	if appRes.OK != directApp.OK() || len(appRes.Findings) != len(directApp.Findings) {
		t.Fatalf("CLI app check diverged from apps.Parse: cli=%+v core=%+v", appRes, directApp)
	}

	// 2. Single Compose reader: regulus app map == apps.Analyze (#820).
	composeYAML := `
services:
  web:
    image: nginx:1.27
    ports:
      - "8080:80"
    volumes:
      - ./data:/var/lib/data
`
	composeFile := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(composeFile, []byte(composeYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := appMapCmd([]string{composeFile}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("app map failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	var mapRes appMapResult
	if err := json.Unmarshal(out.Bytes(), &mapRes); err != nil {
		t.Fatal(err)
	}
	directAnalysis, err := apps.Analyze(apps.Input{Compose: composeYAML})
	if err != nil {
		t.Fatal(err)
	}
	if len(mapRes.Components) != len(directAnalysis.Components) || len(mapRes.Fields) != len(directAnalysis.Fields) {
		t.Fatalf("CLI app map diverged from apps.Analyze: cli=%d/%d core=%d/%d",
			len(mapRes.Components), len(mapRes.Fields),
			len(directAnalysis.Components), len(directAnalysis.Fields))
	}

	// 3. Automation manifest validator: regulus automation check --json == automation.Parse + Validate.
	autoYAML := `
version: 1
id: daily-hello
name: Daily hello
node: all
trigger:
  kind: schedule.daily
  param: "09:00"
actions:
  - kind: notify
    detail: hello
`
	autoFile := filepath.Join(dir, "automation.yaml")
	if err := os.WriteFile(autoFile, []byte(autoYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := runAutomationCmd([]string{"check", "--json", autoFile}, &out, &errBuf); code != 0 {
		t.Fatalf("automation check failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	var autoRes automationCheckResult
	if err := json.Unmarshal(out.Bytes(), &autoRes); err != nil {
		t.Fatal(err)
	}
	def, err := automation.Parse([]byte(autoYAML))
	if err != nil {
		t.Fatal(err)
	}
	directErrs := automation.Validate(def)
	if autoRes.OK != (len(directErrs) == 0) || len(autoRes.Errors) != len(directErrs) {
		t.Fatalf("CLI automation check diverged from automation.Validate: cli=%+v core=%+v", autoRes, directErrs)
	}
}
