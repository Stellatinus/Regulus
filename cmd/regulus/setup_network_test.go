package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/CodexCircle/Regulus/internal/netsetup"
)

func TestRunSetupNetworkCLI(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	var out, errOut bytes.Buffer
	code := runSetupNetworkIO([]string{
		"--mode", "proxy",
		"--public-url", "https://hub.example.com",
		"--trusted-proxies", "127.0.0.1,10.0.0.0/8",
		"--config", cfgPath,
		"--dry-run",
		"--json",
	}, bytes.NewBuffer(nil), &out, &errOut)
	if code != 0 {
		t.Fatalf("exit code = %d, err = %s", code, errOut.String())
	}
	var res netsetup.ValidationResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out.String())
	}
	if !res.Valid || res.Request.Mode != netsetup.ModeProxy {
		t.Fatalf("unexpected validation result: %+v", res)
	}
}
