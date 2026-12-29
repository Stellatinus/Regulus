package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/storage"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

type dbCheckAnswer struct {
	storage.Inspection
	CheckedAt string `json:"checked_at"`
}

// POST /api/database/check runs the checks now, on the backend the tests run
// on (SQLite, or PostgreSQL when REGULUS_TEST_DATABASE_URL is set), and lists
// each with its result, without anything that identifies or opens the database.
func TestDatabaseCheckAPI(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)

	rec := admin.do("POST", "/api/database/check", struct{}{})
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("check: %d %s", rec.Code, rec.Body)
	}
	var got dbCheckAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	wantEngine, wantName := storage.TypeSQLite, "SQLite"
	if storagetest.Postgres() {
		wantEngine, wantName = storage.TypePostgres, "PostgreSQL"
	}
	by := map[string]storage.CheckResult{}
	var ids []string
	for _, c := range got.Checks {
		by[c.ID] = c
		ids = append(ids, c.ID)
	}
	if !got.OK || got.Engine != wantEngine || got.CheckedAt == "" || strings.Join(ids, ",") != "engine,reachable,version,privileges,migrations,tls" {
		t.Fatalf("answer = %s", rec.Body)
	}
	if by["engine"].Value != wantName || by["reachable"].Status != "ok" || by["version"].Status != "ok" || by["version"].Value == "" {
		t.Errorf("checks = %+v", by)
	}
	if m := by["migrations"]; m.Status != "ok" || m.Args["applied"] == "" || m.Args["applied"] != m.Args["known"] {
		t.Errorf("migrations = %+v", m)
	}
	if storagetest.Postgres() {
		if by["privileges"].Status != "ok" || by["tls"].Value == "" {
			t.Errorf("postgres checks = %+v", by)
		}
	} else if by["privileges"].Status != "not_applicable" || by["tls"].Status != "not_applicable" {
		t.Errorf("sqlite checks = %+v", by)
	}

	// Nothing that identifies or opens the database is in the answer.
	st := h.cfg.Storage()
	for _, secret := range []string{h.cfg.DataDir, st.Password, st.Host, st.User, "postgres://"} {
		if secret != "" && strings.Contains(rec.Body.String(), secret) {
			t.Errorf("the answer contains %q: %s", secret, rec.Body)
		}
	}

	// A check needs settings.view, which an operator does not have, and a body
	// of JSON.
	op := newAPI(t, startRemoteHub(t), auth.RoleOperator)
	if rec := op.do("POST", "/api/database/check", struct{}{}); rec.Code != http.StatusForbidden {
		t.Errorf("operator: %d", rec.Code)
	}
	if rec := admin.do("POST", "/api/database/check", map[string]any{"x": 1}); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown field: %d", rec.Code)
	}

	// One at a time.
	h.dbChecking.Store(true)
	rec = admin.do("POST", "/api/database/check", struct{}{})
	h.dbChecking.Store(false)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"database_check_busy"`) || rec.Header().Get("Retry-After") == "" {
		t.Errorf("a second check: %d %s", rec.Code, rec.Body)
	}

	// A hub without the check answers 404.
	admin.handler = NewHandler(Deps{UI: fstest.MapFS{}, Log: quiet(), Auth: h.auth})
	if rec := admin.do("POST", "/api/database/check", struct{}{}); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"database_check_unavailable"`) {
		t.Errorf("no check: %d %s", rec.Code, rec.Body)
	}
}

type fakeDatabaseCheck struct{ cfg storage.Config }

func (f fakeDatabaseCheck) CheckDatabase(ctx context.Context) (storage.Inspection, bool) {
	return storage.Inspect(ctx, f.cfg), false
}

// The check reports a failure as a code, and still answers 200: the call worked,
// the database did not.
func TestDatabaseCheckReportsAFailureAsACode(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	// A database that does not answer, with settings that would be secrets.
	admin.handler = NewHandler(Deps{UI: fstest.MapFS{}, Log: quiet(), Auth: h.auth, DatabaseCheck: fakeDatabaseCheck{storage.Config{
		Type: storage.TypePostgres, DataDir: t.TempDir(), Host: "127.0.0.1", Port: 1, Name: "secretdb", User: "secretuser", Password: "hunter2", SSLMode: "disable",
	}}})

	rec := admin.do("POST", "/api/database/check", struct{}{})
	if rec.Code != http.StatusOK {
		t.Fatalf("check: %d %s", rec.Code, rec.Body)
	}
	var got dbCheckAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.OK || got.Checks[1].ID != "reachable" || got.Checks[1].Status != "failed" || got.Checks[1].Code != storage.ProblemUnreachable {
		t.Errorf("answer = %s", rec.Body)
	}
	for _, secret := range []string{"hunter2", "secretdb", "secretuser", "127.0.0.1", "refused"} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Errorf("the answer contains %q: %s", secret, rec.Body)
		}
	}
}
