package hub

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/CodexCircle/Regulus/internal/agent"
	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/dbmigrate"
	"github.com/CodexCircle/Regulus/internal/localstatus"
	"github.com/CodexCircle/Regulus/internal/storage"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

// A switch made by the command line while the hub was stopped is written to
// the audit log at the next start, once (#944).
func TestDatabaseMoveByTheCommandIsRecordedAtTheNextStart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	rec := dbmigrate.MoveRecord{From: "SQLite (regulus.db in /old)", To: "PostgreSQL (regulus@db:5432/regulus)",
		Action: "switch", By: "regulus db migrate"}
	if err := dbmigrate.WriteMoveRecord(dir, rec); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.DataDir = dir
	cfg.BuiltinAgent = false
	h := startHubIn(t, cfg)
	if !auditWith(t, h, auth.EventDatabaseMoved, auth.SystemActor) {
		t.Error("database_moved was not recorded with the system as actor")
	}
	if _, ok := dbmigrate.ReadMoveRecord(dir); ok {
		t.Error("the move record is still there after it was recorded")
	}
	if _, err := os.Stat(filepath.Join(dir, dbmigrate.MoveRecordFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the move record file is still there: %v", err)
	}
}

func TestMaintenanceGuardRefusesChangesOnly(t *testing.T) {
	t.Parallel()
	on := true
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := maintenanceGuard(func() bool { return on }, ok)
	for _, c := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/api/agents", 204},
		{"GET", "/api/database", 204},
		{"PUT", "/api/layout", 503},
		{"POST", "/api/auth/login", 503},
		{"DELETE", "/api/agents/x", 503},
		{"POST", "/api/database/migration/cancel", 204},
		{"POST", "/api/database/migration/switch", 204},
		{"POST", "/api/account/reauth", 204},
		{"POST", "/api/auth/logout", 204},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != c.want {
			t.Errorf("%s %s = %d, want %d", c.method, c.path, rec.Code, c.want)
		}
		if rec.Code == 503 && !strings.Contains(rec.Body.String(), `"code":"maintenance"`) {
			t.Errorf("%s %s: body %s", c.method, c.path, rec.Body)
		}
	}
	on = false
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/layout", nil))
	if rec.Code != 204 {
		t.Errorf("out of maintenance: %d", rec.Code)
	}
}

// An agent connected through the real agent loop is dropped when the hub
// goes into maintenance, cannot come back during it, and reconnects by
// itself when it ends.
func TestAgentsReconnectAfterMaintenance(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	conn, err := h.AgentConn()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = agent.Run(ctx, conn, agent.Options{Version: "9.9.9", ID: "agent-maint", Log: quiet(), MinBackoff: 20 * time.Millisecond, MaxBackoff: 50 * time.Millisecond})
	}()
	t.Cleanup(func() { cancel(); <-done })

	waitFor := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting: %s", what)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitFor("the agent connects", func() bool { return h.agents.connected("agent-maint") })

	h.enterMaintenance()
	waitFor("the agent is dropped", func() bool { return !h.agents.connected("agent-maint") })
	time.Sleep(300 * time.Millisecond) // several retries of the agent
	if h.agents.connected("agent-maint") {
		t.Fatal("an agent connected during maintenance")
	}
	h.leaveMaintenance()
	waitFor("the agent reconnects by itself", func() bool { return h.agents.connected("agent-maint") })
	if h.InMaintenance() {
		t.Error("still in maintenance")
	}
}

// The checks refuse an unreachable target without putting the hub in
// maintenance, and the API asks for the permission.
func TestMigrationAPIRefusesAWrongTarget(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := newAPIWith(t, h, auth.RoleAdmin)
	bad := dbmigrate.Request{Target: dbmigrate.Target{Type: "postgres", Host: "127.0.0.1", Port: 1, Password: "hunter2", SSLMode: "disable"}}
	if h.cfg.Storage().IsPostgres() {
		bad = dbmigrate.Request{Target: dbmigrate.Target{Type: "sqlite"}}
		if err := os.WriteFile(storage.SQLitePath(h.cfg.DataDir), []byte("not a database"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rec := admin.do("POST", "/api/database/migration/check", bad)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"state":"fail"`) || strings.Contains(rec.Body.String(), "hunter2") {
		t.Fatalf("check: %d %s", rec.Code, rec.Body)
	}
	rec = admin.do("POST", "/api/database/migration", bad)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), codeMigrationChecksFailed) {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	if h.InMaintenance() {
		t.Fatal("a refused start put the hub in maintenance")
	}
	if rec := admin.do("POST", "/api/database/migration/switch", struct{}{}); rec.Code != http.StatusConflict {
		t.Errorf("switch without a copy: %d", rec.Code)
	}
	viewer := newAPIWith(t, h, auth.RoleOperator)
	if rec := viewer.do("GET", "/api/database/migration", nil); rec.Code != http.StatusForbidden {
		t.Errorf("operator: %d", rec.Code)
	}
}

// newAPIWith is newAPI with the migration routes and the maintenance guard.
func newAPIWith(t *testing.T, h *Hub, role auth.Role) *api {
	t.Helper()
	a := newAPIOnce(t, h, role)
	a.handler = NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Log: quiet(), Auth: h.auth, Version: h.version, Migration: h, Maintenance: h.InMaintenance})
	return a
}

// newAPIOnce sets up the admin once per hub and adds other roles after.
func newAPIOnce(t *testing.T, h *Hub, role auth.Role) *api {
	t.Helper()
	ctx := context.Background()
	if h.auth.SetupToken() != "" {
		return newAPI(t, h, role)
	}
	users, err := h.auth.Users(ctx)
	if err != nil || len(users) == 0 {
		t.Fatal(err)
	}
	admin := users[0]
	if _, err := h.auth.CreateUser(ctx, admin, "op1", "correct horse battery", role); err != nil {
		t.Fatal(err)
	}
	_, session, _, err := h.auth.Login(ctx, "1.1.1.1", "op1", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	return &api{t: t, cookie: &http.Cookie{Name: auth.CookieName, Value: session}}
}

// The whole move inside a running hub, to the other backend: maintenance,
// copy, verification, the prepared switch, and the switch itself.
func TestMigrationInARunningHub(t *testing.T) {
	t.Parallel()
	if !storagetest.Postgres() {
		t.Skip("set " + storagetest.EnvURL + " to run")
	}
	t.Run("from postgres", func(t *testing.T) { migrateRunningHub(t, startRemoteHub(t)) })
	t.Run("from sqlite", func(t *testing.T) {
		cfg := config.Default()
		cfg.BuiltinAgent = false
		cfg.Database.Host = keepSQLite
		migrateRunningHub(t, startHubWithConfig(t, cfg))
	})
}

func migrateRunningHub(t *testing.T, h *Hub) {
	admin := newAPIWith(t, h, auth.RoleAdmin)
	var req dbmigrate.Request
	if h.cfg.Storage().IsPostgres() {
		req.Target = dbmigrate.Target{Type: "sqlite"}
	} else {
		req.Target = dbmigrate.TargetOf(storagetest.Config(t, t.TempDir()))
	}
	rec := admin.do("POST", "/api/database/migration", req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	if !h.InMaintenance() {
		t.Fatal("not in maintenance during the copy")
	}
	if rec := admin.do("PUT", "/api/layout", map[string]any{}); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("a change during maintenance: %d", rec.Code)
	}
	var st dbmigrate.Status
	deadline := time.Now().Add(30 * time.Second)
	for {
		rec := admin.do("GET", "/api/database/migration", nil)
		if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		if st.Phase != dbmigrate.PhaseRunning || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st.Phase != dbmigrate.PhaseVerified || st.Result == nil || st.Result.Rows == 0 || !st.Maintenance {
		t.Fatalf("status = %+v", st)
	}
	// The console's way in sees the same.
	var local dbmigrate.Status
	if err := localstatus.Call(context.Background(), h.cfg.DataDir, "GET", localstatus.MigrationPath, nil, &local); err != nil || local.Phase != dbmigrate.PhaseVerified {
		t.Errorf("local: %+v %v", local, err)
	}

	rec = admin.do("POST", "/api/database/migration/switch", struct{}{})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), dbmigrate.SwitchCommand) {
		t.Fatalf("switch: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), req.Target.Password) && req.Target.Password != "" {
		t.Error("the password is in the status")
	}
	env := filepath.Join(t.TempDir(), "regulus.env")
	p, err := dbmigrate.ApplyPending(context.Background(), h.cfg.DataDir, env)
	if err != nil {
		t.Fatal(err)
	}
	if p.PreparedBy != "admin" {
		t.Errorf("prepared by %q", p.PreparedBy)
	}
	b, _ := os.ReadFile(env)
	if !strings.Contains(string(b), "REGULUS_DATABASE_TYPE="+req.Target.Config("").Type) {
		t.Errorf("env:\n%s", b)
	}
	// Giving up afterwards leaves maintenance.
	if rec := admin.do("POST", "/api/database/migration/cancel", struct{}{}); rec.Code != 200 {
		t.Fatalf("cancel: %d", rec.Code)
	}
	if h.InMaintenance() {
		t.Error("still in maintenance after cancel")
	}
	events := auditEvents(t, h)
	for _, e := range []string{auth.EventDatabaseMigrationStarted, auth.EventDatabaseMigrationVerified, auth.EventDatabaseSwitchPrepared, auth.EventDatabaseMigrationCancelled} {
		if !contains(events, e) {
			t.Errorf("no %s in the audit log %v", e, events)
		}
	}
}
