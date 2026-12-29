package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/CodexCircle/Regulus/internal/apps"
	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/automation"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
	pluginstore "github.com/CodexCircle/Regulus/internal/store"
)

func TestAutomationsAPI(t *testing.T) {
	t.Parallel()
	db := storagetest.Open(t, t.TempDir())
	store := automation.NewStore(db, db)
	h := NewHandler(Deps{Automations: store})

	// POST /api/automations with invalid payload returns 400 with code.
	req := httptest.NewRequest(http.MethodPost, "/api/automations", bytes.NewBufferString(`{"version":2}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid definition, got %d: %s", rec.Code, rec.Body.String())
	}

	// POST /api/automations with valid payload saves draft (enabled=false).
	valid := `{"version":1,"id":"auto-1","name":"Nightly notify","enabled":true,"node":"all","trigger":{"kind":"schedule.daily","param":"03:00"},"condition":{"kind":"always"},"actions":[{"kind":"notify","detail":"hi"}]}`
	req = httptest.NewRequest(http.MethodPost, "/api/automations", bytes.NewBufferString(valid))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/automations = %d: %s", rec.Code, rec.Body.String())
	}
	var saved automation.Record
	if err := json.NewDecoder(rec.Body).Decode(&saved); err != nil {
		t.Fatalf("decode saved: %v", err)
	}
	if saved.Definition.Enabled {
		t.Fatal("POST /api/automations must force enabled=false")
	}

	// GET /api/automations lists the saved draft.
	req = httptest.NewRequest(http.MethodGet, "/api/automations", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/automations = %d", rec.Code)
	}
	var listResp struct {
		Automations []automation.Record `json:"automations"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&listResp); err != nil || len(listResp.Automations) != 1 {
		t.Fatalf("unexpected list response: %+v err=%v", listResp, err)
	}

	// DELETE /api/automations/{id} removes it.
	req = httptest.NewRequest(http.MethodDelete, "/api/automations/auto-1", nil)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/automations/auto-1 = %d", rec.Code)
	}
	if _, err := store.Get(context.Background(), "auto-1"); err == nil {
		t.Fatal("expected automation deleted")
	}
}

func automationBody(id, name string) map[string]any {
	return map[string]any{
		"version": 1, "id": id, "name": name, "node": "all",
		"trigger": map[string]any{"kind": "schedule.daily", "param": "03:00"},
		"actions": []any{map[string]any{"kind": "notify", "detail": "secret-looking text"}},
	}
}

// automationsHandler is the real router with authentication and the hub's store.
func automationsAs(t *testing.T, h *Hub, role auth.Role) *api {
	t.Helper()
	a := newAPIOnce(t, h, role)
	a.handler = NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Log: quiet(), Auth: h.auth, Automations: h.automations})
	return a
}

func TestAutomationsCreateUpdateAndAudit(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := automationsAs(t, h, auth.RoleAdmin)
	want := func(rec *httptest.ResponseRecorder, status int) {
		t.Helper()
		if rec.Code != status {
			t.Fatalf("status = %d, want %d: %s", rec.Code, status, rec.Body)
		}
	}
	want(admin.do("PUT", "/api/automations/auto-1", automationBody("auto-1", "n")), http.StatusNotFound)
	want(admin.do("POST", "/api/automations", automationBody("auto-1", "n")), http.StatusOK)
	want(admin.do("POST", "/api/automations", automationBody("auto-1", "other")), http.StatusConflict)
	want(admin.do("PUT", "/api/automations/auto-1", automationBody("auto-1", "renamed")), http.StatusOK)
	want(admin.do("DELETE", "/api/automations/auto-1", struct{}{}), http.StatusOK)

	rows, err := h.db.QueryContext(context.Background(), `SELECT event, detail FROM audit_log WHERE target = 'auto-1' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var event, detail string
		if err := rows.Scan(&event, &detail); err != nil {
			t.Fatal(err)
		}
		got = append(got, event+" "+detail)
	}
	wantLog := []string{
		"automation_saved fields: version, name, node, trigger, condition, actions",
		"automation_saved fields: name",
		"automation_deleted ",
	}
	if !slices.Equal(got, wantLog) {
		t.Errorf("audit = %q, want %q", got, wantLog)
	}
}

func TestAutomationsReadAndManageRoles(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := automationsAs(t, h, auth.RoleAdmin)
	users, err := h.auth.Users(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.auth.CreateRole(context.Background(), users[0], "reader", "", []string{auth.PermAutomationsRead}); err != nil {
		t.Fatal(err)
	}
	if rec := admin.do("POST", "/api/automations", automationBody("auto-1", "n")); rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	reader := automationsAs(t, h, "reader")
	for _, r := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/api/automations", http.StatusOK},
		{"GET", "/api/automations/auto-1", http.StatusOK},
		{"POST", "/api/automations", http.StatusForbidden},
		{"PUT", "/api/automations/auto-1", http.StatusForbidden},
		{"DELETE", "/api/automations/auto-1", http.StatusForbidden},
	} {
		if rec := reader.do(r.method, r.path, automationBody("auto-2", "n")); rec.Code != r.status {
			t.Errorf("reader %s %s: %d, want %d", r.method, r.path, rec.Code, r.status)
		}
	}

	// A token that holds automations.manage still cannot write.
	rec := admin.do("POST", "/api/tokens", map[string]any{"name": "script", "permissions": []string{auth.PermAutomationsRead, auth.PermAutomationsManage}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create token: %d %s", rec.Code, rec.Body)
	}
	var tok struct{ Token string }
	if err := json.Unmarshal(rec.Body.Bytes(), &tok); err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/api/automations", http.StatusOK},
		{"POST", "/api/automations", http.StatusForbidden},
		{"PUT", "/api/automations/auto-1", http.StatusForbidden},
		{"DELETE", "/api/automations/auto-1", http.StatusForbidden},
	} {
		b, _ := json.Marshal(automationBody("auto-2", "n"))
		req := httptest.NewRequest(r.method, r.path, bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+tok.Token)
		rec := httptest.NewRecorder()
		admin.handler.ServeHTTP(rec, req)
		if rec.Code != r.status {
			t.Errorf("token %s %s: %d %s, want %d", r.method, r.path, rec.Code, rec.Body, r.status)
		}
	}
}

func TestAutomationsRuntimeEnableDryRunAndRuns(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)

	admin := automationsAs(t, h, auth.RoleAdmin)
	admin.handler = NewHandler(Deps{
		UI:               fstest.MapFS{},
		Agents:           h,
		Log:              quiet(),
		Auth:             h.auth,
		Automations:      h.automations,
		AutomationEngine: h.automationEngine,
	})

	if rec := admin.do("POST", "/api/automations", automationBody("auto-rt", "runtime")); rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	// Enable succeeds with fresh step-up.
	if rec := admin.do("POST", "/api/automations/auto-rt/enable", struct{}{}); rec.Code != http.StatusOK {
		t.Fatalf("enable: %d %s", rec.Code, rec.Body)
	}

	// Dry-run returns checks and plan.
	rec := admin.do("POST", "/api/automations/auto-rt/dry-run", struct{}{})
	if rec.Code != http.StatusOK {
		t.Fatalf("dry-run: %d %s", rec.Code, rec.Body)
	}
	var dry automation.DryRunReport
	if err := json.Unmarshal(rec.Body.Bytes(), &dry); err != nil || !dry.Runnable || len(dry.Plan) == 0 {
		t.Fatalf("unexpected dry-run response: %+v err=%v", dry, err)
	}

	// Runs endpoint returns list (empty initially).
	rec = admin.do("GET", "/api/automations/auto-rt/runs", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("runs: %d %s", rec.Code, rec.Body)
	}

	// Disable succeeds.
	if rec := admin.do("POST", "/api/automations/auto-rt/disable", struct{}{}); rec.Code != http.StatusOK {
		t.Fatalf("disable: %d %s", rec.Code, rec.Body)
	}
}

func TestAutomationEnableChecks(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := automationsAs(t, h, auth.RoleAdmin)
	handler := func(a *api) *api {
		a.handler = NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Log: quiet(), Auth: h.auth, Automations: h.automations, AutomationEngine: h.automationEngine})
		return a
	}
	handler(admin)
	users, err := h.auth.Users(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.auth.CreateRole(context.Background(), users[0], "author", "", []string{auth.PermAutomationsRead, auth.PermAutomationsManage}); err != nil {
		t.Fatal(err)
	}
	author := handler(automationsAs(t, h, "author"))

	updates := automationBody("auto-up", "updates")
	updates["actions"] = []any{map[string]any{"kind": "node.updates", "node": "local"}}
	appUpdate := automationBody("auto-app", "app updates")
	appUpdate["trigger"] = map[string]any{"kind": "event.app_update_available"}
	for _, b := range []map[string]any{updates, appUpdate} {
		if rec := admin.do("POST", "/api/automations", b); rec.Code != http.StatusOK {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
	}
	for _, c := range []struct {
		who    *api
		id     string
		body   any
		status int
		code   string
	}{
		{author, "auto-up", struct{}{}, http.StatusForbidden, "enable_permission_denied"},
		{admin, "auto-up", map[string]any{"updated_at": "2000-01-01T00:00:00Z"}, http.StatusConflict, "automation_changed"},
		{admin, "auto-app", struct{}{}, http.StatusOK, ""},
		{admin, "auto-up", struct{}{}, http.StatusOK, ""},
	} {
		rec := c.who.do("POST", "/api/automations/"+c.id+"/enable", c.body)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.code) {
			t.Errorf("enable %s: %d %s, want %d %s", c.id, rec.Code, rec.Body, c.status, c.code)
		}
	}
}

func TestCheckAppUpdateEventsFiresAutomation(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	sess := connectProtection(h.agents, "node-1")
	h.agents.mu.Lock()
	sess.info.Apps = &apps.Overview{
		Helper: "ready",
		Apps:   []apps.AppStatus{{ID: "jellyfin", Version: "1.0.0", Custom: false}},
	}
	h.agents.mu.Unlock()
	defer h.agents.unregister(sess)
	admin := automationsAs(t, h, auth.RoleAdmin)
	admin.handler = NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Log: quiet(), Auth: h.auth, Automations: h.automations, AutomationEngine: h.automationEngine})
	body := automationBody("auto-app-ev", "app updates")
	body["trigger"] = map[string]any{"kind": "event.app_update_available"}
	if rec := admin.do("POST", "/api/automations", body); rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if rec := admin.do("POST", "/api/automations/auto-app-ev/enable", struct{}{}); rec.Code != http.StatusOK {
		t.Fatalf("enable: %d %s", rec.Code, rec.Body)
	}

	cat := fakeAppCatalog{
		"jellyfin": {Latest: "1.1.0"},
	}
	h.CheckAppUpdateEvents(context.Background(), cat)
	h.CheckAppUpdateEvents(context.Background(), cat) // same version should not re-fire

	// A restarted hub has an empty memory and must not fire again.
	h.appUpdateMu.Lock()
	h.seenAppUpdates = nil
	h.appUpdateMu.Unlock()
	h.CheckAppUpdateEvents(context.Background(), cat)

	runs, err := h.automations.ListRuns(context.Background(), "auto-app-ev", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].TriggerKind != "event.app_update_available" {
		t.Fatalf("runs = %+v, want 1 run for event.app_update_available", runs)
	}
	var _ = pluginstore.AppCatalogEntry{}
}
