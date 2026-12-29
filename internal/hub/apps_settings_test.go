package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/CodexCircle/Regulus/internal/apps"
	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/store"
)

func TestAppSettingsFlowSecretsPortsAndRecreate(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	st := NewMemoryAppSettingsStore(func(ctx context.Context, actor, event, target, detail string) {
		h.auth.Record(ctx, actor, event, target, detail)
	})
	st.Seed("local", AppSettingsView{
		ID:   "ntfy",
		Kind: "store",
		Fields: []AppSettingsField{
			{ID: "port", LabelEN: "Port", LabelIT: "Porta", Type: "port", Value: "8085", RequiresRecreate: true},
			{ID: "api_key", LabelEN: "API Key", LabelIT: "Chiave API", Type: "secret", Value: "super-secret", RequiresRecreate: true},
			{ID: "log_level", LabelEN: "Log level", LabelIT: "Livello log", Type: "text", Value: "info", RequiresRecreate: false},
		},
	})
	st.Seed("local", AppSettingsView{
		ID:   "caddy",
		Kind: "custom",
		Fields: []AppSettingsField{
			{ID: "port", LabelEN: "Port", LabelIT: "Porta", Type: "port", Value: "8443", RequiresRecreate: true},
		},
	})

	h.appSettings = st
	admin := newAPI(t, h, auth.RoleAdmin)

	// GET never exposes secret values (SEC-6).
	getRec := admin.do(http.MethodGet, "/api/apps/ntfy/settings", nil)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET settings = %d %s", getRec.Code, getRec.Body)
	}
	if strings.Contains(getRec.Body.String(), "super-secret") {
		t.Fatal("GET settings leaked secret value")
	}

	// Change without recreate (log_level).
	res1, err := st.ApplySettings(context.Background(), "admin", "local", "ntfy", map[string]string{"log_level": "debug"})
	if err != nil || res1.RecreateNeeded {
		t.Fatalf("non-recreate change failed: %+v err=%v", res1, err)
	}

	// Conflicting port is refused with ErrAppPortConflict (409).
	putConflict, _ := json.Marshal(map[string]any{"values": map[string]string{"port": "8443"}})
	creq := httptest.NewRequest(http.MethodPut, "/api/apps/ntfy/settings", bytes.NewReader(putConflict))
	creq.Header.Set("Content-Type", "application/json")
	creq.AddCookie(admin.cookie)
	crec := httptest.NewRecorder()
	NewHandler(Deps{Auth: h.auth, AppSettings: st}).ServeHTTP(crec, creq)
	if crec.Code != http.StatusConflict {
		t.Fatalf("port conflict status = %d (%s), want 409", crec.Code, crec.Body)
	}

	// Valid port + secret replacement triggers RecreateNeeded and audits field names only.
	res2, err := st.ApplySettings(context.Background(), "admin", "local", "ntfy", map[string]string{
		"port":    "8090",
		"api_key": "new-secret-value",
	})
	if err != nil || !res2.RecreateNeeded {
		t.Fatalf("recreate change failed: %+v err=%v", res2, err)
	}
	entries, err := h.auth.Audit(context.Background(), 20)
	if err != nil {
		t.Fatal(err)
	}
	foundAudit := false
	for _, e := range entries {
		if e.Event == EventAppSettingsChanged {
			foundAudit = true
		}
		if strings.Contains(e.Detail, "new-secret-value") {
			t.Fatal("audit leaked secret value")
		}
	}
	if !foundAudit {
		t.Fatal("expected app_settings_changed audit entry")
	}
}

// When AppSettings is nil, both routes refuse with 503 and nothing is audited.
func TestAppSettingsNotAvailableYet(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	admin.handler = NewHandler(Deps{Auth: h.auth, AppSettings: nil})
	for _, rec := range []*httptest.ResponseRecorder{
		admin.do(http.MethodGet, "/api/apps/ntfy/settings", nil),
		admin.do(http.MethodPut, "/api/apps/ntfy/settings", map[string]any{"values": map[string]string{"api_key": "a-secret"}}),
	} {
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), codeAppSettingsUnavailable) {
			t.Fatalf("settings = %d %s, want 503 %s", rec.Code, rec.Body, codeAppSettingsUnavailable)
		}
	}
	entries, err := h.auth.Audit(context.Background(), 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Event == EventAppSettingsChanged {
			t.Fatal("a refused change was audited")
		}
	}
}

func TestHubAppSettingsStore(t *testing.T) {
	h := startHub(t)
	a := newAPI(t, h, auth.RoleAdmin)
	proof(t, a)
	ov := apps.Overview{
		Helper:  "ready",
		Runtime: apps.Runtime{Installed: true, Compose: true, Running: true, Checked: true, Ready: true, Missing: []string{}},
		Apps: []apps.AppStatus{
			{State: apps.State{ID: "ntfy", CatalogID: "ntfy", Version: "0.1.0", Custom: false}, Status: "running"},
			{State: apps.State{ID: "other", Custom: true, Ports: []apps.Port{{Service: "web", Host: "9090", Container: "80", Protocol: "tcp"}}}, Status: "running"},
		},
	}
	f := &fakeApps{ov: &ov}
	cat := fakeAppCatalog{
		"ntfy": {
			Latest: "0.1.0",
			Settings: []store.IndexAppSetting{
				{
					ID:      "base_url",
					Type:    apps.SettingString,
					Label:   store.Text{EN: "Public address", IT: "Indirizzo pubblico"},
					Default: "",
					Target:  &store.IndexSettingTarget{Env: &store.IndexSettingEnv{Service: "ntfy", Name: "NTFY_BASE_URL"}},
				},
				{
					ID:      "behind_proxy",
					Type:    apps.SettingBool,
					Label:   store.Text{EN: "Behind proxy", IT: "Dietro proxy"},
					Default: false,
					Target:  &store.IndexSettingTarget{Env: &store.IndexSettingEnv{Service: "ntfy", Name: "NTFY_BEHIND_PROXY"}},
				},
				{
					ID:     "http_port",
					Type:   apps.SettingNumber,
					Label:  store.Text{EN: "HTTP port", IT: "Porta HTTP"},
					Target: &store.IndexSettingTarget{Port: &apps.SettingPort{Service: "ntfy", Container: 2586}},
				},
			},
		},
	}
	st := NewHubAppSettingsStore(f, cat, h.db, h.auth.Record)
	a.handler = NewHandler(Deps{
		UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth,
		Apps: f, StoreAppCatalog: cat, AppSettings: st,
	})

	getRec := a.do(http.MethodGet, "/api/apps/ntfy/settings", nil)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET = %d %s", getRec.Code, getRec.Body)
	}
	var view AppSettingsView
	if err := json.Unmarshal(getRec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.Kind != "store" || len(view.Fields) != 3 || view.Fields[2].Type != "port" {
		t.Fatalf("view = %+v", view)
	}

	// Port conflict with "other" on 9090 is refused with 409 port_conflict.
	conflictRec := a.do(http.MethodPut, "/api/apps/ntfy/settings", map[string]any{
		"values": map[string]string{"http_port": "9090"},
	})
	if conflictRec.Code != http.StatusConflict || !strings.Contains(conflictRec.Body.String(), codeAppPortConflict) {
		t.Fatalf("conflict = %d %s", conflictRec.Code, conflictRec.Body)
	}

	// Valid settings persist in SQLite and audit field names only.
	putRec := a.do(http.MethodPut, "/api/apps/ntfy/settings", map[string]any{
		"values": map[string]string{"base_url": "https://ntfy.example.org", "behind_proxy": "true", "http_port": "2586"},
	})
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", putRec.Code, putRec.Body)
	}
	var res AppSettingsApplyResult
	if err := json.Unmarshal(putRec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.RecreateNeeded || len(res.ChangedFields) != 3 {
		t.Fatalf("apply result = %+v", res)
	}

	// Reloading GET returns the persisted values.
	getRec2 := a.do(http.MethodGet, "/api/apps/ntfy/settings", nil)
	var view2 AppSettingsView
	if err := json.Unmarshal(getRec2.Body.Bytes(), &view2); err != nil {
		t.Fatal(err)
	}
	if view2.Fields[0].Value != "https://ntfy.example.org" || view2.Fields[1].Value != "true" || view2.Fields[2].Value != "2586" {
		t.Fatalf("persisted view = %+v", view2.Fields)
	}
}
