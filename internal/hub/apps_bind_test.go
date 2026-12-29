package hub

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
)

func TestAppsBindAddressAPIAndPersistence(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	admin, operator, viewer := alertAPIs(t, h)
	handler := NewHandler(Deps{
		UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth,
		Fleet: h, Updates: h.updates, Rollout: h, Plugins: h, Disks: h,
		Version: h.version, Certificates: h, AppsBind: h,
	})
	for _, a := range []*api{admin, operator, viewer} {
		a.handler = handler
	}

	// Default is 127.0.0.1.
	rec := admin.do("GET", "/api/settings/apps-bind", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/settings/apps-bind = %d: %s", rec.Code, rec.Body.String())
	}
	var res struct {
		BindAddress string `json:"bind_address"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if res.BindAddress != "127.0.0.1" {
		t.Fatalf("default bind_address = %q, want 127.0.0.1", res.BindAddress)
	}

	// Viewer cannot read or write.
	if r := viewer.do("GET", "/api/settings/apps-bind", nil); r.Code != http.StatusForbidden {
		t.Fatalf("viewer GET = %d, want 403", r.Code)
	}
	if r := operator.do("PUT", "/api/settings/apps-bind", map[string]string{"bind_address": "0.0.0.0"}); r.Code != http.StatusForbidden {
		t.Fatalf("operator PUT = %d, want 403", r.Code)
	}

	// Invalid IP is refused.
	rec = admin.do("PUT", "/api/settings/apps-bind", map[string]string{"bind_address": "not-an-ip"})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_bind_address") {
		t.Fatalf("invalid PUT = %d: %s", rec.Code, rec.Body.String())
	}

	// Valid IP persists.
	rec = admin.do("PUT", "/api/settings/apps-bind", map[string]string{"bind_address": "10.0.0.2"})
	if rec.Code != http.StatusOK {
		t.Fatalf("valid PUT = %d: %s", rec.Code, rec.Body.String())
	}
	rec = admin.do("GET", "/api/settings/apps-bind", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if res.BindAddress != "10.0.0.2" {
		t.Fatalf("persisted bind_address = %q, want 10.0.0.2", res.BindAddress)
	}
}
