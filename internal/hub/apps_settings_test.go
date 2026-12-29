package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CodexCircle/Regulus/internal/auth"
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

// No hub wires a settings store yet: both routes refuse, and nothing is
// audited for a change that did not happen.
func TestAppSettingsNotAvailableYet(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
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
