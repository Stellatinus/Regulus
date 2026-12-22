package e2e

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/update"
)

// TestUpdateOfAnOlderAgentOverMTLS applies a real update to the real agent of
// an older release, over the real mTLS listener (#341, #384). The releases are
// the published ones, downloaded and verified (see downloadRelease):
//
//   - the hub is built from this source with the version of the highest
//     release, so it is the hub of that release as far as the update goes: a
//     rollout makes it download that release and check its Sigstore signature
//     against the embedded trust root (a hub built with any other version would
//     serve nothing it had verified);
//   - the agent is the binary of an older release, in two cases: the previous
//     one (a normal session) and the newest one two minors behind or more (an
//     update-only session, #212);
//   - the old agent is told to update over the stream, fetches the signed
//     archive from the hub, verifies it, and leaves its request for the helper;
//   - the helper is the old binary's own `update-apply`, run as root as
//     regulus-update.service runs it (see installAsSystemd). It verifies the
//     release again, replaces the executable and restarts the agent; the new
//     agent connects over mTLS and the rollout ends as done.
//
// It skips, with the reason, when there are not enough releases, no network,
// GitHub's rate limit for a run without GITHUB_TOKEN (with one the hub reads
// the release list with it, #447, and the rate limit is a failure), or no way
// to run the helper as root. REGULUS_E2E_OLD_BIN does not apply: the test needs
// both releases to exist.
func TestUpdateOfAnOlderAgentOverMTLS(t *testing.T) {
	if os.Getenv("REGULUS_E2E") != "1" {
		t.Skip("set REGULUS_E2E=1 to run the end-to-end test (make e2e)")
	}
	rels, err := publishedReleases()
	if err != nil {
		t.Skipf("no releases to test with (%v)", err)
	}
	if len(rels) < 2 {
		t.Skipf("only %d release is published: an update needs an older agent and a newer release to apply", len(rels))
	}
	newer := rels[0]
	nv := releaseVersion(newer)

	t.Run("previous release", func(t *testing.T) {
		updateOlderAgent(t, newer, rels[1], false)
	})
	t.Run("update-only session", func(t *testing.T) {
		for _, r := range rels[1:] {
			if v := releaseVersion(r); v.Major == nv.Major && v.Minor+2 <= nv.Minor {
				updateOlderAgent(t, newer, r, true)
				return
			}
		}
		t.Skipf("no published release is two minors or more behind %s", newer.Tag)
	})
}

type rolloutJSON struct {
	Target     string `json:"target"`
	State      string `json:"state"`
	Candidates []struct {
		ID   string `json:"id"`
		From string `json:"from"`
	} `json:"candidates"`
	Agents []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	} `json:"agents"`
}

type agentVersionJSON struct {
	ID         string `json:"id"`
	Version    string `json:"version"`
	UpdateOnly bool   `json:"update_only"`
}

func updateOlderAgent(t *testing.T, newer, older release, updateOnly bool) {
	t.Helper()
	newerVersion := strings.TrimPrefix(newer.Tag, "v")
	oldBin, oldVersion := downloadRelease(t, older)
	t.Logf("old agent: release %s; hub: this source as %s", oldVersion, newerVersion)

	hubBin := hubBinaryOf(t, newerVersion)
	dir := t.TempDir()
	// The hub must be allowed to look for releases: this one downloads. With
	// a GITHUB_TOKEN the hub reads the release list with it (#447), so the
	// shared limit of anonymous requests does not stop the rollout in CI.
	hubEnv := []string{"REGULUS_UPDATES_CHECK=true"}
	if tok := os.Getenv("GITHUB_TOKEN"); tok != "" {
		hubEnv = append(hubEnv, "REGULUS_UPDATES_GITHUB_TOKEN="+tok)
	}
	hub := startHubEnv(t, hubBin, filepath.Join(dir, "hub.log"), hubEnv,
		"hub", "--listen", "127.0.0.1:0", "--agent-listen", "127.0.0.1:"+freePort(t),
		"--data-dir", filepath.Join(dir, "hub"), "--builtin-agent=false", "--metrics-interval", "1s")
	api := newAPI(t, hub.httpAddr)
	api.setup(hub.setupToken)
	token, fingerprint := api.newToken("old")

	// The old executable where the helper will replace it, as /usr/bin/regulus
	// is on an installed server.
	installed := filepath.Join(dir, "bin", "regulus")
	installBinary(t, oldBin, installed)
	agentDir := filepath.Join(dir, "agent")
	agentEnv := []string{"REGULUS_AGENT_UPDATES=true"}
	ag := startEnv(t, installed, filepath.Join(dir, "agent.log"), agentEnv,
		"agent", "--hub", hub.agentAddr, "--token", token, "--ca-fingerprint", fingerprint, "--data-dir", agentDir)
	id := api.waitConnectedAs(t, ag, oldVersion)
	var agents []agentVersionJSON
	api.getJSON("/api/agents", &agents)
	if len(agents) != 1 || agents[0].UpdateOnly != updateOnly {
		t.Fatalf("hub %s, agent %s: %+v, want update_only %v", newerVersion, oldVersion, agents, updateOnly)
	}

	var status rolloutJSON
	api.getJSON("/api/updates/rollout", &status)
	if status.Target != newerVersion || len(status.Candidates) != 1 || status.Candidates[0].ID != id {
		t.Fatalf("the old agent is not a candidate of the rollout: %+v (agent %s)", status, id)
	}

	// Starting a rollout needs a recent proof of the password (step-up).
	api.do("POST", "/api/account/reauth", map[string]string{"password": password}, 200)
	// The request is answered once the hub has downloaded and verified the
	// release, which takes longer than the other calls.
	api.c.Timeout = 3 * time.Minute
	// Without GITHUB_TOKEN the hub asks GitHub for the release anonymously, so
	// it can find the request limit used up even when this test could still
	// download: that is the skip below. With a token (CI) it is not skipped:
	// a refusal then is a failure.
	//
	// The releases may sit on different levels (an older beta next to a newer
	// alpha): the hub then asks for a yes to move the agent to a less stable
	// level, which has nothing to do with what this test checks, so the request
	// confirms it.
	if code, out := api.send("POST", "/api/updates/rollout", map[string]any{"wave_size": 1, "confirm_lower_level": true}); code != 202 {
		if os.Getenv("GITHUB_TOKEN") == "" && code == 502 && strings.Contains(string(out), `"update_upstream"`) && strings.Contains(string(out), "request limit") {
			t.Skipf("GitHub's rate limit (no GITHUB_TOKEN, so the hub asked anonymously): %s", out)
		}
		t.Fatalf("POST /api/updates/rollout answered %d, want 202: %s", code, out)
	}
	api.c.Timeout = 15 * time.Second

	// failed stops the test at the first failure of the rollout: what is waited
	// for will not come.
	failed := func(ag *proc) {
		t.Helper()
		api.getJSON("/api/updates/rollout", &status)
		if status.State == "failed" {
			t.Fatalf("the rollout failed:\n%s\nagent log:\n%s", hub.log(), ag.log())
		}
		if hub.exited() {
			t.Fatalf("the hub exited with %d:\n%s", hub.code, hub.log())
		}
	}

	// The agent has fetched the signed archive over mTLS and verified it, and
	// has left its request for the helper.
	applyDir := update.ApplyDir(agentDir)
	deadline := time.Now().Add(3 * time.Minute)
	var req update.ApplyRequest
	for {
		if r, ok := update.ReadRequest(applyDir); ok {
			req = r
			break
		}
		if ag.exited() {
			t.Fatalf("the old agent exited with %d:\n%s", ag.code, ag.log())
		}
		failed(ag)
		if time.Now().After(deadline) {
			t.Fatalf("no request for the helper within 3 minutes; rollout: %+v\nagent log:\n%s", status, ag.log())
		}
		time.Sleep(500 * time.Millisecond)
	}
	if req.Version != newerVersion || req.RequestedBy != "hub" {
		t.Errorf("the request is %+v, want version %s requested by the hub", req, newerVersion)
	}
	archive := "regulus_" + newerVersion + "_linux_" + runtime.GOARCH + ".tar.gz"
	if fi, err := os.Stat(filepath.Join(agentDir, "updates", newerVersion, archive)); err != nil || fi.Size() == 0 {
		t.Errorf("the agent did not keep the verified archive %s: %v", archive, err)
	}

	ag = installAsSystemd(t, dir, installed, agentDir, ag, agentEnv,
		"agent", "--hub", hub.agentAddr, "--data-dir", agentDir)

	res, ok := update.ReadResult(applyDir)
	if !ok || res.Outcome != update.OutcomeApplied || res.Version != newerVersion || res.From != oldVersion {
		t.Fatalf("the helper's result is %+v (read %v), want %s applied over %s", res, ok, newerVersion, oldVersion)
	}
	// The new agent is connected, as a normal agent, and the hub says so.
	api.waitConnectedAs(t, ag, newerVersion)
	// A fresh slice: the API omits update_only when false.
	agents = nil
	api.getJSON("/api/agents", &agents)
	if len(agents) != 1 || agents[0].ID != id || agents[0].UpdateOnly {
		t.Errorf("after the update: %+v, want agent %s as a normal agent", agents, id)
	}
	api.waitMetrics(t, id, 2)
	deadline = time.Now().Add(time.Minute)
	for {
		failed(ag)
		if status.State == "done" && len(status.Agents) == 1 && status.Agents[0].Status == "updated" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the rollout did not end as done with the agent updated: %+v", status)
		}
		time.Sleep(500 * time.Millisecond)
	}
	ag.stop(t)
	hub.stop(t)
}

// waitConnectedAs waits until the one agent is connected, has sent a heartbeat
// and reports version, and returns its id. An update-only agent sends the
// heartbeat too.
func (a *api) waitConnectedAs(t *testing.T, p *proc, version string) string {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		var agents []struct {
			agentJSON
			Version string `json:"version"`
		}
		a.getJSON("/api/agents", &agents)
		if len(agents) == 1 && agents[0].Status == "connected" && agents[0].Version == version {
			return agents[0].ID
		}
		if p.exited() {
			t.Fatalf("the agent exited with %d:\n%s", p.code, p.log())
		}
		if time.Now().After(deadline) {
			t.Fatalf("no agent connected with version %s within 60s: %+v\n%s", version, agents, p.log())
		}
		time.Sleep(200 * time.Millisecond)
	}
}
