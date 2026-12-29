package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/config"
)

func featureAPIs(t *testing.T, h *Hub) (admin, viewer *api) {
	t.Helper()
	admin, _, viewer = alertAPIs(t, h)
	handler := NewHandler(Deps{
		UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth,
		Fleet: h, Updates: h.updates, Rollout: h, Plugins: h, Disks: h,
		Version: h.version, Certificates: h, Features: h,
	})
	admin.handler = handler
	viewer.handler = handler
	return admin, viewer
}

func TestFeatureSwitchesAPIAndPermissions(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	admin, viewer := featureAPIs(t, h)

	// Any signed-in user (including viewer) can read GET /api/settings/features.
	rec := viewer.do("GET", "/api/settings/features", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("viewer GET /api/settings/features = %d: %s", rec.Code, rec.Body.String())
	}
	var initial FeaturesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &initial); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !initial.Plugins.Enabled || initial.Plugins.Source != "default" {
		t.Fatalf("initial plugins = %+v, want enabled=true source=default", initial.Plugins)
	}
	if initial.Apps.Enabled || initial.Apps.Source != "default" {
		t.Fatalf("initial apps = %+v, want enabled=false source=default", initial.Apps)
	}
	if initial.Automations.Enabled || initial.Automations.Source != "default" {
		t.Fatalf("initial automations = %+v, want enabled=false source=default", initial.Automations)
	}

	// Viewer cannot PUT /api/settings/features (lacks core.configure).
	rec = viewer.do("PUT", "/api/settings/features", map[string]any{"apps": true})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer PUT = %d, want 403", rec.Code)
	}

	// Unknown key is refused (SEC-1).
	rec = admin.do("PUT", "/api/settings/features", map[string]any{"bogus": true})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "unknown_feature") {
		t.Fatalf("unknown key PUT = %d: %s", rec.Code, rec.Body.String())
	}

	// Step-up required: expire step-up on the session and verify 403 reauth_required.
	if _, err := h.db.Exec(`UPDATE sessions SET reauth_at = 0`); err != nil {
		t.Fatalf("expire step-up: %v", err)
	}
	rec = admin.do("PUT", "/api/settings/features", map[string]any{"apps": true})
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "reauth_required") {
		t.Fatalf("no-step-up PUT = %d: %s", rec.Code, rec.Body.String())
	}

	// Re-authenticate step-up and update partial body.
	rec = admin.do("POST", "/api/account/reauth", map[string]any{"password": "correct horse battery"})
	if rec.Code != http.StatusOK {
		t.Fatalf("reauth = %d: %s", rec.Code, rec.Body.String())
	}
	rec = admin.do("PUT", "/api/settings/features", map[string]any{"apps": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("admin PUT = %d: %s", rec.Code, rec.Body.String())
	}
	var updated FeaturesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !updated.Apps.Enabled || updated.Apps.Source != "database" {
		t.Fatalf("updated apps = %+v, want enabled=true source=database", updated.Apps)
	}
	if updated.Automations.Source != "default" {
		t.Fatalf("untouched automations = %+v, want source=default", updated.Automations)
	}

	// Audit entry records only switch names, never values (SEC-12).
	entries, err := h.auth.Audit(context.Background(), 50)
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	var found []auth.AuditEntry
	for _, e := range entries {
		if e.Event == auth.EventFeaturesChanged {
			found = append(found, e)
		}
	}
	if len(found) != 1 {
		t.Fatalf("audit events = %d, want 1", len(found))
	}
	if found[0].Detail != "apps" {
		t.Fatalf("audit detail = %q, want %q (names only, no values)", found[0].Detail, "apps")
	}
}

func TestFeatureSwitchesFileOverrideAndBusy(t *testing.T) {
	t.Parallel()
	pluginsOverride := false
	cfg := config.Default()
	cfg.Updates.Check = false
	cfg.BuiltinAgent = false
	cfg.Features.Plugins = &pluginsOverride
	h := startHubWithConfig(t, cfg)
	admin, _ := featureAPIs(t, h)

	rec := admin.do("GET", "/api/settings/features", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET = %d: %s", rec.Code, rec.Body.String())
	}
	var res FeaturesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if res.Plugins.Enabled || res.Plugins.Source != "file" {
		t.Fatalf("plugins = %+v, want enabled=false source=file", res.Plugins)
	}

	// PUT on a file-overridden switch is refused with 409 set_in_file.
	rec = admin.do("PUT", "/api/settings/features", map[string]any{"plugins": true})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "set_in_file") {
		t.Fatalf("PUT file override = %d: %s", rec.Code, rec.Body.String())
	}

	// Busy install refuses PUT with 409 busy.
	h.setAppsBusy(true)
	rec = admin.do("PUT", "/api/settings/features", map[string]any{"apps": true})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "busy") {
		t.Fatalf("PUT while apps busy = %d: %s", rec.Code, rec.Body.String())
	}
	h.setAppsBusy(false)
}

func TestFeatureSwitchesExistingInstallationKeepsOn(t *testing.T) {
	t.Parallel()
	pluginsDir := t.TempDir()
	pdir := filepath.Join(pluginsDir, "hello", "1.0.0")
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pdir, "plugin.yaml"), []byte("id: hello\nversion: 1.0.0\nname: Hello\napi: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.Updates.Check = false
	cfg.BuiltinAgent = false
	cfg.PluginsDir = pluginsDir
	h := startHubWithConfig(t, cfg)
	res, err := h.Features(context.Background())
	if err != nil {
		t.Fatalf("Features: %v", err)
	}
	if !res.Plugins.Enabled || res.Plugins.Reason != "" {
		t.Fatalf("plugins = %+v, want enabled=true with empty reason", res.Plugins)
	}
}
