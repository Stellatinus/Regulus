package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestAutomationCheckJSON(t *testing.T) {
	dir := t.TempDir()
	valid := filepath.Join(dir, "valid.yaml")
	if err := os.WriteFile(valid, []byte(`
version: 1
id: nightly-notify
name: Nightly
node: all
trigger:
  kind: schedule.daily
  param: "03:00"
actions:
  - kind: notify
    detail: hello
`), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errb bytes.Buffer
	code := runAutomationCmd([]string{"check", "--json", valid}, &out, &errb)
	if code != 0 {
		t.Fatalf("valid exit=%d stdout=%s stderr=%s", code, out.String(), errb.String())
	}
	var res automationCheckResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil || !res.OK || res.ID != "nightly-notify" || len(res.Errors) != 0 {
		t.Fatalf("unexpected JSON result: %+v err=%v", res, err)
	}

	invalid := filepath.Join(dir, "invalid.json")
	if err := os.WriteFile(invalid, []byte(`{"version": 2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errb.Reset()
	code = runAutomationCmd([]string{"check", "--json", invalid}, &out, &errb)
	if code != 1 {
		t.Fatalf("invalid exit=%d, want 1", code)
	}
	if err := json.Unmarshal(out.Bytes(), &res); err != nil || res.OK || len(res.Errors) == 0 {
		t.Fatalf("unexpected invalid JSON result: %+v err=%v", res, err)
	}
}
