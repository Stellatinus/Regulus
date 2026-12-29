package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const agentYAML = `# Regulus agent
hub: "192.168.1.20:8443"   # the hub
data_dir: /var/lib/regulus-agent
updates: true
`

func TestSetAgentHubKeepsTheRestOfTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.yaml")
	if err := os.WriteFile(path, []byte(agentYAML), 0o640); err != nil {
		t.Fatal(err)
	}
	for _, hub := range []string{"hub.lan:8443", "192.168.1.99:8443", "[fd00::1]:8443"} {
		if err := SetAgentHub(path, hub); err != nil {
			t.Fatalf("%s: %v", hub, err)
		}
		cfg, err := LoadAgent([]string{"--config", path}, func(string) string { return "" }, os.Stderr)
		if err != nil || cfg.Hub != hub || cfg.DataDir != "/var/lib/regulus-agent" || !cfg.Updates {
			t.Fatalf("%s: loaded %+v, %v", hub, cfg, err)
		}
	}
	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), "# Regulus agent\n") || strings.Count(string(data), "hub:") != 1 {
		t.Errorf("the file changed beyond the hub line:\n%s", data)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
		t.Errorf("mode = %v, want 0640", info.Mode().Perm())
	}
}

func TestSetAgentHubRefusesABadAddress(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.yaml")
	if err := os.WriteFile(path, []byte(agentYAML), 0o640); err != nil {
		t.Fatal(err)
	}
	for _, hub := range []string{"", "hub.lan", ":8443", "hub.lan:0", "hub.lan:http", "hub.lan:70000"} {
		if err := SetAgentHub(path, hub); err == nil {
			t.Errorf("%q was accepted", hub)
		}
	}
	if data, _ := os.ReadFile(path); string(data) != agentYAML {
		t.Errorf("the file changed:\n%s", data)
	}
	if err := SetAgentHub(filepath.Join(t.TempDir(), "missing.yaml"), "hub.lan:8443"); err == nil {
		t.Error("a missing file was accepted")
	}
}

func TestResetAgentHub(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.yaml")
	if err := os.WriteFile(path, []byte(agentYAML), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := ResetAgentHub(path); err != nil {
		t.Fatalf("ResetAgentHub: %v", err)
	}
	cfg, err := LoadAgentRaw([]string{"--config", path}, func(string) string { return "" }, os.Stderr)
	if err != nil {
		t.Fatalf("LoadAgentRaw: %v", err)
	}
	if cfg.Hub != "" || cfg.DataDir != "/var/lib/regulus-agent" || !cfg.Updates {
		t.Errorf("unexpected config after reset: %+v", cfg)
	}
	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), "# Regulus agent\n") || !strings.Contains(string(data), `hub: ""`) {
		t.Errorf("file after reset:\n%s", data)
	}
	// Missing file is a no-op.
	if err := ResetAgentHub(filepath.Join(t.TempDir(), "missing.yaml")); err != nil {
		t.Errorf("missing file should be a no-op: %v", err)
	}
}

func TestSetAgentWorkloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.yaml")
	if err := os.WriteFile(path, []byte(agentYAML), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := SetAgentWorkloads(path, true); err != nil {
		t.Fatalf("SetAgentWorkloads(true): %v", err)
	}
	cfg, err := LoadAgentRaw([]string{"--config", path}, func(string) string { return "" }, os.Stderr)
	if err != nil {
		t.Fatalf("LoadAgentRaw: %v", err)
	}
	if !cfg.Workloads || cfg.Hub != "192.168.1.20:8443" {
		t.Errorf("unexpected config after SetAgentWorkloads(true): %+v", cfg)
	}
	if err := SetAgentWorkloads(path, false); err != nil {
		t.Fatalf("SetAgentWorkloads(false): %v", err)
	}
	cfg, err = LoadAgentRaw([]string{"--config", path}, func(string) string { return "" }, os.Stderr)
	if err != nil {
		t.Fatalf("LoadAgentRaw: %v", err)
	}
	if cfg.Workloads {
		t.Errorf("expected Workloads=false, got true")
	}
}
