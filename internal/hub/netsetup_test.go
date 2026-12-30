package hub

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/CodexCircle/Regulus/internal/auth"
)

// POST /api/setup/network/validate requires core.configure and refuses API
// tokens so settings.view cannot be used to probe URLs or file paths (#1383).
func TestNetSetupValidateRequiresCoreConfigureAndRefusesTokens(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)

	// Admin session succeeds.
	admin := newAPI(t, h, auth.RoleAdmin)
	admin.handler = NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Log: quiet(), Auth: h.auth, NetSetup: h})
	if rec := admin.do("POST", "/api/setup/network/validate", map[string]any{"mode": "loopback"}); rec.Code != http.StatusOK {
		t.Fatalf("admin POST /api/setup/network/validate = %d %s, want 200", rec.Code, rec.Body)
	}

	// Operator has settings.view but not core.configure: must be refused.
	op := newAPIOnce(t, h, auth.RoleOperator)
	op.handler = admin.handler
	if rec := op.do("POST", "/api/setup/network/validate", map[string]any{"mode": "loopback"}); rec.Code != http.StatusForbidden {
		t.Fatalf("operator POST /api/setup/network/validate = %d %s, want 403", rec.Code, rec.Body)
	}

	// Admin API token is refused even if it requests core.configure.
	tokRec := admin.do("POST", "/api/tokens", map[string]any{"name": "netsetup-test", "permissions": []string{auth.PermCoreConfigure}})
	if tokRec.Code != http.StatusCreated {
		t.Fatalf("create token: %d %s", tokRec.Code, tokRec.Body)
	}
	var created struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(tokRec.Body.Bytes(), &created); err != nil || created.Token == "" {
		t.Fatalf("decode token: %v %s", err, tokRec.Body)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/setup/network/validate", strings.NewReader(`{"mode":"loopback"}`))
	req.Header.Set("Authorization", "Bearer "+created.Token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	admin.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("token POST /api/setup/network/validate = %d %s, want 403", rec.Code, rec.Body)
	}
}
