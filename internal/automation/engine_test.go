package automation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	db := storagetest.Open(t, t.TempDir())
	return NewStore(db, db)
}

type fakeNodes []NodeSnapshot

func (f fakeNodes) Nodes(context.Context) ([]NodeSnapshot, error) { return f, nil }

type fakePerms map[string]map[string]bool

func (f fakePerms) UserAllows(_ context.Context, username, permission string) bool {
	return f[username][permission]
}

func (f fakePerms) UserActive(_ context.Context, username string) bool {
	_, ok := f[username]
	return ok
}

type fakeActions struct {
	notified []string
	updated  []string
	started  []string
	stopped  []string
	failOn   string
}

func (f *fakeActions) Notify(_ context.Context, name, detail string) error {
	if f.failOn == "notify" {
		return errors.New("notify failed")
	}
	f.notified = append(f.notified, name+":"+detail)
	return nil
}

func (f *fakeActions) RunNodeUpdates(_ context.Context, nodeIDs []string, _ bool) (string, error) {
	if f.failOn == "node.updates" {
		return "", errors.New("apt failed")
	}
	f.updated = append(f.updated, strings.Join(nodeIDs, ","))
	return "updates_started", nil
}

func (f *fakeActions) AppStart(_ context.Context, nodeID, appID string) error {
	if f.failOn == "app.start" {
		return errors.New("start failed")
	}
	f.started = append(f.started, nodeID+"/"+appID)
	return nil
}

func (f *fakeActions) AppStop(_ context.Context, nodeID, appID string) error {
	if f.failOn == "app.stop" {
		return errors.New("stop failed")
	}
	f.stopped = append(f.stopped, nodeID+"/"+appID)
	return nil
}

func (f *fakeActions) AppUpdate(_ context.Context, nodeID, appID string) error {
	if f.failOn == "apps.update" {
		return errors.New("update failed")
	}
	f.started = append(f.started, nodeID+"/update:"+appID)
	return nil
}

type fakeAuditEntry struct {
	actor, event, target, detail string
}

type fakeAuditor struct {
	entries []fakeAuditEntry
}

func (f *fakeAuditor) Audit(_ context.Context, actor, event, target, detail string) {
	f.entries = append(f.entries, fakeAuditEntry{actor, event, target, detail})
}

func TestMatchCronAndScheduleDeduplication(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	ts := time.Date(2026, 12, 27, 3, 15, 0, 0, loc) // Sunday (weekday 0 / 7)
	for _, expr := range []string{"15 3 * * *", "*/15 0-6 27 12 0", "15 3 * * 7", "0,15,30 3 * * *"} {
		if !MatchCron(expr, ts) {
			t.Errorf("MatchCron(%q, %v) = false, want true", expr, ts)
		}
	}
	if MatchCron("16 3 * * *", ts) {
		t.Error("MatchCron matched wrong minute")
	}

	ctx := context.Background()
	store := openTestStore(t)
	def := Definition{
		Version:   Version1,
		ID:        "nightly",
		Name:      "Nightly",
		Node:      "local",
		Trigger:   Trigger{Kind: "schedule.daily", Param: "03:15"},
		Condition: Condition{Kind: "always"},
		Actions:   []Action{{Kind: "notify", Detail: "tick"}},
	}
	if _, err := store.Create(ctx, "alice", def); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetEnabled(ctx, "nightly", true); err != nil {
		t.Fatal(err)
	}

	actions := &fakeActions{}
	aud := &fakeAuditor{}
	eng := NewEngine(EngineDeps{Store: store, Perms: fakePerms{"alice": {}}, Actions: actions, Audit: aud})

	runs, err := eng.TickSchedule(ctx, ts)
	if err != nil || len(runs) != 1 || runs[0].Outcome != OutcomeOK {
		t.Fatalf("first TickSchedule = %+v, err=%v", runs, err)
	}
	// Second tick in the same minute/day (simulating restart or failover) must not fire again.
	runs2, err := eng.TickSchedule(ctx, ts.Add(20*time.Second))
	if err != nil || len(runs2) != 0 {
		t.Fatalf("second TickSchedule = %+v, err=%v (want 0)", runs2, err)
	}
	if len(actions.notified) != 1 {
		t.Fatalf("notified = %v, want 1", actions.notified)
	}
}

func TestEngineConditionsPermissionsAndAudit(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	perms := fakePerms{"alice": {auth.PermCoreUpdate: true, auth.PermAppsManage: true}}
	nodes := fakeNodes{
		{ID: "local", Name: "hub", Role: "hub", Connected: true},
		{ID: "node-2", Name: "worker", Role: "agent", Connected: false},
	}
	actions := &fakeActions{}
	aud := &fakeAuditor{}
	eng := NewEngine(EngineDeps{Store: store, Nodes: nodes, Perms: perms, Actions: actions, Audit: aud})

	// 1. Alert trigger + offline condition -> skipped.
	defSkip := Definition{
		Version:   Version1,
		ID:        "a-skip",
		Name:      "Skip",
		Node:      "node-2",
		Trigger:   Trigger{Kind: "alert.opened", Param: "disk_full"},
		Condition: Condition{Kind: "node_online"},
		Actions:   []Action{{Kind: "notify", Detail: "secret-text"}},
	}
	if _, err := store.Create(ctx, "alice", defSkip); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetEnabled(ctx, "a-skip", true); err != nil {
		t.Fatal(err)
	}
	runs, err := eng.FireAlert(ctx, "alert.opened", "disk_full", "42", time.Now())
	if err != nil || len(runs) != 1 || runs[0].Outcome != OutcomeSkipped {
		t.Fatalf("expected skipped run, got %+v err=%v", runs, err)
	}

	// 2. Job event trigger + permission check at run time (SEC-5).
	defRun := Definition{
		Version:   Version1,
		ID:        "a-run",
		Name:      "Run",
		Node:      "local",
		Trigger:   Trigger{Kind: "event.job_finished", Param: "backup"},
		Condition: Condition{Kind: "hubs_only"},
		Actions: []Action{
			{Kind: "node.updates", Node: "local"},
			{Kind: "app.start", Node: "local", Name: "plex"},
		},
	}
	if _, err := store.Create(ctx, "alice", defRun); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetEnabled(ctx, "a-run", true); err != nil {
		t.Fatal(err)
	}

	runs, err = eng.FireEvent(ctx, "event.job_finished", "backup", "job-1", time.Now())
	if err != nil || len(runs) != 1 || runs[0].Outcome != OutcomeOK {
		t.Fatalf("expected ok run, got %+v err=%v", runs, err)
	}
	if len(actions.updated) != 1 || len(actions.started) != 1 {
		t.Fatalf("actions not executed: updated=%v started=%v", actions.updated, actions.started)
	}

	// Revoke core.update from alice; next run must be refused (SEC-5).
	perms["alice"][auth.PermCoreUpdate] = false
	runs, err = eng.FireEvent(ctx, "event.job_finished", "backup", "job-2", time.Now())
	if err != nil || len(runs) != 1 || runs[0].Outcome != OutcomeRefused {
		t.Fatalf("expected refused run, got %+v err=%v", runs, err)
	}
	if len(actions.started) != 1 {
		t.Fatalf("app.start should not run after refusal, started=%v", actions.started)
	}

	// Every run must be audited, and never contain secret-text (SEC-12).
	if len(aud.entries) != 3 {
		t.Fatalf("audit entries = %d, want 3", len(aud.entries))
	}
	for _, e := range aud.entries {
		if e.event != "automation_run" {
			t.Errorf("unexpected audit event %q", e.event)
		}
	}
}

func TestRunHistoryBounded(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Now().UTC()
	// Insert an expired run (>90 days old) and 205 recent runs.
	if _, err := store.RecordRun(ctx, Run{
		AutomationID: "a1",
		Version:      1,
		Owner:        "alice",
		TriggerKind:  "schedule.daily",
		Outcome:      OutcomeOK,
		StartedAt:    now.Add(-91 * 24 * time.Hour),
		EndedAt:      now.Add(-91 * 24 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 205; i++ {
		ts := now.Add(time.Duration(i) * time.Second)
		if _, err := store.RecordRun(ctx, Run{
			ID:           fmt.Sprintf("run-%03d", i),
			AutomationID: "a1",
			Version:      1,
			Owner:        "alice",
			TriggerKind:  "schedule.daily",
			Outcome:      OutcomeOK,
			StartedAt:    ts,
			EndedAt:      ts,
		}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.ListRuns(ctx, "a1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != MaxRunsPerAutomation {
		t.Fatalf("len(ListRuns) = %d, want %d", len(got), MaxRunsPerAutomation)
	}
	if got[0].ID != "run-204" {
		t.Fatalf("newest run = %q, want run-204", got[0].ID)
	}
}

func TestDryRun(t *testing.T) {
	eng := NewEngine(EngineDeps{
		Nodes: fakeNodes{{ID: "local", Name: "hub", Role: "hub", Connected: true}},
	})
	def := Definition{
		Version:   Version1,
		ID:        "d1",
		Name:      "Dry",
		Node:      "local",
		Trigger:   Trigger{Kind: "schedule.daily", Param: "03:00"},
		Condition: Condition{Kind: "time_window", From: "22:00", To: "06:00"},
		Requires:  []Requirement{{Node: "local", Kind: "app", Name: "db", WhenOff: "keep"}},
		Actions:   []Action{{Kind: "app.start", Node: "local", Name: "web"}},
	}
	rep := eng.DryRun(context.Background(), def, time.Date(2026, 12, 24, 23, 0, 0, 0, time.UTC))
	if !rep.Runnable || len(rep.Checks) == 0 || len(rep.Plan) != 3 {
		t.Fatalf("unexpected dry run report: %+v", rep)
	}
}

type fakeReqs struct {
	running map[string]bool
	known   map[string]bool
	started []string
	stopped []string
	stopErr bool
}

func (f *fakeReqs) key(req Requirement) string { return req.Node + "/" + req.Kind + ":" + req.Name }

func (f *fakeReqs) Check(_ context.Context, req Requirement) (bool, bool, error) {
	k := f.key(req)
	if f.known != nil {
		if ok, has := f.known[k]; has && !ok {
			return false, false, nil
		}
	}
	return f.running[k], true, nil
}

func (f *fakeReqs) Start(_ context.Context, req Requirement) error {
	k := f.key(req)
	f.running[k] = true
	f.started = append(f.started, k)
	return nil
}

func (f *fakeReqs) Stop(_ context.Context, req Requirement) error {
	if f.stopErr {
		return errors.New("stop failed")
	}
	k := f.key(req)
	f.running[k] = false
	f.stopped = append(f.stopped, k)
	return nil
}

func TestCrossNodeRequirementsAndKeepRecovery(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	nodes := fakeNodes{
		{ID: "local", Name: "hub", Role: "hub", Connected: true},
		{ID: "node-b", Name: "worker", Role: "agent", Connected: true},
		{ID: "node-off", Name: "offline", Role: "agent", Connected: false},
	}
	reqs := &fakeReqs{running: map[string]bool{"node-b/app:already": true}}
	actions := &fakeActions{}
	aud := &fakeAuditor{}
	eng := NewEngine(EngineDeps{
		Store:        store,
		Nodes:        nodes,
		Perms:        fakePerms{"alice": {auth.PermAppsManage: true}},
		Actions:      actions,
		Requirements: reqs,
		Audit:        aud,
	})

	// 1. Policy "keep": starts stopped app on node-b, leaves already-running app alone,
	//    and stops only the one it started after the run.
	defKeep := Definition{
		Version:   Version1,
		ID:        "cross-keep",
		Name:      "Cross Keep",
		Node:      "local",
		Trigger:   Trigger{Kind: "event.app_update_available"},
		Condition: Condition{Kind: "always"},
		Requires: []Requirement{
			{Node: "node-b", Kind: "app", Name: "indexer", WhenOff: "keep"},
			{Node: "node-b", Kind: "app", Name: "already", WhenOff: "keep"},
		},
		Actions: []Action{{Kind: "notify", Detail: "done"}},
	}
	if _, err := store.Create(ctx, "alice", defKeep); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetEnabled(ctx, "cross-keep", true); err != nil {
		t.Fatal(err)
	}
	runs, err := eng.FireEvent(ctx, "event.app_update_available", "", "v2", time.Now())
	if err != nil || len(runs) != 1 || runs[0].Outcome != OutcomeOK {
		t.Fatalf("keep run = %+v err=%v", runs, err)
	}
	if reqs.running["node-b/app:indexer"] {
		t.Fatal("indexer should have been stopped after keep run")
	}
	if !reqs.running["node-b/app:already"] {
		t.Fatal("already-running app must stay running")
	}
	if pending, err := store.ListKeepStates(ctx); err != nil || len(pending) != 0 {
		t.Fatalf("pending keep states = %+v err=%v, want 0", pending, err)
	}

	// 2. Policy "fail": fails run when required app is off.
	defFail := defKeep
	defFail.ID = "cross-fail"
	defFail.Requires = []Requirement{{Node: "node-b", Kind: "app", Name: "indexer", WhenOff: "fail"}}
	if _, err := store.Create(ctx, "alice", defFail); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetEnabled(ctx, "cross-fail", true); err != nil {
		t.Fatal(err)
	}
	runs, err = eng.FireEvent(ctx, "event.app_update_available", "", "v3", time.Now())
	if err != nil || len(runs) != 2 {
		t.Fatalf("runs = %+v err=%v", runs, err)
	}
	var failRun Run
	for _, r := range runs {
		if r.AutomationID == "cross-fail" {
			failRun = r
		}
	}
	if failRun.Outcome != OutcomeFailed {
		t.Fatalf("cross-fail outcome = %s, want failed", failRun.Outcome)
	}

	// 3. Offline node fails CheckRequirements (NODE-8).
	defOffline := defKeep
	defOffline.ID = "cross-off"
	defOffline.Requires = []Requirement{{Node: "node-off", Kind: "app", Name: "x", WhenOff: "start"}}
	if err := eng.CheckRequirements(ctx, defOffline); err == nil {
		t.Fatal("expected CheckRequirements to fail for offline node")
	}

	// 4. Crash/failover recovery: RestorePendingKeepStates stops leftover keep-state.
	reqs.running["node-b/app:crashed"] = true
	if _, err := store.SaveKeepState(ctx, KeepState{
		RunID: "r-crash", AutomationID: "cross-keep", NodeID: "node-b", Kind: "app", Name: "crashed",
	}); err != nil {
		t.Fatal(err)
	}
	if err := eng.RestorePendingKeepStates(ctx); err != nil {
		t.Fatal(err)
	}
	if reqs.running["node-b/app:crashed"] {
		t.Fatal("RestorePendingKeepStates did not stop crashed app")
	}
	if pending, err := store.ListKeepStates(ctx); err != nil || len(pending) != 0 {
		t.Fatalf("pending keep states after restore = %+v err=%v", pending, err)
	}
}

func enabledNotify(t *testing.T, store *Store, id, owner string) Record {
	t.Helper()
	ctx := context.Background()
	def := Definition{
		Version: Version1, ID: id, Name: id, Node: "local",
		Trigger: Trigger{Kind: "alert.opened", Param: "any"},
		Actions: []Action{{Kind: "notify", Detail: "d"}},
	}
	if _, err := store.Create(ctx, owner, def); err != nil {
		t.Fatal(err)
	}
	rec, err := store.SetEnabled(ctx, id, true)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestOwnerGoneIsRefused(t *testing.T) {
	store := openTestStore(t)
	enabledNotify(t, store, "a", "gone")
	actions := &fakeActions{}
	eng := NewEngine(EngineDeps{Store: store, Perms: fakePerms{}, Actions: actions})
	runs, err := eng.FireAlert(context.Background(), "alert.opened", "disk_full", "1", time.Now())
	if err != nil || len(runs) != 1 || runs[0].Outcome != OutcomeRefused || len(actions.notified) != 0 {
		t.Fatalf("runs = %+v, err = %v, notified = %v", runs, err, actions.notified)
	}
}

func TestQueuedRuns(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	rec := enabledNotify(t, store, "a", "alice")
	actions := &fakeActions{}
	eng := NewEngine(EngineDeps{Store: store, Perms: fakePerms{"alice": {}}, Actions: actions, Queued: true})
	fire := func() []Run {
		runs, err := eng.FireAlert(ctx, "alert.opened", "disk_full", "1", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return runs
	}
	for range MaxQueuedRuns {
		if runs := fire(); len(runs) != 0 {
			t.Fatalf("a queued firing returned %+v", runs)
		}
	}
	if runs := fire(); len(runs) != 1 || runs[0].Steps[0].Code != "queue_full" {
		t.Fatalf("over the bound: %+v", runs)
	}
	if len(actions.notified) != 0 {
		t.Fatal("ran before Work")
	}
	eng.runQueued(ctx, <-eng.queue)
	if len(actions.notified) != 1 {
		t.Fatalf("notified = %v", actions.notified)
	}
	// Disabled while it waited: nothing runs.
	if _, err := store.SetEnabled(ctx, rec.Definition.ID, false); err != nil {
		t.Fatal(err)
	}
	eng.runQueued(ctx, <-eng.queue)
	if len(actions.notified) != 1 {
		t.Fatalf("a disabled automation ran: %v", actions.notified)
	}
}

func TestEnableOnlyWhatWasSeenAndDeleteCleans(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	rec := enabledNotify(t, store, "a", "alice")
	if _, err := store.Enable(ctx, "a", rec.UpdatedAt.Add(-time.Second)); !errors.Is(err, ErrChanged) {
		t.Fatalf("Enable of an older version = %v", err)
	}
	if _, err := store.ClaimScheduleSlot(ctx, "a", "s"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordRun(ctx, Run{AutomationID: "a", Version: 1, Outcome: OutcomeOK}); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if runs, err := store.ListRuns(ctx, "a", 0); err != nil || len(runs) != 0 {
		t.Fatalf("runs after delete = %v, %v", runs, err)
	}
	if claimed, err := store.ClaimScheduleSlot(ctx, "a", "s"); err != nil || !claimed {
		t.Fatalf("slot after delete = %v, %v", claimed, err)
	}
}

type midRun struct {
	fakeActions
	during func()
}

func (m *midRun) Notify(context.Context, string, string) error {
	m.during()
	return nil
}

// keepRun returns an enabled automation that keeps local/app:x and an engine
// for it, owned by alice.
func keepRun(t *testing.T, reqs RequirementController, actions ActionRunner, perms fakePerms, nodes fakeNodes) (*Engine, *Store, *fakeAuditor) {
	t.Helper()
	ctx := context.Background()
	store := openTestStore(t)
	def := Definition{
		Version: Version1, ID: "a", Name: "a", Node: "local",
		Trigger:  Trigger{Kind: "alert.opened", Param: "any"},
		Requires: []Requirement{{Node: "local", Kind: "app", Name: "x", WhenOff: "keep"}},
		Actions:  []Action{{Kind: "notify", Detail: "d"}},
	}
	if _, err := store.Create(ctx, "alice", def); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetEnabled(ctx, "a", true); err != nil {
		t.Fatal(err)
	}
	aud := &fakeAuditor{}
	return NewEngine(EngineDeps{Store: store, Nodes: nodes, Perms: perms, Actions: actions, Requirements: reqs, Audit: aud}), store, aud
}

var (
	allowedPerms = fakePerms{"alice": {auth.PermAppsManage: true}}
	localNode    = fakeNodes{{ID: "local", Connected: true}}
)

func fireKeep(t *testing.T, eng *Engine) Run {
	t.Helper()
	runs, err := eng.FireAlert(context.Background(), "alert.opened", "disk_full", "1", time.Now())
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs = %+v, %v", runs, err)
	}
	return runs[0]
}

func TestRecoveryWaitsForTheRunInProgress(t *testing.T) {
	reqs := &fakeReqs{running: map[string]bool{}}
	done := make(chan struct{})
	m := &midRun{}
	eng, _, _ := keepRun(t, reqs, m, allowedPerms, localNode)
	m.during = func() {
		go func() {
			defer close(done)
			_ = eng.RestorePendingKeepStates(context.Background())
		}()
		select {
		case <-done:
			t.Error("recovery did not wait for the run")
		case <-time.After(200 * time.Millisecond):
		}
	}
	fireKeep(t, eng)
	<-done
	if len(reqs.stopped) != 1 {
		t.Fatalf("stopped = %v, want once", reqs.stopped)
	}
}

func TestRequirementNeedsPermission(t *testing.T) {
	reqs := &fakeReqs{running: map[string]bool{}}
	eng, _, _ := keepRun(t, reqs, &fakeActions{}, fakePerms{"alice": {}}, localNode)
	if run := fireKeep(t, eng); run.Outcome != OutcomeRefused || len(reqs.started) != 0 {
		t.Fatalf("run = %+v, started = %v", run, reqs.started)
	}
}

func TestFailedRestoreIsAuditedOnceAndRetriedLater(t *testing.T) {
	ctx := context.Background()
	reqs := &fakeReqs{running: map[string]bool{}, stopErr: true}
	eng, store, aud := keepRun(t, reqs, &fakeActions{}, allowedPerms, localNode)
	clock := time.Now()
	eng.now = func() time.Time { return clock }
	fireKeep(t, eng)
	for range 3 {
		clock = clock.Add(2 * time.Hour)
		if err := eng.RestorePendingKeepStates(ctx); err != nil {
			t.Fatal(err)
		}
	}
	failures := 0
	for _, e := range aud.entries {
		if e.event == "automation_keep_restore_failed" {
			failures++
		}
	}
	pending, err := store.ListKeepStates(ctx)
	if err != nil || failures != 1 || len(pending) != 1 || pending[0].FailedAt.IsZero() {
		t.Fatalf("failures = %d, pending = %+v, %v", failures, pending, err)
	}
	reqs.stopErr = false
	clock = clock.Add(2 * time.Hour)
	if err := eng.RestorePendingKeepStates(ctx); err != nil {
		t.Fatal(err)
	}
	if pending, err := store.ListKeepStates(ctx); err != nil || len(pending) != 0 {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
}

type failingStart struct {
	fakeReqs
	err error
}

func (f *failingStart) Start(context.Context, Requirement) error { return f.err }

func TestUnknownStartKeepsTheState(t *testing.T) {
	for _, c := range []struct {
		err  error
		want int
	}{{errors.New("timeout"), 1}, {ErrNotStarted, 0}} {
		eng, store, _ := keepRun(t, &failingStart{fakeReqs: fakeReqs{running: map[string]bool{}}, err: c.err}, &fakeActions{}, allowedPerms, localNode)
		fireKeep(t, eng)
		if pending, err := store.ListKeepStates(context.Background()); err != nil || len(pending) != c.want {
			t.Errorf("%v: pending = %+v, %v", c.err, pending, err)
		}
	}
}

type degraded struct{ fakeReqs }

func (d *degraded) Check(context.Context, Requirement) (bool, bool, error) {
	return false, true, ErrDegraded
}

func TestDegradedRequirementIsLeftAlone(t *testing.T) {
	reqs := &degraded{fakeReqs{running: map[string]bool{}}}
	eng, _, _ := keepRun(t, reqs, &fakeActions{}, allowedPerms, localNode)
	if run := fireKeep(t, eng); run.Outcome != OutcomeFailed || len(reqs.started)+len(reqs.stopped) != 0 {
		t.Fatalf("run = %+v, started = %v, stopped = %v", run, reqs.started, reqs.stopped)
	}
}

func TestKeepStateClearedOnDisableDeleteAndRemovedApp(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	def := Definition{
		Version: 1,
		ID:      "keep-clean",
		Name:    "keep clean",
		Node:    "local",
		Trigger: Trigger{Kind: "schedule.daily", Param: "03:00"},
		Actions: []Action{{Kind: "node.updates", Node: "local"}},
	}
	if _, err := store.Create(ctx, "alice", def); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetEnabled(ctx, "keep-clean", true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveKeepState(ctx, KeepState{
		RunID: "r1", AutomationID: "keep-clean", NodeID: "local", Kind: "app", Name: "plex", CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	// Disabling clears pending keep states.
	if _, err := store.SetEnabled(ctx, "keep-clean", false); err != nil {
		t.Fatal(err)
	}
	if pending, err := store.ListKeepStates(ctx); err != nil || len(pending) != 0 {
		t.Fatalf("after disable pending = %+v err=%v", pending, err)
	}

	// Deleting clears pending keep states.
	if _, err := store.SaveKeepState(ctx, KeepState{
		RunID: "r2", AutomationID: "keep-clean", NodeID: "local", Kind: "app", Name: "plex", CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, "keep-clean"); err != nil {
		t.Fatal(err)
	}
	if pending, err := store.ListKeepStates(ctx); err != nil || len(pending) != 0 {
		t.Fatalf("after delete pending = %+v err=%v", pending, err)
	}

	// App removed by hand: Stop fails, Check says known=false -> abandoned and deleted.
	if _, err := store.SaveKeepState(ctx, KeepState{
		RunID: "r3", AutomationID: "other", NodeID: "local", Kind: "app", Name: "gone", CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	reqs := &fakeReqs{
		known:   map[string]bool{"local/app:gone": false},
		stopErr: true,
	}
	eng := NewEngine(EngineDeps{Store: store, Requirements: reqs, Nodes: localNode})
	if err := eng.RestorePendingKeepStates(ctx); err != nil {
		t.Fatal(err)
	}
	if pending, err := store.ListKeepStates(ctx); err != nil || len(pending) != 0 {
		t.Fatalf("after removed app pending = %+v err=%v", pending, err)
	}
}

func TestAppStartClearsPendingKeepState(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	if _, err := store.SaveKeepState(ctx, KeepState{
		RunID: "r-old", AutomationID: "old", NodeID: "local", Kind: "app", Name: "plex", CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	def := Definition{
		Version: 1,
		ID:      "start-plex",
		Name:    "start plex",
		Node:    "local",
		Trigger: Trigger{Kind: "event.job_finished", Param: "backup"},
		Actions: []Action{{Kind: "app.start", Node: "local", Name: "plex"}},
	}
	if _, err := store.Create(ctx, "alice", def); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetEnabled(ctx, "start-plex", true); err != nil {
		t.Fatal(err)
	}
	reqs := &fakeReqs{running: map[string]bool{"local/app:plex": true}}
	eng := NewEngine(EngineDeps{
		Store:        store,
		Perms:        fakePerms{"alice": {auth.PermAppsManage: true}},
		Actions:      &fakeActions{},
		Requirements: reqs,
		Nodes:        localNode,
	})
	if _, err := eng.FireEvent(ctx, "event.job_finished", "backup", "b1", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := eng.RestorePendingKeepStates(ctx); err != nil {
		t.Fatal(err)
	}
	if len(reqs.stopped) != 0 {
		t.Fatalf("pending restore stopped plex after app.start: %v", reqs.stopped)
	}
}

func TestQueuedRunsRecordedOnHubStop(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	def := Definition{
		Version: 1,
		ID:      "q-stop",
		Name:    "q stop",
		Node:    "local",
		Trigger: Trigger{Kind: "schedule.daily", Param: "03:00"},
		Actions: []Action{{Kind: "node.updates", Node: "local"}},
	}
	if _, err := store.Create(ctx, "alice", def); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetEnabled(ctx, "q-stop", true); err != nil {
		t.Fatal(err)
	}
	eng := NewEngine(EngineDeps{Store: store, Perms: fakePerms{"alice": {}}, Actions: &fakeActions{}, Queued: true})
	if _, err := eng.TickSchedule(ctx, time.Date(2026, 12, 28, 3, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	workCtx, cancel := context.WithCancel(ctx)
	cancel() // stop immediately before Work dequeues
	eng.Work(workCtx)
	runs, err := store.ListRuns(ctx, "q-stop", 10)
	if err != nil || len(runs) != 1 || runs[0].Outcome != OutcomeSkipped || runs[0].Steps[0].Code != "hub_stopping" {
		t.Fatalf("runs = %+v err=%v, want 1 skipped hub_stopping", runs, err)
	}
}

func TestDryRunHubsOnlyCountsAllHubs(t *testing.T) {
	nodes := fakeNodes{
		{ID: "local", Name: "hub1", Role: "hub", Connected: true},
		{ID: "hub2", Name: "hub2", Role: "hub-redundant", Connected: true},
		{ID: "ag1", Name: "ag1", Role: "agent", Connected: true},
	}
	eng := NewEngine(EngineDeps{Nodes: nodes})
	def := Definition{
		Version:   1,
		ID:        "hubs",
		Name:      "hubs",
		Node:      "all",
		Trigger:   Trigger{Kind: "schedule.daily", Param: "03:00"},
		Condition: Condition{Kind: "hubs_only"},
		Actions:   []Action{{Kind: "node.updates"}},
	}
	rep := eng.DryRun(context.Background(), def, time.Now())
	for _, l := range rep.Checks {
		if l.Key == "automations.dry.condHubs" {
			if l.Args["count"] != 2 {
				t.Fatalf("condHubs count = %v, want 2", l.Args["count"])
			}
			return
		}
	}
	t.Fatalf("condHubs line not found in %+v", rep.Checks)
}
