package hub

import (
	"context"
	"net/http"
	"regexp"
	"testing"
	"testing/fstest"

	"gopkg.in/yaml.v3"

	"github.com/CodexCircle/Regulus/internal/auth"
)

// The dashboard draws nothing a person may not use (UX-3), and hiding protects
// nothing (SEC-10): every endpoint openapi.yaml says needs a permission must
// refuse a role that holds none, whatever the interface shows.
func TestEveryPermissionedRouteRefusesARoleWithoutPermissions(t *testing.T) {
	t.Parallel()
	var spec struct {
		Paths map[string]map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(openAPISpec, &spec); err != nil {
		t.Fatal(err)
	}
	h := startHub(t)
	ctx := context.Background()
	admin, _, _, err := h.auth.Setup(ctx, h.auth.SetupToken(), "admin", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.auth.CreateRole(ctx, admin, "nothing", "no permission", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := h.auth.CreateUser(ctx, admin, "nobody", "correct horse battery", "nothing"); err != nil {
		t.Fatal(err)
	}
	_, cookie, _, err := h.auth.Login(ctx, "1.1.1.1", "nobody", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	a := &api{t: t, cookie: &http.Cookie{Name: auth.CookieName, Value: cookie}, handler: NewHandler(Deps{
		UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth, Fleet: h, Updates: h.updates, Rollout: h,
		Plugins: h, Disks: h, Version: h.version, Certificates: h, Alerts: h.alertControl(), AppsBind: h, Features: h,
	})}

	param := regexp.MustCompile(`\{[^}]*\}`)
	checked := 0
	for path, ops := range spec.Paths {
		for method, op := range ops {
			perms, _ := op["x-regulus-permission"].([]any)
			if len(perms) == 0 {
				continue
			}
			url := param.ReplaceAllString(path, "1")
			m := map[string]string{"get": "GET", "post": "POST", "put": "PUT", "patch": "PATCH", "delete": "DELETE"}[method]
			var body any
			if m != "GET" {
				body = map[string]any{}
			}
			if rec := a.do(m, url, body); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s without %v = %d, want 403: %s", m, path, perms, rec.Code, rec.Body.String())
			}
			checked++
		}
	}
	if checked < 50 {
		t.Fatalf("only %d routes checked", checked)
	}
}
