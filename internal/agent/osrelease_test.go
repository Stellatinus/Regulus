package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

type fakeRelease struct{ out string }

func (f fakeRelease) Run(context.Context, []string, string, ...string) ([]byte, error) {
	return []byte(f.out), nil
}

func osReleaseOptions(supported bool, out string) Options {
	o := opts()
	o.OsRelease = OsReleaseOptions{Enabled: true, Home: "/nonexistent", Supported: func() bool { return supported }, Runner: fakeRelease{out}}
	return o
}

func (h *aptHub) nextOsRelease(t *testing.T, within time.Duration) *agentv1.OsReleaseState {
	t.Helper()
	deadline := time.After(within)
	for {
		select {
		case hb := <-h.heartbeats:
			if s := hb.GetOsRelease(); s != nil {
				return s
			}
		case <-deadline:
			t.Fatal("no heartbeat carried the os release state")
		}
	}
}

func TestOsReleaseCheckCommand(t *testing.T) {
	for _, tc := range []struct {
		name, out, code, version string
		success                  bool
	}{
		{"none", "No new release found.\n", "none", "", true},
		{"available", "New release '24.04.1 LTS' available.\n", "available", "24.04.1 LTS", true},
		{"failed", "Could not reach the server\n", "failed", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hub, conn := newAptHub(t)
			runAgent(t, conn, osReleaseOptions(true, tc.out))
			if !hub.nextOsRelease(t, 5*time.Second).GetSupported() {
				t.Fatal("the agent did not report the check as supported")
			}
			hub.cmds <- &agentv1.Command{Id: "c1", Kind: &agentv1.Command_OsReleaseCheck{OsReleaseCheck: &agentv1.OsReleaseCheck{}}}
			r := hub.result(t)
			if r.GetSuccess() != tc.success || r.GetCode() != tc.code || r.GetArgs()["version"] != tc.version {
				t.Fatalf("result = %v", r)
			}
			if !tc.success && !strings.Contains(r.GetError(), "Could not reach") {
				t.Fatalf("the reason is missing: %v", r)
			}
		})
	}
}

func TestOsReleaseWithoutTheTool(t *testing.T) {
	hub, conn := newAptHub(t)
	runAgent(t, conn, osReleaseOptions(false, ""))
	if hub.nextOsRelease(t, 5*time.Second).GetSupported() {
		t.Fatal("a machine without do-release-upgrade reported the check")
	}
	hub.cmds <- &agentv1.Command{Id: "c1", Kind: &agentv1.Command_OsReleaseCheck{OsReleaseCheck: &agentv1.OsReleaseCheck{}}}
	if r := hub.result(t); r.GetSuccess() || r.GetCode() != "unavailable" {
		t.Fatalf("result = %v", r)
	}
}

func TestOsReleaseNotSetUp(t *testing.T) {
	// An agent built without the option reports nothing and refuses.
	hub, conn := newAptHub(t)
	runAgent(t, conn, opts())
	hub.cmds <- &agentv1.Command{Id: "c1", Kind: &agentv1.Command_OsReleaseCheck{OsReleaseCheck: &agentv1.OsReleaseCheck{}}}
	if r := hub.result(t); r.GetSuccess() || r.GetError() != "unsupported command" {
		t.Fatalf("result = %v", r)
	}
}
