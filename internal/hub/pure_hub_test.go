package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/CodexCircle/Regulus/internal/apps"
	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/store"
)

type fakePureHubStore struct {
	plugins []store.PluginJSON
}

func (f *fakePureHubStore) Catalogue(context.Context) store.CatalogueJSON {
	return store.CatalogueJSON{Plugins: f.plugins}
}

type fakePureHubInstaller struct {
	installed []string
}

func (f *fakePureHubInstaller) Install(_ context.Context, _, id, _, _ string) (store.Outcome, error) {
	f.installed = append(f.installed, id)
	return store.Outcome{Action: "install", Plugin: id, Version: "0.1.0"}, nil
}
func (f *fakePureHubInstaller) Update(context.Context, string, string, string) (store.Outcome, error) {
	return store.Outcome{}, nil
}
func (f *fakePureHubInstaller) Remove(context.Context, string, string) (store.Outcome, error) {
	return store.Outcome{}, nil
}

func doJSONReq(t *testing.T, handler http.Handler, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, target, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestPureHubEnforcementThroughRealRouter(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.BuiltinAgent = false
	cfg.PluginsDir = t.TempDir()
	h := startHubWithConfig(t, cfg)

	cat := &fakePureHubStore{
		plugins: []store.PluginJSON{
			{ID: "workload-plugin", PureHubAllowed: false},
			{ID: "nginx-edge", PureHubAllowed: true},
		},
	}
	inst := &fakePureHubInstaller{}
	handler := NewHandler(Deps{
		UI:             fstest.MapFS{},
		Agents:         h,
		PureHub:        h,
		Store:          cat,
		StoreInstaller: inst,
		Apps:           h,
		Log:            quiet(),
	})

	// 1. Switch hub to pure (no workloads exist -> succeeds).
	rec := doJSONReq(t, handler, "POST", "/api/hub/pure-hub", map[string]bool{"pure_hub": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("switch to pure failed: %d %s", rec.Code, rec.Body.String())
	}
	if !h.IsPureHub() {
		t.Fatal("expected IsPureHub() == true")
	}

	// 2. App install/start/runtime install on pure hub is refused with stable code.
	for _, tc := range []struct {
		path string
		body any
	}{
		{"/api/apps/runtime/install", map[string]any{}},
		{"/api/apps/custom", map[string]any{"name": "ntfy", "compose": "services:\n  ntfy:\n    image: binwiederhier/ntfy@sha256:0000000000000000000000000000000000000000000000000000000000000000\n"}},
		{"/api/apps/ntfy/start", map[string]any{}},
		{"/api/apps/ntfy/restart", map[string]any{}},
	} {
		rec := doJSONReq(t, handler, "POST", tc.path, tc.body)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: got status %d, want 403 (%s)", tc.path, rec.Code, rec.Body.String())
		}
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if body["code"] != CodePureHubWorkloadRefused {
			t.Errorf("%s: got code=%v, want %s", tc.path, body["code"], CodePureHubWorkloadRefused)
		}
	}

	// 3. Plugin without pure_hub_allowed is refused.
	rec = doJSONReq(t, handler, "POST", "/api/store/plugins/workload-plugin/install", map[string]any{})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("workload-plugin install: got %d, want 403", rec.Code)
	}

	// 4. Plugin WITH pure_hub_allowed=true is refused until admin approves it (ECO-4).
	rec = doJSONReq(t, handler, "POST", "/api/store/plugins/nginx-edge/install", map[string]any{})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unapproved nginx-edge install: got %d, want 403", rec.Code)
	}

	// 5. Approve nginx-edge on pure hub -> install succeeds!
	rec = doJSONReq(t, handler, "POST", "/api/plugins/nginx-edge/pure-hub-approval", map[string]bool{"approved": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("approve nginx-edge: got %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSONReq(t, handler, "POST", "/api/store/plugins/nginx-edge/install", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("approved nginx-edge install: got %d %s", rec.Code, rec.Body.String())
	}

	// 6. Switch back to full (always allowed).
	rec = doJSONReq(t, handler, "POST", "/api/hub/pure-hub", map[string]bool{"pure_hub": false})
	if rec.Code != http.StatusOK {
		t.Fatalf("switch to full: got %d %s", rec.Code, rec.Body.String())
	}

	// 7. Put a non-pure-hub plugin on disk, then switching back to pure is refused (T10) and names it.
	pDir := filepath.Join(cfg.PluginsDir, "workload-plugin")
	if err := os.MkdirAll(pDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pDir, "plugin.yaml"), []byte("id: workload-plugin\nversion: 0.1.0\nname: Workload\napi: 1\ncomponents:\n  ui:\n    module: ui.js\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pDir, "ui.js"), []byte("export default {};\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rec = doJSONReq(t, handler, "POST", "/api/hub/pure-hub", map[string]bool{"pure_hub": true})
	if rec.Code != http.StatusConflict {
		t.Fatalf("switch to pure with workload: got %d, want 409 (%s)", rec.Code, rec.Body.String())
	}
	var conflictBody map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &conflictBody)
	if conflictBody["code"] != CodeRoleHasWorkloads {
		t.Fatalf("got code=%v, want %s", conflictBody["code"], CodeRoleHasWorkloads)
	}
}

var _ = apps.OpStart
