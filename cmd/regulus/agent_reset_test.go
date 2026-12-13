package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func resetRun(t *testing.T, root bool, stopErr error, args ...string) (code int, out, errOut string, stops int) {
	t.Helper()
	var so, se bytes.Buffer
	env := agentResetEnv{
		getenv: func(string) string { return "" },
		stdout: &so,
		stderr: &se,
		isRoot: func() bool { return root },
		stop:   func(context.Context) error { stops++; return stopErr },
	}
	code = agentReset(t.Context(), args, env)
	return code, so.String(), se.String(), stops
}

func TestAgentResetRequiresYesAndRoot(t *testing.T) {
	ca := newCA(t)
	file, dataDir := enrolledAgent(t, ca, "192.168.1.20:8443")

	code, _, errOut, stops := resetRun(t, true, nil, "--config", file)
	if code != 2 || stops != 0 || !strings.Contains(errOut, "--yes") {
		t.Fatalf("without --yes: code=%d stops=%d err=%s", code, stops, errOut)
	}
	code, _, errOut, stops = resetRun(t, false, nil, "--config", file, "--yes")
	if code != 1 || stops != 0 || !strings.Contains(errOut, "root") {
		t.Fatalf("without root: code=%d stops=%d err=%s", code, stops, errOut)
	}
	// Credentials must still be untouched.
	if _, err := os.Stat(filepath.Join(dataDir, "agent.crt")); err != nil {
		t.Errorf("credentials were removed without confirmation/root: %v", err)
	}
}

func TestAgentResetStopsWipesAndClearsHub(t *testing.T) {
	ca := newCA(t)
	file, dataDir := enrolledAgent(t, ca, "192.168.1.20:8443")

	code, out, errOut, stops := resetRun(t, true, nil, "--config", file, "--yes")
	if code != 0 || stops != 1 || !strings.Contains(out, "Standard node reset complete") {
		t.Fatalf("code=%d stops=%d out=%s err=%s", code, stops, out, errOut)
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil || len(entries) != 0 {
		t.Errorf("dataDir after reset: err=%v entries=%d", err, len(entries))
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `hub: ""`) || !strings.HasPrefix(string(data), "# the agent\n") {
		t.Errorf("agent.yaml after reset:\n%s", data)
	}
}

func TestAgentResetNoStop(t *testing.T) {
	ca := newCA(t)
	file, _ := enrolledAgent(t, ca, "192.168.1.20:8443")

	code, _, errOut, stops := resetRun(t, true, nil, "--config", file, "--yes", "--no-stop")
	if code != 0 || stops != 0 {
		t.Fatalf("--no-stop: code=%d stops=%d err=%s", code, stops, errOut)
	}
}
