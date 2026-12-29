package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/agent"
	"github.com/CodexCircle/Regulus/internal/apt"
	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/config"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/update"
)

// aptBox is a pretend machine for an agent: what apt would say, and a root
// helper that runs the three operations against it. It records what it was
// asked to do, so a test can see that nothing but the fixed operations ran.
type aptBox struct {
	mu       sync.Mutex
	pending  []string // "name:security|normal"
	held     int
	reboot   bool
	ops      []string
	failOn   string // an operation that fails
	refreshT time.Time
	// rebootFile is what the observer looks at for "restart required".
	rebootFile string
	// asked are the package names of each apt.upgrade_selected request.
	asked [][]string
	// slow is how long the pretend helper takes for each package of an upgrade,
	// while it writes its progress (#871); 0 writes none.
	slow time.Duration
}

func (b *aptBox) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	line := strings.Join(append([]string{name}, args...), " ")
	switch line {
	case "apt list --upgradable":
		var sb strings.Builder
		sb.WriteString("Listing...\n")
		for _, p := range b.pending {
			n, kind, _ := strings.Cut(p, ":")
			pocket := "jammy-updates"
			if kind == "security" {
				pocket = "jammy-updates,jammy-security"
			}
			fmt.Fprintf(&sb, "%s/%s 2.0 amd64 [upgradable from: 1.0]\n", n, pocket)
		}
		return []byte(sb.String()), nil
	case "apt-mark showhold":
		return []byte(strings.Repeat("held-pkg\n", b.held)), nil
	case "apt-get -s -o Debug::NoLocking=true upgrade":
		var sb strings.Builder
		for _, p := range b.pending {
			n, kind, _ := strings.Cut(p, ":")
			origin := "Ubuntu:22.04/jammy-updates"
			if kind == "security" {
				origin += ", Ubuntu:22.04/jammy-security"
			}
			fmt.Fprintf(&sb, "Inst %s [1.0] (2.0 %s [amd64])\n", n, origin)
		}
		return []byte(sb.String()), nil
	}
	return nil, fmt.Errorf("unexpected command %q", line)
}

// serve plays the root helper for dir until the test ends.
func (b *aptBox) serve(t *testing.T, dir string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		for ctx.Err() == nil {
			time.Sleep(5 * time.Millisecond)
			if !apt.RequestPending(dir) {
				continue
			}
			var req apt.Request
			if _, valid := update.TakeControl(filepath.Join(dir, "request.json"), &req); !valid {
				continue
			}
			b.mu.Lock()
			b.ops = append(b.ops, req.Op)
			if req.Op == apt.OpUpgradeSelected {
				b.asked = append(b.asked, req.Packages)
			}
			if b.slow > 0 && req.Op != apt.OpUpdate {
				b.mu.Unlock()
				b.progress(dir, req)
				b.mu.Lock()
			}
			res := apt.Result{ID: req.ID, Op: req.Op, Outcome: apt.OutcomeDone, Message: req.Op + " finished"}
			switch req.Op {
			case b.failOn:
				res.Outcome, res.Message, res.Code = apt.OutcomeFailed, req.Op+" failed: exit status 100", apt.CodeFailed
				res.Args = map[string]string{"op": req.Op, "detail": "E: Could not get lock"}
			case apt.OpUpdate:
				b.refreshT = time.Now()
			case apt.OpUpgrade:
				b.pending, b.reboot = nil, true
				_ = os.WriteFile(b.rebootFile, nil, 0o644)
			case apt.OpUpgradeSelected:
				var left []string
				for _, p := range b.pending {
					n, _, _ := strings.Cut(p, ":")
					if !slices.Contains(req.Packages, n) {
						left = append(left, p)
					}
				}
				b.pending = left
			case apt.OpUpgradeSecurity:
				var left []string
				for _, p := range b.pending {
					if !strings.HasSuffix(p, ":security") {
						left = append(left, p)
					}
				}
				b.pending, b.reboot = left, true
				_ = os.WriteFile(b.rebootFile, nil, 0o644)
			}
			b.mu.Unlock()
			_ = update.WriteControl(filepath.Join(dir, "result.json"), res, 0o644)
		}
	}()
}

// progress plays what the root helper writes while apt works: each package that
// will be upgraded is current for a while, then done.
func (b *aptBox) progress(dir string, req apt.Request) {
	b.mu.Lock()
	var names []string
	for _, p := range b.pending {
		n, kind, _ := strings.Cut(p, ":")
		switch {
		case req.Op == apt.OpUpgrade,
			req.Op == apt.OpUpgradeSecurity && kind == "security",
			req.Op == apt.OpUpgradeSelected && slices.Contains(req.Packages, n):
			names = append(names, n)
		}
	}
	slow := b.slow
	b.mu.Unlock()
	_ = update.WriteControl(filepath.Join(dir, "result.json"), apt.Result{ID: req.ID, Op: req.Op, Outcome: apt.OutcomeRunning}, 0o644)
	var done []string
	write := func(cur string, fin bool) {
		_ = update.WriteControl(filepath.Join(dir, "progress.json"), apt.Progress{ID: req.ID, Current: cur, Done: done, Total: len(names), Finished: fin, UpdatedAt: time.Now()}, 0o644)
	}
	write("", false)
	for _, n := range names {
		write(n, false)
		time.Sleep(slow)
		done = append(done, n)
	}
	write("", true)
}

func (b *aptBox) operations() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.ops...)
}

func (b *aptBox) observer(t *testing.T) apt.Observer {
	dir := t.TempDir()
	b.mu.Lock()
	b.rebootFile = filepath.Join(dir, "reboot-required")
	b.mu.Unlock()
	return apt.Observer{
		Run:        b,
		LookPath:   func(string) (string, error) { return "/usr/bin/apt", nil },
		RebootFile: filepath.Join(dir, "reboot-required"),
		StampFile:  filepath.Join(dir, "none"),
		ListsDir:   filepath.Join(dir, "none"),
	}
}

// runAptAgent connects an agent with the apt options to the hub. It reads the
// state at once and again every 200 ms.
func runAptAgent(t *testing.T, h *Hub, creds *agent.Credentials, box *aptBox, withHelper bool) {
	t.Helper()
	conn, err := creds.Dial(h.AgentAddr())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "apt-apply")
	o := agent.AptOptions{Enabled: true, Observer: box.observer(t), Interval: 200 * time.Millisecond, Poll: 5 * time.Millisecond, PickupTimeout: time.Second}
	if withHelper {
		o.Dir = dir
		box.serve(t, dir)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = agent.Run(ctx, conn, agent.Options{Version: "9.9.9", ID: creds.AgentID, Log: quiet(), Apt: o, MinBackoff: 20 * time.Millisecond, MaxBackoff: 50 * time.Millisecond})
		_ = conn.Close()
	}()
	t.Cleanup(func() { cancel(); <-done })
}

func decodeApt(t *testing.T, body io.Reader) AptStatus {
	t.Helper()
	var st AptStatus
	b, _ := io.ReadAll(body)
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatalf("body %q: %v", b, err)
	}
	return st
}

func getApt(t *testing.T, admin *api) AptStatus {
	t.Helper()
	rec := admin.do("GET", "/api/updates/apt", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET apt: %d %s", rec.Code, rec.Body)
	}
	return decodeApt(t, rec.Body)
}

func serverOf(st AptStatus, id string) (AptServer, bool) {
	for _, s := range st.Servers {
		if s.ID == id {
			return s, true
		}
	}
	return AptServer{}, false
}

func waitApt(t *testing.T, admin *api, what string, cond func(AptStatus) bool) AptStatus {
	t.Helper()
	var st AptStatus
	waitFor(t, what, func() bool { st = getApt(t, admin); return cond(st) })
	return st
}

func runDone(st AptStatus, state string) bool { return st.Run != nil && st.Run.State == state }

func aptHub(t *testing.T) *Hub {
	h, _ := startRolloutHub(t)
	return h
}

func TestAptStatusShowsWhatTheAgentReports(t *testing.T) {
	t.Parallel()
	h := aptHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	box := &aptBox{pending: []string{"libssl3:security", "openssh-server:security", "tzdata:normal"}, held: 1}
	runAptAgent(t, h, creds, box, true)

	st := waitApt(t, admin, "the state of the packages", func(st AptStatus) bool {
		s, ok := serverOf(st, creds.AgentID)
		return ok && s.Reporting
	})
	s, _ := serverOf(st, creds.AgentID)
	if !s.Supported || s.Upgradable != 3 || s.Security != 2 || s.Held != 1 || len(s.Packages) != 3 {
		t.Fatalf("server = %+v", s)
	}
	if s.Packages[0].Name != "libssl3" || !s.Packages[0].Security || s.Packages[0].OldVersion != "1.0" || s.Packages[0].NewVersion != "2.0" {
		t.Errorf("first package = %+v", s.Packages[0])
	}
	if s.Fresh {
		t.Error("lists that were never refreshed are fresh")
	}
	if st.Run != nil {
		t.Errorf("a run before any: %+v", st.Run)
	}
}

func TestAptRefreshThenApplySecurityOneServerAtATime(t *testing.T) {
	t.Parallel()
	h := aptHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	c1, c2 := enrollNew(t, h, "web1"), enrollNew(t, h, "web2")
	b1 := &aptBox{pending: []string{"libssl3:security", "tzdata:normal"}}
	b2 := &aptBox{pending: []string{"openssh-server:security"}}
	runAptAgent(t, h, c1, b1, true)
	runAptAgent(t, h, c2, b2, true)
	waitApt(t, admin, "both agents' state", func(st AptStatus) bool {
		a, ok1 := serverOf(st, c1.AgentID)
		b, ok2 := serverOf(st, c2.AgentID)
		return ok1 && ok2 && a.Reporting && b.Reporting
	})
	both := []string{c1.AgentID, c2.AgentID}

	// Applying before the lists were refreshed is refused, and nothing runs.
	rec := admin.do("POST", "/api/updates/apt/apply", map[string]any{"agents": both, "scope": "security", "confirm": true})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"apt_refresh_required"`) {
		t.Fatalf("apply before refresh: %d %s", rec.Code, rec.Body)
	}
	if len(b1.operations())+len(b2.operations()) != 0 {
		t.Fatal("something ran before the refresh")
	}

	rec = admin.do("POST", "/api/updates/apt/refresh", map[string]any{"agents": both})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("refresh: %d %s", rec.Code, rec.Body)
	}
	st := waitApt(t, admin, "the refresh to end", func(st AptStatus) bool { return runDone(st, RolloutDone) })
	if st.Run.Kind != AptKindRefresh || len(st.Run.Servers) != 2 || st.Run.Servers[0].Status != AptDone || st.Run.Servers[1].Status != AptDone || st.Run.StartedBy != "admin" {
		t.Fatalf("refresh run = %+v", st.Run)
	}
	for _, id := range both {
		if s, _ := serverOf(st, id); !s.Fresh {
			t.Errorf("%s not fresh after a refresh", id)
		}
	}
	if got := b1.operations(); len(got) != 1 || got[0] != apt.OpUpdate {
		t.Errorf("web1 ran %v after the refresh", got)
	}

	// A second apply without the confirmation is refused.
	if rec := admin.do("POST", "/api/updates/apt/apply", map[string]any{"agents": both, "scope": "security"}); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "apt_confirm_required") {
		t.Errorf("apply without confirm: %d %s", rec.Code, rec.Body)
	}

	rec = admin.do("POST", "/api/updates/apt/apply", map[string]any{"agents": both, "scope": "security", "confirm": true})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body)
	}
	st = waitApt(t, admin, "the apply to end", func(st AptStatus) bool { return runDone(st, RolloutDone) && st.Run.Kind == AptKindApply })
	if st.Run.Scope != AptScopeSecurity || st.Run.Servers[0].Status != AptDone || st.Run.Servers[1].Status != AptDone {
		t.Fatalf("apply run = %+v", st.Run)
	}
	// Only the security packages went; the normal one is still there, and a
	// restart is now required.
	s1, _ := serverOf(st, c1.AgentID)
	if s1.Upgradable != 1 || s1.Security != 0 || !s1.RebootRequired || !strings.Contains(fmt.Sprint(s1.Packages), "tzdata") {
		t.Errorf("web1 after = %+v", s1)
	}
	if got := b1.operations(); strings.Join(got, ",") != "apt.update,apt.upgrade_security" {
		t.Errorf("web1 ran %v", got)
	}
	if got := b2.operations(); strings.Join(got, ",") != "apt.update,apt.upgrade_security" {
		t.Errorf("web2 ran %v", got)
	}

	entries, _ := h.auth.Audit(context.Background(), 100)
	seen := map[string]int{}
	for _, e := range entries {
		seen[e.Event]++
	}
	for _, ev := range []string{EventAptRefreshStarted, EventAptApplyStarted, EventAptServerDone, EventAptFinished} {
		if seen[ev] == 0 {
			t.Errorf("audit lacks %s (%v)", ev, seen)
		}
	}
	if seen[EventAptServerDone] != 4 {
		t.Errorf("server steps in the audit log = %d, want 4", seen[EventAptServerDone])
	}
}

func TestAptApplyStopsAtTheFirstFailure(t *testing.T) {
	t.Parallel()
	h := aptHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	c1, c2 := enrollNew(t, h, "web1"), enrollNew(t, h, "web2")
	b1 := &aptBox{pending: []string{"libssl3:security"}, failOn: apt.OpUpgrade}
	b2 := &aptBox{pending: []string{"libssl3:security"}}
	runAptAgent(t, h, c1, b1, true)
	runAptAgent(t, h, c2, b2, true)
	both := []string{c1.AgentID, c2.AgentID}
	waitApt(t, admin, "state", func(st AptStatus) bool {
		a, ok1 := serverOf(st, c1.AgentID)
		b, ok2 := serverOf(st, c2.AgentID)
		return ok1 && ok2 && a.Reporting && b.Reporting
	})
	if rec := admin.do("POST", "/api/updates/apt/refresh", map[string]any{"agents": both}); rec.Code != http.StatusAccepted {
		t.Fatal(rec.Body)
	}
	waitApt(t, admin, "refresh", func(st AptStatus) bool { return runDone(st, RolloutDone) })

	// "all" runs apt.upgrade; it fails on the first server.
	if rec := admin.do("POST", "/api/updates/apt/apply", map[string]any{"agents": both, "scope": "all", "confirm": true}); rec.Code != http.StatusAccepted {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body)
	}
	st := waitApt(t, admin, "the apply to fail", func(st AptStatus) bool { return runDone(st, RolloutFailed) })
	first, second := st.Run.Servers[0], st.Run.Servers[1]
	if first.Status != AptFailed || !strings.Contains(first.Message, "Could not get lock") || second.Status != AptSkipped {
		t.Fatalf("servers = %+v", st.Run.Servers)
	}
	// The second server was never asked to upgrade.
	if got := b2.operations(); strings.Join(got, ",") != "apt.update" {
		t.Errorf("web2 ran %v", got)
	}
	entries, _ := h.auth.Audit(context.Background(), 100)
	failed := false
	for _, e := range entries {
		if e.Event == EventAptFailed && e.Target == c1.AgentID && e.Code == auth.CodeAptFailed && e.Args["op"] == apt.OpUpgrade {
			failed = true
		}
	}
	if !failed {
		t.Error("the failure is not in the audit log")
	}
}

func TestAptRefusals(t *testing.T) {
	t.Parallel()
	h := aptHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	box := &aptBox{pending: []string{"tzdata:normal"}}
	runAptAgent(t, h, creds, box, true)
	waitApt(t, admin, "state", func(st AptStatus) bool { s, ok := serverOf(st, creds.AgentID); return ok && s.Reporting })

	for name, tc := range map[string]struct {
		path string
		body map[string]any
		code int
		want string
	}{
		"no server":          {"/api/updates/apt/refresh", map[string]any{"agents": []string{}}, 400, "apt_no_servers"},
		"unknown server":     {"/api/updates/apt/refresh", map[string]any{"agents": []string{"agent-nope"}}, 409, "apt_server_unavailable"},
		"bad scope":          {"/api/updates/apt/apply", map[string]any{"agents": []string{creds.AgentID}, "scope": "everything", "confirm": true}, 400, "apt_scope"},
		"no confirmation":    {"/api/updates/apt/apply", map[string]any{"agents": []string{creds.AgentID}, "scope": "all"}, 400, "apt_confirm_required"},
		"no security update": {"/api/updates/apt/apply", map[string]any{"agents": []string{creds.AgentID}, "scope": "security", "confirm": true}, 409, "apt_nothing_to_do"},
		"unknown field":      {"/api/updates/apt/refresh", map[string]any{"agents": []string{creds.AgentID}, "packages": []string{"curl"}}, 400, ""},
	} {
		rec := admin.do("POST", tc.path, tc.body)
		if rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s: %d %s, want %d %s", name, rec.Code, rec.Body, tc.code, tc.want)
		}
	}
	if len(box.operations()) != 0 {
		t.Errorf("something ran: %v", box.operations())
	}
}

func TestAptServerThatCannotBeUpdated(t *testing.T) {
	t.Parallel()
	h := aptHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)

	// An agent that does not report its packages (an older one).
	old := enrollNew(t, h, "old1")
	runAgentUpdating(t, h, old, "9.9.9", t.TempDir())
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })
	st := getApt(t, admin)
	if s, _ := serverOf(st, old.AgentID); s.Reporting {
		t.Errorf("an agent that sent nothing is reporting: %+v", s)
	}
	rec := admin.do("POST", "/api/updates/apt/refresh", map[string]any{"agents": []string{old.AgentID}})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "not_reporting") {
		t.Errorf("refresh of a server that does not report: %d %s", rec.Code, rec.Body)
	}

	// A machine without apt.
	noapt := enrollNew(t, h, "bsd1")
	conn, err := noapt.Dial(h.AgentAddr())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = agent.Run(ctx, conn, agent.Options{Version: "9.9.9", ID: noapt.AgentID, Log: quiet(), Apt: agent.AptOptions{Enabled: true, Observer: apt.Observer{
			Run: &aptBox{}, LookPath: func(string) (string, error) { return "", os.ErrNotExist },
		}}})
		_ = conn.Close()
	}()
	t.Cleanup(func() { cancel(); <-done })
	waitApt(t, admin, "the state of a machine without apt", func(st AptStatus) bool {
		s, ok := serverOf(st, noapt.AgentID)
		return ok && s.Reporting
	})
	if s, _ := serverOf(getApt(t, admin), noapt.AgentID); s.Supported || s.Upgradable != 0 {
		t.Errorf("a machine without apt: %+v", s)
	}
	rec = admin.do("POST", "/api/updates/apt/refresh", map[string]any{"agents": []string{noapt.AgentID}})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "unsupported") {
		t.Errorf("refresh on a machine without apt: %d %s", rec.Code, rec.Body)
	}
}

func TestAptNeedsThePermissionToUpdate(t *testing.T) {
	t.Parallel()
	h := aptHub(t)
	operator := newAPI(t, h, auth.RoleOperator)
	for _, r := range []struct{ method, path string }{{"GET", "/api/updates/apt"}, {"POST", "/api/updates/apt/refresh"}, {"POST", "/api/updates/apt/apply"}, {"POST", "/api/updates/apt/stop"}} {
		if rec := operator.do(r.method, r.path, map[string]any{}); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as operator: %d", r.method, r.path, rec.Code)
		}
	}
}

func TestSanitizeApt(t *testing.T) {
	t.Parallel()
	if sanitizeApt(nil) {
		t.Error("nil is a state")
	}
	long := strings.Repeat("a", 1000) + "\x1b[31m"
	st := &agentv1.AptState{Supported: true, Upgradable: 1, Security: 9, Packages: []*agentv1.AptPackage{{Name: long, OldVersion: "1\x00", NewVersion: long}}}
	for range 500 {
		st.Packages = append(st.Packages, &agentv1.AptPackage{Name: "p"})
	}
	if !sanitizeApt(st) {
		t.Fatal("not accepted")
	}
	if len(st.Packages) != maxAptPackages {
		t.Errorf("packages = %d", len(st.Packages))
	}
	if len(st.Packages[0].Name) > maxTextBytes || strings.ContainsRune(st.Packages[0].OldVersion, 0) || strings.ContainsRune(st.Packages[0].NewVersion, 0x1b) {
		t.Errorf("texts were not cleaned: %q %q", st.Packages[0].Name[:10], st.Packages[0].OldVersion)
	}
	// The total cannot be below what is listed, and the security count cannot be above it.
	if st.Upgradable != maxAptPackages || st.Security != 9 {
		t.Errorf("counts = %d, %d", st.Upgradable, st.Security)
	}
	// A machine without apt carries nothing else.
	none := &agentv1.AptState{Supported: false, Upgradable: 5, RebootRequired: true, Packages: []*agentv1.AptPackage{{Name: "x"}}}
	if !sanitizeApt(none) || none.Upgradable != 0 || none.RebootRequired || len(none.Packages) != 0 {
		t.Errorf("unsupported = %+v", none)
	}
}

// The maintenance window of the update settings is read for the apply: the page
// is told whether it is open, and nothing is blocked either way.
func TestAptStatusCarriesTheMaintenanceWindow(t *testing.T) {
	t.Parallel()
	h, _ := startRolloutHub(t, func(c *config.Config) { c.Updates.Apply = true })
	admin := newAPI(t, h, auth.RoleAdmin)
	if st := getApt(t, admin); st.Window != nil {
		t.Fatalf("a window before one was set: %+v", st.Window)
	}
	// A window that opens in two hours, then one that is open now.
	now := time.Now()
	closedFrom, closedTo := now.Add(2*time.Hour).Format("15:04"), now.Add(3*time.Hour).Format("15:04")
	if _, err := h.updates.SetSettings(context.Background(), "admin", update.Settings{Mode: update.ModeAutomatic, Channel: update.Alpha, WindowStart: closedFrom, WindowEnd: closedTo}); err != nil {
		t.Fatal(err)
	}
	st := getApt(t, admin)
	if st.Window == nil || st.Window.Start != closedFrom || st.Window.End != closedTo || st.Window.Open {
		t.Fatalf("window = %+v", st.Window)
	}
	openFrom, openTo := now.Add(-time.Hour).Format("15:04"), now.Add(time.Hour).Format("15:04")
	if _, err := h.updates.SetSettings(context.Background(), "admin", update.Settings{Mode: update.ModeAutomatic, Channel: update.Alpha, WindowStart: openFrom, WindowEnd: openTo}); err != nil {
		t.Fatal(err)
	}
	if st := getApt(t, admin); st.Window == nil || !st.Window.Open {
		t.Fatalf("window = %+v", st.Window)
	}
}
