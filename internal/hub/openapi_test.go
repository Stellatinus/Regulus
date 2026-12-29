package hub

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"gopkg.in/yaml.v3"

	"github.com/CodexCircle/Regulus/internal/auth"
)

// The OpenAPI description must list exactly the endpoints the hub serves.
func TestOpenAPIMatchesTheRoutes(t *testing.T) {
	t.Parallel()
	var spec struct {
		OpenAPI string                               `yaml:"openapi"`
		Paths   map[string]map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(openAPISpec, &spec); err != nil {
		t.Fatalf("openapi.yaml is not valid YAML: %v", err)
	}
	if !strings.HasPrefix(spec.OpenAPI, "3.") {
		t.Fatalf("openapi version = %q", spec.OpenAPI)
	}

	var documented []string
	for path, ops := range spec.Paths {
		for method := range ops {
			documented = append(documented, strings.ToUpper(method)+" "+path)
		}
	}

	served := []string{"GET /healthz", "GET /api/database"}
	served = append(served, auth.Routes...)
	for _, r := range apiRoutes(Deps{}) {
		served = append(served, r.pattern)
	}

	slices.Sort(documented)
	slices.Sort(served)
	if !slices.Equal(documented, served) {
		t.Fatalf("openapi.yaml and the routes differ\ndocumented: %v\nserved:     %v", documented, served)
	}
}

// Every operation carries its permission and token availability, so the file
// cannot go stale and a reader knows what to call.
func TestOpenAPIHasPermissionMetadata(t *testing.T) {
	t.Parallel()
	var spec struct {
		Paths map[string]map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(openAPISpec, &spec); err != nil {
		t.Fatalf("openapi.yaml is not valid YAML: %v", err)
	}
	for path, ops := range spec.Paths {
		for method, op := range ops {
			if _, ok := op["x-regulus-permission"]; !ok {
				t.Errorf("%s %s: missing x-regulus-permission", strings.ToUpper(method), path)
			}
			if _, ok := op["x-regulus-step-up"]; !ok {
				t.Errorf("%s %s: missing x-regulus-step-up", strings.ToUpper(method), path)
			}
			if _, ok := op["x-regulus-tokens"]; !ok {
				t.Errorf("%s %s: missing x-regulus-tokens", strings.ToUpper(method), path)
			}
		}
	}
}

func TestOpenAPIIsServed(t *testing.T) {
	t.Parallel()
	rec := get(t, NewHandler(Deps{UI: fstest.MapFS{}}), "/api/openapi.yaml")
	if rec.Code != 200 || !strings.HasPrefix(rec.Body.String(), "openapi: 3.1.0") {
		t.Fatalf("status = %d, body starts %.40q", rec.Code, rec.Body.String())
	}
}
