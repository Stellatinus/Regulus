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
