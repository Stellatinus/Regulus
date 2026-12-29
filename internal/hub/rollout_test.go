package hub

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/CodexCircle/Regulus/internal/agent"
	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/config"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/update"
)

// startRolloutHub runs a hub (version 9.9.9) that has the release 9.9.9 on its
// release server and an agent listener.
func startRolloutHub(t *testing.T, mutate ...func(*config.Config)) (*Hub, releaseServer) {
	t.Helper()
	return startRolloutHubAt(t, "9.9.9", mutate...)
}

// startRolloutHubAt is startRolloutHub for a hub of another version.
func startRolloutHubAt(t *testing.T, version string, mutate ...func(*config.Config)) (*Hub, releaseServer) {
	t.Helper()
	rs := newReleaseServer(t, version)
	cfg := config.Default()
	cfg.BuiltinAgent = false
	cfg.AgentListen = "127.0.0.1:0"
	cfg.DataDir = t.TempDir()
	useTestDatabase(t, &cfg)
	for _, m := range mutate {
		m(&cfg)
	}
	ctx, cancel := context.WithCancel(context.Background())
	// The hub drops an agent that is silent for three heartbeat intervals. With
	// a short interval a scheduling stall (a loaded CI runner, -race) of a few
	// hundred milliseconds drops a healthy agent in the middle of a rollout,
	// and the test sees "not connected" instead of the outcome it tests.
	// Nothing here waits for a heartbeat, so a long interval costs no time.
	h, err := New(ctx, cfg, quiet(), fstest.MapFS{}, WithVersion(version), WithAgentIntervals(2*time.Second, 2*time.Second),
		WithUpdateSource(rs.Source), WithUpdateVerifier(acceptAll{}))
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- h.Serve(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Serve returned %v", err)
		}
		_ = h.Close()
	})
	waitFor(t, "the agent listener", func() bool { return h.AgentAddr() != "" })
	h.rollout.returnTimeout = 5 * time.Second
	h.rollout.settle = 300 * time.Millisecond
	return h, rs
}

// runAgentUpdating is an agent that may update itself into dir.
func runAgentUpdating(t *testing.T, h *Hub, creds *agent.Credentials, version, dir string) (stop func()) {
	t.Helper()
	conn, err := creds.Dial(h.AgentAddr())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = agent.Run(ctx, conn, agent.Options{
			Version: version, ID: creds.AgentID, Log: quiet(), UpdateDir: dir, Verifier: acceptAll{},
			MinBackoff: 20 * time.Millisecond, MaxBackoff: 50 * time.Millisecond,
		})
		_ = conn.Close()
	}()
	stop = func() { cancel(); <-done }
	t.Cleanup(stop)
	return stop
}

func decodeRollout(t *testing.T, rec interface {
	Result() *http.Response
}) RolloutStatus {
	t.Helper()
	var st RolloutStatus
	body, _ := io.ReadAll(rec.Result().Body)
	if err := json.Unmarshal(body, &st); err != nil {
		t.Fatalf("body %q: %v", body, err)
	}
	return st
}

// waitInstalling waits until the agent has answered the hub's update command.
// The installer restarts the agent only after that, so a test that restarts the
// agent earlier would race with the answer and see "disconnected before
// answering" instead of the outcome it means to test.
func waitInstalling(t *testing.T, admin *api) {
	t.Helper()
	waitFor(t, "the agent to be installing", func() bool {
		st := decodeRollout(t, admin.do("GET", "/api/updates/rollout", nil))
		return len(st.Agents) == 1 && st.Agents[0].Status == AgentInstalling
	})
}

func waitRollout(t *testing.T, admin *api, state string) RolloutStatus {
	t.Helper()
	var st RolloutStatus
	waitFor(t, "the rollout to be "+state, func() bool {
		st = decodeRollout(t, admin.do("GET", "/api/updates/rollout", nil))
		return st.State == state
	})
	return st
}

// The agent is behind, takes the release from the hub over its connection,
// leaves a request for the installer, and comes back with the new version.
func TestRolloutUpdatesAnAgentBehind(t *testing.T) {
	t.Parallel()
	h, rs := startRolloutHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	dir := t.TempDir()
	stop := runAgentUpdating(t, h, creds, "9.8.1", dir)
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })

	st := decodeRollout(t, admin.do("GET", "/api/updates/rollout", nil))
	if st.Target != "9.9.9" || st.State != RolloutIdle || len(st.Candidates) != 1 || st.Candidates[0].From != "9.8.1" {
		t.Fatalf("status = %+v", st)
	}

	rec := admin.do("POST", "/api/updates/rollout", map[string]any{"wave_size": 1})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}

	// The agent hands the release to the installer.
	applyDir := update.ApplyDir(dir)
	waitFor(t, "the request for the installer", func() bool { _, ok := update.ReadRequest(applyDir); return ok })
	req, _ := update.ReadRequest(applyDir)
	if req.Version != "9.9.9" || req.RequestedBy != "hub" {
		t.Errorf("request = %+v", req)
	}
	archive, err := os.ReadFile(filepath.Join(dir, "updates", "9.9.9", rs.archive))
	if err != nil || !strings.HasPrefix(string(archive), "archive of 9.9.9") {
		t.Errorf("archive in the agent = %q, %v", archive, err)
	}
	waitInstalling(t, admin)
	if st := decodeRollout(t, admin.do("GET", "/api/updates/rollout", nil)); st.State != RolloutRunning {
		t.Errorf("while installing: %+v", st)
	}
	if rec := admin.do("POST", "/api/updates/rollout", map[string]any{}); rec.Code != http.StatusConflict {
		t.Errorf("a second rollout: %d", rec.Code)
	}

	// The installer replaces the binary and restarts the agent.
	_ = os.Remove(filepath.Join(applyDir, "request.json"))
	stop()
	runAgentUpdating(t, h, creds, "9.9.9", dir)

	st = waitRollout(t, admin, RolloutDone)
	if len(st.Agents) != 1 || st.Agents[0].Status != AgentUpdated || st.StartedBy != "admin" || st.FinishedAt == nil {
		t.Errorf("after: %+v", st)
	}
	if got := len(st.Candidates); got != 0 {
		t.Errorf("candidates after the update: %d", got)
	}
	entries, _ := h.auth.Audit(context.Background(), 50)
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.Event] = true
	}
	for _, ev := range []string{EventRolloutStarted, EventAgentUpdated, EventRolloutFinished} {
		if !seen[ev] {
			t.Errorf("audit lacks %s", ev)
		}
	}
	// The connected marker lets the installer judge the restarted agent.
	if c, ok := update.ReadConnected(dir); !ok || c.Version != "9.9.9" {
		t.Errorf("connected = %+v, %v", c, ok)
	}
}

// A server that was off for months (two release series behind, which the
// hub would otherwise refuse) is connected only to be updated, and the
// rollout takes it straight to the hub's version from the dashboard (#212).
func TestRolloutUpdatesAnAgentThatIsTooOld(t *testing.T) {
	t.Parallel()
	h, _ := startRolloutHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "was-off")
	dir := t.TempDir()
	stop := runAgentUpdating(t, h, creds, "9.7.0", dir)
	waitFor(t, "the old agent", func() bool { return len(h.Agents()) == 1 })

	st := decodeRollout(t, admin.do("GET", "/api/updates/rollout", nil))
	if len(st.Candidates) != 1 || st.Candidates[0].From != "9.7.0" {
		t.Fatalf("candidates = %+v", st.Candidates)
	}
	if rec := admin.do("POST", "/api/updates/rollout", map[string]any{"wave_size": 1}); rec.Code != http.StatusAccepted {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	applyDir := update.ApplyDir(dir)
	waitFor(t, "the request for the installer", func() bool { _, ok := update.ReadRequest(applyDir); return ok })
	if req, _ := update.ReadRequest(applyDir); req.Version != "9.9.9" {
		t.Errorf("request = %+v, want straight to 9.9.9", req)
	}
	waitInstalling(t, admin)
	_ = os.Remove(filepath.Join(applyDir, "request.json"))
	stop()
	runAgentUpdating(t, h, creds, "9.9.9", dir)

	st = waitRollout(t, admin, RolloutDone)
	if len(st.Agents) != 1 || st.Agents[0].Status != AgentUpdated {
		t.Errorf("after: %+v", st)
	}
	if a := h.Agents(); len(a) != 1 || a[0].UpdateOnly || a[0].Compat != update.CompatCurrent {
		t.Errorf("after the update: %+v", a)
	}
}

func TestRolloutStopsAtTheFirstFailure(t *testing.T) {
	t.Parallel()
	h, _ := startRolloutHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	// Neither agent is set up to update itself.
	for _, name := range []string{"a", "b"} {
		runAgentVersion(t, h, enrollNew(t, h, name), "9.8.1")
	}
	waitFor(t, "the agents", func() bool { return len(h.Agents()) == 2 })

	if rec := admin.do("POST", "/api/updates/rollout", map[string]any{"wave_size": 1}); rec.Code != http.StatusAccepted {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	st := waitRollout(t, admin, RolloutFailed)
	counts := map[string]int{}
	for _, a := range st.Agents {
		counts[a.Status]++
		if a.Status == AgentFailed && !strings.Contains(a.Message, "not set up to update itself") {
			t.Errorf("message = %q", a.Message)
		}
	}
	if counts[AgentFailed] != 1 || counts[AgentSkipped] != 1 {
		t.Errorf("agents = %+v", st.Agents)
	}
}

// An agent that comes back with the old version and never with the new one
// is judged when returnTimeout ends: until then it could be a network blip
// before the installer ran (#211).
func TestRolloutNoticesAnAgentThatCameBackRolledBack(t *testing.T) {
	t.Parallel()
	h, _ := startRolloutHub(t)
	h.rollout.returnTimeout = time.Second
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	dir := t.TempDir()
	stop := runAgentUpdating(t, h, creds, "9.8.1", dir)
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })

	admin.do("POST", "/api/updates/rollout", map[string]any{})
	waitFor(t, "the request", func() bool { _, ok := update.ReadRequest(update.ApplyDir(dir)); return ok })
	waitInstalling(t, admin)
	// The installer rolled back: the old version is running again.
	_ = os.Remove(filepath.Join(update.ApplyDir(dir), "request.json"))
	stop()
	runAgentUpdating(t, h, creds, "9.8.1", dir)

	st := waitRollout(t, admin, RolloutFailed)
	if a := st.Agents[0]; a.Status != AgentFailed || !strings.Contains(a.Message, "rolled back") {
		t.Errorf("agent = %+v", a)
	}
}

// When the agent reports the update helper's result in Hello, the rollout
// fails the server at once with the helper's own reason, without waiting for
// the return timeout (#337).
func TestRolloutJudgesByTheHelpersResult(t *testing.T) {
	t.Parallel()
	h, _ := startRolloutHub(t)
	h.rollout.returnTimeout = time.Minute // a failure that waited for this would time the test out
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	dir := t.TempDir()
	stop := runAgentUpdating(t, h, creds, "9.8.1", dir)
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })

	admin.do("POST", "/api/updates/rollout", map[string]any{})
	waitFor(t, "the request", func() bool { _, ok := update.ReadRequest(update.ApplyDir(dir)); return ok })
	waitInstalling(t, admin)
	// The installer rolled back and wrote why; the old agent starts again.
	_ = os.Remove(filepath.Join(update.ApplyDir(dir), "request.json"))
	if err := update.WriteResult(update.ApplyDir(dir), update.ApplyResult{
		Version: "9.9.9", From: "9.8.1", Outcome: update.OutcomeRolledBack,
		Message: "the new version did not report itself within 90 s", At: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	stop()
	runAgentUpdating(t, h, creds, "9.8.1", dir)

	st := waitRollout(t, admin, RolloutFailed)
	a := st.Agents[0]
	if a.Status != AgentFailed || a.Code != CodeHelperRolledBack || !strings.Contains(a.Message, "did not report itself within 90 s") || a.Args["detail"] == "" {
		t.Errorf("agent = %+v", a)
	}
}

// A helper that refuses the request changes nothing and does not restart the
// agent: no new Hello arrives. The agent reports the result in a heartbeat and
// the rollout fails the server within seconds, with the helper's message, and
// not when the return timeout ends (#411).
func TestRolloutJudgesAHelperThatRefusesWithoutARestart(t *testing.T) {
	t.Parallel()
	h, _ := startRolloutHub(t)
	h.agents.heartbeatInterval = 100 * time.Millisecond
	h.rollout.returnTimeout = time.Minute // a failure that waited for this would time the test out
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	dir := t.TempDir()
	runAgentUpdating(t, h, creds, "9.8.1", dir)
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })

	admin.do("POST", "/api/updates/rollout", map[string]any{})
	waitFor(t, "the request", func() bool { _, ok := update.ReadRequest(update.ApplyDir(dir)); return ok })
	waitInstalling(t, admin)
	// The helper refuses; the agent keeps running, the same session.
	_ = os.Remove(filepath.Join(update.ApplyDir(dir), "request.json"))
	if err := update.WriteResult(update.ApplyDir(dir), update.ApplyResult{
		Version: "9.9.9", From: "9.8.1", Outcome: update.OutcomeFailed,
		Message: "the signature of the archive does not verify", At: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	st := waitRollout(t, admin, RolloutFailed)
	a := st.Agents[0]
	if a.Status != AgentFailed || a.Code != CodeHelperFailed || !strings.Contains(a.Message, "signature of the archive") {
		t.Errorf("agent = %+v", a)
	}
}

// A refusal by the server's own update policy is not a failed installation
// (#378): the rollout says so with a code of its own.
func TestHelperVerdictSaysThePolicyRefused(t *testing.T) {
	t.Parallel()
	r := &agentv1.UpdateResult{Version: "9.9.9", Outcome: update.OutcomeFailed, Code: update.ApplyPolicyMajor, Message: "version 9.9.9 is a new major version"}
	m := helperVerdict(AgentInfo{}, AgentInfo{UpdateResult: r}, "9.9.9")
	if m.Code != CodeHelperPolicy || m.Args["version"] != "9.9.9" || m.Args["detail"] != r.Message {
		t.Errorf("verdict = %+v", m)
	}
}

// A result.json left by an earlier update, which the agent already reported
// before the rollout started, is not a verdict on this one.
func TestHelperVerdictIgnoresAStaleResult(t *testing.T) {
	t.Parallel()
	old := &agentv1.UpdateResult{Version: "9.9.9", Outcome: update.OutcomeRolledBack, Message: "earlier"}
	now := &agentv1.UpdateResult{Version: "9.9.9", Outcome: update.OutcomeRolledBack, Message: "earlier"}
	if m := helperVerdict(AgentInfo{UpdateResult: old}, AgentInfo{UpdateResult: now}, "9.9.9"); m.Text != "" {
		t.Errorf("a stale result was a verdict: %+v", m)
	}
	if m := helperVerdict(AgentInfo{}, AgentInfo{UpdateResult: &agentv1.UpdateResult{Version: "9.9.8", Outcome: update.OutcomeRolledBack}}, "9.9.9"); m.Text != "" {
		t.Errorf("a result for another version was a verdict: %+v", m)
	}
	if m := helperVerdict(AgentInfo{}, AgentInfo{UpdateResult: &agentv1.UpdateResult{Version: "9.9.9", Outcome: update.OutcomeApplied}}, "9.9.9"); m.Text != "" {
		t.Errorf("an applied result was a failure: %+v", m)
	}
	if m := helperVerdict(AgentInfo{}, AgentInfo{UpdateResult: &agentv1.UpdateResult{Version: "9.9.9", Outcome: update.OutcomeFailed, Message: "x"}}, "9.9.9"); m.Code != CodeHelperFailed {
		t.Errorf("failed = %+v", m)
	}
}

func TestRolloutGivesUpOnAnAgentThatDoesNotReturn(t *testing.T) {
	t.Parallel()
	h, _ := startRolloutHub(t)
	h.rollout.returnTimeout = 300 * time.Millisecond
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	runAgentUpdating(t, h, creds, "9.8.1", t.TempDir())
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })

	admin.do("POST", "/api/updates/rollout", map[string]any{})
	st := waitRollout(t, admin, RolloutFailed)
	if a := st.Agents[0]; !strings.Contains(a.Message, "did not connect again") {
		t.Errorf("agent = %+v", a)
	}
}

func TestRolloutRefusals(t *testing.T) {
	t.Parallel()
	h, _ := startRolloutHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	if rec := admin.do("POST", "/api/updates/rollout", map[string]any{}); rec.Code != http.StatusConflict {
		t.Errorf("no agent behind: %d %s", rec.Code, rec.Body)
	}
	for name, body := range map[string]map[string]any{
		"negative wave": {"wave_size": -1},
		"huge wave":     {"wave_size": 1000},
		"unknown field": {"extra": 1},
	} {
		if rec := admin.do("POST", "/api/updates/rollout", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	op := newAPI(t, startRemoteHub(t), auth.RoleOperator)
	if rec := op.do("POST", "/api/updates/rollout", map[string]any{}); rec.Code != http.StatusForbidden {
		t.Errorf("operator: %d", rec.Code)
	}
	if rec := op.do("GET", "/api/updates/rollout", nil); rec.Code != http.StatusForbidden {
		t.Errorf("operator status: %d", rec.Code)
	}
	if rec := admin.do("POST", "/api/updates/rollout/stop", struct{}{}); rec.Code != http.StatusOK {
		t.Errorf("stop with nothing running: %d", rec.Code)
	}
}

func TestRolloutNeedsAReleaseBuild(t *testing.T) {
	t.Parallel()
	h := newUpdateHub(t, "dev", staticSource{})
	if _, err := h.StartRollout(t.Context(), "admin", RolloutOptions{}); err != ErrNotRelease {
		t.Errorf("error = %v", err)
	}
}

// An agent gets only the release the hub runs, its own build, and only while
// connected: the cache is not a file server.
func TestFetchUpdateServesOnlyWhatItShould(t *testing.T) {
	t.Parallel()
	h, _ := startRolloutHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	runAgentVersion(t, h, creds, "9.8.1")
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })
	// Put the release in the cache.
	if rec := admin.do("POST", "/api/updates/rollout", map[string]any{}); rec.Code != http.StatusAccepted {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	waitRollout(t, admin, RolloutFailed) // the agent cannot update itself, which is fine here

	conn, err := creds.Dial(h.AgentAddr())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	client := agentv1.NewAgentServiceClient(conn)
	fetch := func(version string, file agentv1.UpdateFile) (int, error) {
		stream, err := client.FetchUpdate(t.Context(), &agentv1.FetchUpdateRequest{Version: version, File: file})
		if err != nil {
			return 0, err
		}
		n := 0
		for {
			chunk, err := stream.Recv()
			if err == io.EOF {
				return n, nil
			}
			if err != nil {
				return n, err
			}
			n += len(chunk.GetData())
		}
	}
	for _, f := range []agentv1.UpdateFile{agentv1.UpdateFile_UPDATE_FILE_ARCHIVE, agentv1.UpdateFile_UPDATE_FILE_CHECKSUMS, agentv1.UpdateFile_UPDATE_FILE_BUNDLE} {
		if n, err := fetch("9.9.9", f); err != nil || n == 0 {
			t.Errorf("file %v: %d bytes, %v", f, n, err)
		}
	}
	for name, tc := range map[string]struct {
		version string
		file    agentv1.UpdateFile
		code    codes.Code
	}{
		"another version": {"1.0.0", agentv1.UpdateFile_UPDATE_FILE_ARCHIVE, codes.NotFound},
		"a path":          {"../../etc", agentv1.UpdateFile_UPDATE_FILE_ARCHIVE, codes.NotFound},
		"no file":         {"9.9.9", agentv1.UpdateFile_UPDATE_FILE_UNSPECIFIED, codes.InvalidArgument},
		"not the hub's":   {"9.8.1", agentv1.UpdateFile_UPDATE_FILE_ARCHIVE, codes.NotFound},
	} {
		if _, err := fetch(tc.version, tc.file); status.Code(err) != tc.code {
			t.Errorf("%s: error = %v, want %v", name, err, tc.code)
		}
	}
}

func TestAutomaticModeUpdatesTheServersInsideTheWindowOnly(t *testing.T) {
	t.Parallel()
	h, _ := startRolloutHub(t, func(c *config.Config) { c.Updates.Apply = true })
	creds := enrollNew(t, h, "web1")
	runAgentVersion(t, h, creds, "9.8.1")
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })

	now := time.Now()
	around := func(from, to time.Duration) update.Settings {
		return update.Settings{Mode: update.ModeAutomatic, Channel: update.Stable,
			WindowStart: now.Add(from).Format("15:04"), WindowEnd: now.Add(to).Format("15:04")}
	}
	if _, err := h.updates.SetSettings(t.Context(), "admin", around(3*time.Hour, 5*time.Hour)); err != nil {
		t.Fatal(err)
	}
	h.autoRollout(t.Context())
	if st, _ := h.RolloutStatus(t.Context()); st.State != RolloutIdle {
		t.Fatalf("a rollout started outside the window: %+v", st)
	}

	if _, err := h.updates.SetSettings(t.Context(), "admin", around(-time.Hour, time.Hour)); err != nil {
		t.Fatal(err)
	}
	h.autoRollout(t.Context())
	st, _ := h.RolloutStatus(t.Context())
	if st.State == RolloutIdle || st.StartedBy != update.SystemActor {
		t.Fatalf("no rollout inside the window: %+v", st)
	}
	// The agent cannot update itself, so the rollout fails, and the automatic
	// mode does not start it again by itself.
	waitFor(t, "the rollout to fail", func() bool {
		st, _ := h.RolloutStatus(t.Context())
		return st.State == RolloutFailed
	})
	h.autoRollout(t.Context())
	if st, _ := h.RolloutStatus(t.Context()); st.State != RolloutFailed || len(st.Agents) != 1 {
		t.Errorf("the failed rollout was started again: %+v", st)
	}
}

// awaitRequest waits until one of dirs holds a request for the installer and
// returns its index.
func awaitRequest(t *testing.T, dirs ...string) int {
	t.Helper()
	found := -1
	waitFor(t, "a request for the installer", func() bool {
		for i, d := range dirs {
			if _, ok := update.ReadRequest(update.ApplyDir(d)); ok {
				found = i
				return true
			}
		}
		return false
	})
	return found
}

// The installer on the server watches the new agent for a while after it
// connects and can still roll it back (#211). An agent that connects with the
// new version and is then rolled back is not counted as updated, and the
// rollout stops there.
func TestRolloutDoesNotCountAnAgentRolledBackAfterConnecting(t *testing.T) {
	t.Parallel()
	h, _ := startRolloutHub(t)
	h.rollout.settle = 3 * time.Second
	admin := newAPI(t, h, auth.RoleAdmin)
	names := []string{"a", "b"}
	creds := make([]*agent.Credentials, 2)
	dirs := make([]string, 2)
	stops := make([]func(), 2)
	for i, name := range names {
		creds[i], dirs[i] = enrollNew(t, h, name), t.TempDir()
		stops[i] = runAgentUpdating(t, h, creds[i], "9.8.1", dirs[i])
	}
	waitFor(t, "the agents", func() bool { return len(h.Agents()) == 2 })

	if rec := admin.do("POST", "/api/updates/rollout", map[string]any{"wave_size": 1}); rec.Code != http.StatusAccepted {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	i := awaitRequest(t, dirs...)
	first := creds[i].AgentID
	waitFor(t, "the first server to be installing", func() bool {
		st, _ := h.RolloutStatus(t.Context())
		for _, a := range st.Agents {
			if a.ID == first {
				return a.Status == AgentInstalling
			}
		}
		return false
	})
	_ = os.Remove(filepath.Join(update.ApplyDir(dirs[i]), "request.json"))
	stops[i]()
	stops[i] = runAgentUpdating(t, h, creds[i], "9.9.9", dirs[i])
	waitFor(t, "the new version to connect", func() bool {
		a, ok := h.agentInfo(first)
		return ok && a.Version == "9.9.9"
	})
	if st, _ := h.RolloutStatus(t.Context()); st.State != RolloutRunning {
		t.Fatalf("judged before the installer finished watching: %+v", st)
	}
	// The installer did not like it and put the old version back.
	stops[i]()
	runAgentUpdating(t, h, creds[i], "9.8.1", dirs[i])

	var st RolloutStatus
	deadline := time.Now().Add(5 * time.Second)
	for {
		st, _ = h.RolloutStatus(t.Context())
		if st.State == RolloutFailed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the rollout did not fail: %+v; agents %+v", st, h.Agents())
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, a := range st.Agents {
		switch {
		case a.ID == first && (a.Status != AgentFailed || !strings.Contains(a.Message, "rolled the update back")):
			t.Errorf("first server = %+v", a)
		case a.ID != first && a.Status != AgentSkipped:
			t.Errorf("the second server was not held back: %+v", a)
		}
	}
	entries, _ := h.auth.Audit(t.Context(), 50)
	for _, e := range entries {
		if e.Event == EventAgentUpdated {
			t.Errorf("audit says updated: %+v", e)
		}
	}
}

// A network blip that reconnects the old agent before the installer ran is
// not a failure: the agent that then comes back with the new version is
// updated (#211).
func TestRolloutWaitsOutAReconnectWithTheOldVersion(t *testing.T) {
	t.Parallel()
	h, _ := startRolloutHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	dir := t.TempDir()
	stop := runAgentUpdating(t, h, creds, "9.8.1", dir)
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })

	admin.do("POST", "/api/updates/rollout", map[string]any{})
	awaitRequest(t, dir)
	waitInstalling(t, admin)
	before, _ := h.agentInfo(creds.AgentID)

	// The connection drops and the old agent connects again.
	stop()
	stop = runAgentUpdating(t, h, creds, "9.8.1", dir)
	waitFor(t, "the old agent to reconnect", func() bool {
		a, ok := h.agentInfo(creds.AgentID)
		return ok && !a.ConnectedAt.Equal(before.ConnectedAt)
	})
	time.Sleep(500 * time.Millisecond)
	if st := decodeRollout(t, admin.do("GET", "/api/updates/rollout", nil)); st.State != RolloutRunning || st.Agents[0].Status != AgentInstalling {
		t.Fatalf("a reconnect with the old version was judged: %+v", st)
	}

	// Then the installer runs and the new version comes up.
	_ = os.Remove(filepath.Join(update.ApplyDir(dir), "request.json"))
	stop()
	runAgentUpdating(t, h, creds, "9.9.9", dir)
	st := waitRollout(t, admin, RolloutDone)
	if st.Agents[0].Status != AgentUpdated {
		t.Errorf("after: %+v", st)
	}
}

// A restart of the hub forgets neither the version for which a rollout
// failed (the automatic mode must not try it again) nor the last rollout; a
// rollout that was running is shown as stopped, and the servers it waited for
// as unknown (#211).
func TestRolloutStateSurvivesARestart(t *testing.T) {
	t.Parallel()
	h, rs := startRolloutHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	runAgentVersion(t, h, enrollNew(t, h, "web1"), "9.8.1") // cannot update itself
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })
	admin.do("POST", "/api/updates/rollout", map[string]any{})
	waitRollout(t, admin, RolloutFailed)

	// One hub per data directory (and per database): the old one stops
	// before the next starts, as in a real restart. Close may run again in the
	// cleanups; only its first call does anything.
	reopen := func(old *Hub) *Hub {
		t.Helper()
		if err := old.Close(); err != nil {
			t.Fatal(err)
		}
		h2, err := New(t.Context(), h.cfg, quiet(), fstest.MapFS{}, WithVersion("9.9.9"),
			WithUpdateSource(rs.Source), WithUpdateVerifier(acceptAll{}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = h2.Close() })
		return h2
	}
	h2 := reopen(h)
	if h2.rollout.failedTarget != "9.9.9" {
		t.Errorf("failed target after a restart = %q", h2.rollout.failedTarget)
	}
	st, _ := h2.RolloutStatus(t.Context())
	if st.State != RolloutFailed || len(st.Agents) != 1 || st.Agents[0].Status != AgentFailed || st.StartedBy != "admin" {
		t.Errorf("last rollout after a restart = %+v", st)
	}

	// A rollout that was running when the hub stopped.
	h2.rollout.mu.Lock()
	run := h2.rollout.run
	run.status.State = RolloutRunning
	run.status.FinishedAt = nil
	run.status.Agents = []RolloutAgent{{ID: "x", Status: AgentInstalling}, {ID: "y", Status: AgentPending}}
	h2.rollout.mu.Unlock()
	h2.persistRollout(run)
	h3 := reopen(h2)
	st, _ = h3.RolloutStatus(t.Context())
	if st.State != RolloutStopped || st.FinishedAt == nil || st.Agents[0].Status != AgentUnknown || st.Agents[0].Message != msgHubRestarted || st.Agents[1].Status != AgentSkipped {
		t.Errorf("an interrupted rollout after a restart = %+v", st)
	}

	// A hub of another version does not show a rollout to the old one.
	if err := h3.Close(); err != nil {
		t.Fatal(err)
	}
	h4, err := New(t.Context(), h.cfg, quiet(), fstest.MapFS{}, WithVersion("9.9.10"),
		WithUpdateSource(rs.Source), WithUpdateVerifier(acceptAll{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h4.Close() }()
	if st, _ := h4.RolloutStatus(t.Context()); st.State != RolloutIdle || st.Target != "9.9.10" {
		t.Errorf("a rollout to the previous version is shown: %+v", st)
	}
}

// A successful rollout clears the memory of a failure.
func TestRolloutSuccessClearsTheFailedTarget(t *testing.T) {
	t.Parallel()
	h, _ := startRolloutHub(t)
	h.setFailedTarget("9.9.9")
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	dir := t.TempDir()
	stop := runAgentUpdating(t, h, creds, "9.8.1", dir)
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })
	admin.do("POST", "/api/updates/rollout", map[string]any{})
	awaitRequest(t, dir)
	waitInstalling(t, admin)
	_ = os.Remove(filepath.Join(update.ApplyDir(dir), "request.json"))
	stop()
	runAgentUpdating(t, h, creds, "9.9.9", dir)
	waitRollout(t, admin, RolloutDone)
	if v, _, _ := h.loadSetting(t.Context(), settingRolloutFailed); v != "" || h.rollout.failedTarget != "" {
		t.Errorf("failed target after a success = %q / %q", v, h.rollout.failedTarget)
	}
}

// After the hub is updated and restarted the servers have not reconnected yet:
// the hub knows from its registry which version each last reported, so the
// servers that are behind are listed at once (#531), as waiting, and the list
// of servers says they are behind; no network call is involved. When a server
// connects it becomes a candidate and stops waiting.
func TestRolloutListsServersThatHaveNotReconnectedYet(t *testing.T) {
	t.Parallel()
	h, _ := startRolloutHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	stop := runAgentVersion(t, h, creds, "9.8.1")
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })
	waitFor(t, "the registry to know its version", func() bool {
		reg, _ := h.Registry(t.Context())
		return len(reg) == 1 && reg[0].Version == "9.8.1"
	})
	stop()
	waitFor(t, "the agent to be gone", func() bool { return len(h.Agents()) == 0 })

	st := decodeRollout(t, admin.do("GET", "/api/updates/rollout", nil))
	if len(st.Candidates) != 0 || len(st.Waiting) != 1 || st.Waiting[0].From != "9.8.1" || st.Waiting[0].ID == "" {
		t.Fatalf("a server that has not reconnected: candidates %+v, waiting %+v", st.Candidates, st.Waiting)
	}
	var list []agentJSON
	rec := admin.do("GET", "/api/agents?all=true", nil)
	if err := json.NewDecoder(rec.Result().Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Status != statusOffline || list[0].Compatibility != "behind" {
		t.Fatalf("the list of servers = %+v, want one offline server marked behind", list)
	}

	runAgentVersion(t, h, creds, "9.8.1")
	waitFor(t, "the agent to come back", func() bool { return len(h.Agents()) == 1 })
	st = decodeRollout(t, admin.do("GET", "/api/updates/rollout", nil))
	if len(st.Candidates) != 1 || len(st.Waiting) != 0 {
		t.Fatalf("a server that is connected again: candidates %+v, waiting %+v", st.Candidates, st.Waiting)
	}
}

// A server that is current is not waiting for an update.
func TestRolloutDoesNotListACurrentServerAsWaiting(t *testing.T) {
	t.Parallel()
	h, _ := startRolloutHub(t)
	creds := enrollNew(t, h, "web1")
	stop := runAgentVersion(t, h, creds, "9.9.9")
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })
	waitFor(t, "the registry", func() bool {
		reg, _ := h.Registry(t.Context())
		return len(reg) == 1 && reg[0].Version == "9.9.9"
	})
	stop()
	waitFor(t, "the agent to be gone", func() bool { return len(h.Agents()) == 0 })
	if st, _ := h.RolloutStatus(t.Context()); len(st.Waiting) != 0 {
		t.Fatalf("a current server is waiting: %+v", st.Waiting)
	}
}

// A rollout that would move servers to a less stable level than they run (a
// hub on alpha, servers on stable) is refused until it is confirmed, once for
// the group; the status names how many; the audit log records the
// confirmation (#487). Servers that would not change level are not asked about.
func TestRolloutAsksBeforeLoweringTheLevelOfServers(t *testing.T) {
	t.Parallel()
	h, _ := startRolloutHubAt(t, "9.9.10-alpha.1")
	admin := newAPI(t, h, auth.RoleAdmin)
	runAgentVersion(t, h, enrollNew(t, h, "web1"), "9.9.8")          // stable: would be lowered
	runAgentVersion(t, h, enrollNew(t, h, "web2"), "9.9.9-beta.1")   // beta: would be lowered
	runAgentVersion(t, h, enrollNew(t, h, "web3"), "9.9.10-alpha.0") // alpha: same level
	waitFor(t, "the agents", func() bool { return len(h.Agents()) == 3 })

	st := decodeRollout(t, admin.do("GET", "/api/updates/rollout", nil))
	if st.TargetLevel != "alpha" || st.LowersLevel != 2 || len(st.Candidates) != 3 {
		t.Fatalf("status: target level %q, lowers %d, candidates %d", st.TargetLevel, st.LowersLevel, len(st.Candidates))
	}

	rec := admin.do("POST", "/api/updates/rollout", map[string]any{"wave_size": 3})
	if rec.Code != http.StatusConflict {
		t.Fatalf("an unconfirmed rollout answered %d, want 409", rec.Code)
	}
	var refused struct {
		Code string         `json:"code"`
		Args map[string]any `json:"args"`
	}
	if err := json.NewDecoder(rec.Result().Body).Decode(&refused); err != nil {
		t.Fatal(err)
	}
	if refused.Code != "rollout_lower_level" || refused.Args["count"] != "2" || refused.Args["to_level"] != "alpha" || refused.Args["to_version"] != "9.9.10-alpha.1" {
		t.Fatalf("refusal = %+v", refused)
	}
	if st := decodeRollout(t, admin.do("GET", "/api/updates/rollout", nil)); st.State != RolloutIdle {
		t.Fatalf("a refused rollout started: %+v", st)
	}

	// The server that stays at its level can be rolled out alone, without a
	// confirmation.
	if only := admin.do("POST", "/api/updates/rollout", map[string]any{"agents": []string{candidateIDOf(t, h, "9.9.10-alpha.0")}, "wave_size": 1}); only.Code != http.StatusAccepted {
		t.Fatalf("a rollout to a server that keeps its level answered %d, want 202", only.Code)
	}
	waitRollout(t, admin, RolloutFailed) // the test agents cannot install

	// The confirmation, once for the group.
	if ok := admin.do("POST", "/api/updates/rollout", map[string]any{"wave_size": 3, "confirm_lower_level": true}); ok.Code != http.StatusAccepted {
		t.Fatalf("a confirmed rollout answered %d, want 202", ok.Code)
	}
	entries, _ := h.auth.Audit(t.Context(), 50)
	found := false
	for _, e := range entries {
		if e.Event == update.EventLowerLevelConfirmed && e.Actor == "admin" {
			found = true
		}
	}
	if !found {
		t.Errorf("the confirmation is not in the audit log: %+v", entries)
	}
}

// The automatic mode leaves a server whose level the update would lower alone.
func TestAutomaticRolloutNeverLowersALevel(t *testing.T) {
	t.Parallel()
	h, _ := startRolloutHubAt(t, "9.9.10-alpha.1", func(c *config.Config) { c.Updates.Apply = true })
	runAgentVersion(t, h, enrollNew(t, h, "web1"), "9.9.8") // stable
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })
	now := time.Now()
	if _, err := h.updates.SetSettings(t.Context(), "admin", update.Settings{Mode: update.ModeAutomatic, Channel: update.Alpha,
		WindowStart: now.Add(-time.Hour).Format("15:04"), WindowEnd: now.Add(time.Hour).Format("15:04")}); err != nil {
		t.Fatal(err)
	}
	h.autoRollout(t.Context())
	if st, _ := h.RolloutStatus(t.Context()); st.State != RolloutIdle || st.LowersLevel != 1 {
		t.Fatalf("the automatic mode lowered a level, or does not report it: %+v", st)
	}
}

func candidateIDOf(t *testing.T, h *Hub, version string) string {
	t.Helper()
	for _, a := range h.candidates() {
		if a.Version == version {
			return a.ID
		}
	}
	t.Fatalf("no candidate runs %s", version)
	return ""
}

// The hub is updated first, then the servers (#823): while the hub's own update
// is asked for, installing or in the installer's health watch, a rollout is
// refused by the API and by the automatic mode, and the status says why. When
// the installer has written its outcome, the normal case is back; after a
// rollback the servers are offered the version the hub runs, not the one that
// failed.
func TestRolloutIsRefusedWhileTheHubIsBeingUpdated(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	h, _ := startRolloutHub(t, func(c *config.Config) { c.Updates.Apply = true; c.DataDir = dataDir })
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	runAgentVersion(t, h, creds, "9.8.1")
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })
	applyDir := update.ApplyDir(dataDir)
	if err := os.MkdirAll(applyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	status := func() RolloutStatus { return decodeRollout(t, admin.do("GET", "/api/updates/rollout", nil)) }
	if status().HubUpdating {
		t.Fatal("hub_updating with nothing asked for")
	}

	refused := func(when string) {
		t.Helper()
		if !status().HubUpdating {
			t.Errorf("%s: hub_updating is false", when)
		}
		rec := admin.do("POST", "/api/updates/rollout", map[string]any{"wave_size": 1})
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"rollout_hub_updating"`) {
			t.Errorf("%s: rollout = %d %s", when, rec.Code, rec.Body)
		}
		// The automatic mode in its window does not start one either.
		now := time.Now()
		if _, err := h.updates.SetSettings(t.Context(), "admin", update.Settings{Mode: update.ModeAutomatic, Channel: update.Stable,
			WindowStart: now.Add(-time.Hour).Format("15:04"), WindowEnd: now.Add(time.Hour).Format("15:04")}); err != nil {
			t.Fatal(err)
		}
		h.autoRollout(t.Context())
		if st := status(); st.State != RolloutIdle {
			t.Errorf("%s: the automatic mode started a rollout: %+v", when, st)
		}
	}

	// Asked for, the helper has not started.
	if err := update.WriteRequest(applyDir, update.ApplyRequest{Version: "9.9.9", RequestedBy: "admin", RequestedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	refused("pending")

	// The helper is installing: the hub has restarted and the new version is
	// in its health watch; the outcome is not written yet.
	_ = os.Remove(filepath.Join(applyDir, "request.json"))
	if err := update.WriteResult(applyDir, update.ApplyResult{Version: "9.9.9", From: "9.8.1", Outcome: update.OutcomeInstalling, At: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	refused("installing")

	// A repair of the host is not an update of the version.
	_ = os.Remove(filepath.Join(applyDir, "result.json"))
	if err := update.WriteRequest(applyDir, update.ApplyRequest{Action: update.ActionHostRepair, RequestedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if status().HubUpdating {
		t.Error("a repair of the host counts as an update of the hub")
	}
	_ = os.Remove(filepath.Join(applyDir, "request.json"))

	// Rolled back: the hub runs the version it had, the servers are offered
	// that one, and a rollout is allowed again.
	if err := update.WriteResult(applyDir, update.ApplyResult{Version: "10.0.0", From: "9.9.9", Outcome: update.OutcomeRolledBack, At: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	st := status()
	if st.HubUpdating || st.Target != "9.9.9" {
		t.Fatalf("after the rollback: %+v", st)
	}
	if rec := admin.do("POST", "/api/updates/rollout", map[string]any{"wave_size": 1}); rec.Code != http.StatusAccepted {
		t.Fatalf("after the hub update ended: %d %s", rec.Code, rec.Body)
	}
}
