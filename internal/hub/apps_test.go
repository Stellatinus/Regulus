package hub

import (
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

// fakeApps is an AppsManager that records what it was asked and answers with
// err when set.
type fakeApps struct {
	calls []string
	nodes []string
	err   error
	ov    *apps.Overview
}

// AppsRuntimes makes the fake an AppsNodes too: two nodes, one with Docker.
func (f *fakeApps) AppsRuntimes(context.Context) []AppsNodeRuntime {
	return []AppsNodeRuntime{
		{ID: "local", Known: true, Helper: "ready", Runtime: apps.Runtime{Installed: true, Compose: true, Running: true, Checked: true, Ready: true, Missing: []string{}}},
		{ID: "node-b", Known: true, Helper: "ready", Runtime: apps.Runtime{Missing: []string{"docker"}, Install: apps.InstallPlan{Supported: true, Manager: "apt", Packages: []string{"docker.io"}}}},
	}
}

// AppsFor makes the fake an AppsNodes: every node is this fake, except "ghost".
func (f *fakeApps) AppsFor(_ context.Context, node string) (AppsManager, error) {
	f.nodes = append(f.nodes, node)
	if node == "ghost" {
		return nil, ErrAgentNotFound
	}
	return f, nil
}

func (f *fakeApps) Overview(context.Context) apps.Overview {
	if f.ov != nil {
		return *f.ov
	}
	return apps.Overview{Helper: "ready", Runtime: apps.Runtime{Backend: "docker", Missing: []string{"docker"}, Install: apps.InstallPlan{Supported: true, Manager: "apt"}}, Apps: []apps.AppStatus{}}
}
func (f *fakeApps) CheckCustom(name, text string) apps.Check {
	f.calls = append(f.calls, "check "+name)
	return apps.Parse([]byte(text), apps.Custom, name)
}
func (f *fakeApps) CheckAutomated(name, text string) apps.Check {
	f.calls = append(f.calls, "check-automated "+name)
	return apps.Parse([]byte(text), apps.Automated, name)
}
func (f *fakeApps) rec(s string) (apps.Outcome, error) {
	f.calls = append(f.calls, s)
	return apps.Outcome{Op: s}, f.err
}
func (f *fakeApps) RefreshStatus(context.Context, string) (apps.Outcome, error) {
	return f.rec("refresh")
}
func (f *fakeApps) InstallRuntime(_ context.Context, by string) (apps.Outcome, error) {
	return f.rec("runtime by " + by)
}
func (f *fakeApps) InstallCustom(_ context.Context, by, name, _ string) (apps.Outcome, error) {
	return f.rec("install " + name + " by " + by)
}
func (f *fakeApps) InstallCatalog(_ context.Context, by, id, _ string) (apps.Outcome, error) {
	return f.rec("catalog " + id + " by " + by)
}
func (f *fakeApps) InstallCatalogPackage(_ context.Context, by string, pkg apps.CatalogPackage) (apps.Outcome, error) {
	return f.rec("catalog " + pkg.ID + " by " + by)
}
func (f *fakeApps) UpdateCatalog(_ context.Context, by string, pkg apps.CatalogPackage) (apps.Outcome, error) {
	return f.rec("update " + pkg.ID + " by " + by)
}
func (f *fakeApps) Start(_ context.Context, _, id string) (apps.Outcome, error) {
	return f.rec("start " + id)
}
func (f *fakeApps) Stop(_ context.Context, _, id string) (apps.Outcome, error) {
	return f.rec("stop " + id)
}
func (f *fakeApps) Restart(_ context.Context, _, id string) (apps.Outcome, error) {
	return f.rec("restart " + id)
}
func (f *fakeApps) Rollback(_ context.Context, _, id string) (apps.Outcome, error) {
	return f.rec("rollback " + id)
}
func (f *fakeApps) Remove(_ context.Context, _, id string, del bool) (apps.Outcome, error) {
	if del {
		return f.rec("remove+data " + id)
	}
	return f.rec("remove " + id)
}

func appsAPI(t *testing.T, role auth.Role, m *fakeApps) *api {
	t.Helper()
	h := startHub(t)
	a := newAPI(t, h, role)
	var nodes AppsNodes // a nil *fakeApps in the interface would not be nil
	if m != nil {
		nodes = m
	}
	a.handler = NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth, Apps: nodes})
	return a
}

func proof(t *testing.T, a *api) {
	t.Helper()
	if rec := a.do("POST", "/api/account/reauth", map[string]string{"password": "correct horse battery"}); rec.Code != http.StatusOK {
		t.Fatalf("reauth: %d %s", rec.Code, rec.Body)
	}
}

func TestAppsNeedThePermission(t *testing.T) {
	t.Parallel()
	for _, role := range []auth.Role{auth.RoleOperator, auth.RoleViewer} {
		a := appsAPI(t, role, &fakeApps{})
		for _, r := range []struct{ method, path string }{{"GET", "/api/apps"}, {"POST", "/api/apps/refresh"}, {"POST", "/api/apps/custom/check"}, {"POST", "/api/apps/x/stop"}} {
			if rec := a.do(r.method, r.path, map[string]string{}); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s %s = %d, want 403", role, r.method, r.path, rec.Code)
			}
		}
	}
}

func TestAppsRuntimesOfEveryNode(t *testing.T) {
	t.Parallel()
	a := appsAPI(t, auth.RoleAdmin, &fakeApps{})
	rec := a.do("GET", "/api/apps/runtimes", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var out struct {
		Nodes []struct {
			ID      string
			Known   bool
			Runtime struct {
				Installed bool
				Install   struct{ Packages []string }
			}
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Nodes) != 2 {
		t.Fatalf("nodes: %s (%v)", rec.Body, err)
	}
	if out.Nodes[1].ID != "node-b" || out.Nodes[1].Runtime.Installed || len(out.Nodes[1].Runtime.Install.Packages) == 0 {
		t.Errorf("second node = %+v", out.Nodes[1])
	}
	// It needs the same permission as the rest of the Apps page.
	viewer := appsAPI(t, auth.RoleViewer, &fakeApps{})
	if rec := viewer.do("GET", "/api/apps/runtimes", nil); rec.Code != http.StatusForbidden {
		t.Errorf("viewer: %d", rec.Code)
	}
	// And a hub without apps says so.
	off := appsAPI(t, auth.RoleAdmin, nil)
	if rec := off.do("GET", "/api/apps/runtimes", nil); rec.Code != http.StatusConflict {
		t.Errorf("no apps: %d", rec.Code)
	}
}

func TestAppsOverviewAndOff(t *testing.T) {
	t.Parallel()
	rec := appsAPI(t, auth.RoleAdmin, &fakeApps{}).do("GET", "/api/apps", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"helper":"ready"`) || !strings.Contains(rec.Body.String(), `"apps":[]`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	rec = appsAPI(t, auth.RoleAdmin, nil).do("GET", "/api/apps", nil)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), codeAppsOff) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestAppsCheckAnswersWithFindings(t *testing.T) {
	t.Parallel()
	a := appsAPI(t, auth.RoleAdmin, &fakeApps{})
	rec := a.do("POST", "/api/apps/custom/check", map[string]string{"name": "x1", "compose": "services:\n  s:\n    image: a:1\n    privileged: true\n"})
	var body struct {
		OK       bool `json:"ok"`
		Findings []struct{ Level, Code string }
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil || body.OK || len(body.Findings) == 0 || body.Findings[0].Code != apps.CodeRefusedKey {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	rec = a.do("POST", "/api/apps/custom/check", map[string]string{"name": "x1", "compose": "services:\n  s:\n    image: traefik/whoami:v1\n"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) || !strings.Contains(rec.Body.String(), apps.CodeImageNotPinned) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := a.do("POST", "/api/apps/custom/check", map[string]any{"name": "x", "compose": "", "nope": 1}); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown field: %d", rec.Code)
	}
}

func TestAppsActionsReachTheService(t *testing.T) {
	t.Parallel()
	f := &fakeApps{}
	a := appsAPI(t, auth.RoleAdmin, f)
	proof(t, a)
	for _, r := range []struct{ method, path string }{
		{"POST", "/api/apps/runtime/install"}, {"POST", "/api/apps/refresh"}, {"POST", "/api/apps/whoami/start"},
		{"POST", "/api/apps/whoami/stop"}, {"POST", "/api/apps/whoami/restart"}, {"DELETE", "/api/apps/whoami"},
	} {
		if rec := a.do(r.method, r.path, map[string]any{}); rec.Code != http.StatusOK {
			t.Errorf("%s %s = %d %s", r.method, r.path, rec.Code, rec.Body)
		}
	}
	if rec := a.do("POST", "/api/apps/custom", map[string]string{"name": "whoami", "compose": "services: {}"}); rec.Code != http.StatusOK {
		t.Errorf("custom = %d %s", rec.Code, rec.Body)
	}
	got := strings.Join(f.calls, "|")
	for _, want := range []string{"runtime by admin", "refresh", "start whoami", "stop whoami", "restart whoami", "remove whoami", "install whoami by admin"} {
		if !strings.Contains(got, want) {
			t.Errorf("calls %q lack %q", got, want)
		}
	}
}

func TestRemovingDataNeedsTheTypedName(t *testing.T) {
	t.Parallel()
	f := &fakeApps{}
	a := appsAPI(t, auth.RoleAdmin, f)
	proof(t, a)
	if rec := a.do("DELETE", "/api/apps/whoami?delete_data=true", struct{}{}); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "confirm_required") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := a.do("DELETE", "/api/apps/whoami?delete_data=true&confirm=other", struct{}{}); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong name: %d", rec.Code)
	}
	if rec := a.do("DELETE", "/api/apps/whoami?delete_data=maybe", struct{}{}); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad bool: %d", rec.Code)
	}
	if len(f.calls) != 0 {
		t.Errorf("reached the service: %v", f.calls)
	}
	if rec := a.do("DELETE", "/api/apps/whoami?delete_data=true&confirm=whoami", struct{}{}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(f.calls) != 1 || f.calls[0] != "remove+data whoami" {
		t.Errorf("calls = %v", f.calls)
	}
}

func TestAppsErrorsHaveStableCodesAndStatuses(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err    *apps.Error
		status int
		code   string
	}{
		{&apps.Error{Code: apps.ErrNotFound, Msg: "x"}, http.StatusNotFound, "not_found"},
		{&apps.Error{Code: apps.ErrBadName, Msg: "x"}, http.StatusBadRequest, "bad_name"},
		{&apps.Error{Code: apps.ErrHelperMissing, Msg: "x"}, http.StatusConflict, "helper_missing"},
		{&apps.Error{Code: apps.ErrRuntimeMissing, Msg: "x", Missing: []string{"docker"}}, http.StatusConflict, "runtime_missing"},
		{&apps.Error{Code: apps.ErrHelperTimeout, Msg: "x"}, http.StatusGatewayTimeout, "helper_timeout"},
		{&apps.Error{Code: apps.ErrHelperFailed, Msg: "x", Helper: apps.CodeNotSupported}, http.StatusUnprocessableEntity, "helper_failed"},
		{&apps.Error{Code: apps.ErrHelperFailed, Msg: "x", Helper: apps.CodeFailed, Output: "pull access denied"}, http.StatusBadGateway, "helper_failed"},
		{&apps.Error{Code: apps.ErrManifestRefused, Msg: "x", Check: &apps.Check{Findings: []apps.Finding{{Level: apps.LevelError, Code: "c", Message: "m"}}}}, http.StatusUnprocessableEntity, "manifest_refused"},
	} {
		a := appsAPI(t, auth.RoleAdmin, &fakeApps{err: tc.err})
		proof(t, a)
		rec := a.do("POST", "/api/apps/runtime/install", map[string]any{})
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != tc.status || body["code"] != tc.code {
			t.Errorf("%s: %d %s", tc.code, rec.Code, rec.Body)
		}
		if args, _ := body["args"].(map[string]any); tc.err.Helper != "" && args["helper_code"] != tc.err.Helper {
			t.Errorf("helper_code not in args: %s", rec.Body)
		}
		if tc.err.Output != "" && body["output"] != tc.err.Output {
			t.Errorf("output not passed on: %s", rec.Body)
		}
		if tc.err.Check != nil && body["findings"] == nil {
			t.Errorf("findings not passed on: %s", rec.Body)
		}
	}
}

func TestAppsWithoutAuthHandlersStillRefuseNil(t *testing.T) {
	t.Parallel()
	h := NewHandler(Deps{UI: fstest.MapFS{}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/apps", nil))
	if rec.Code != http.StatusConflict {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

type fakeAppSource struct {
	err   error
	asked []string
}

func (f *fakeAppSource) AppPackage(_ context.Context, id, version string) (store.AppPackage, error) {
	f.asked = append(f.asked, id+"@"+version)
	if f.err != nil {
		return store.AppPackage{}, f.err
	}
	return store.AppPackage{ID: id, Version: "0.1.0", Source: store.AppsName, Manifest: "name: " + id + "\n"}, nil
}

func storeAppsAPI(t *testing.T, role auth.Role, src StoreAppSource, m *fakeApps) *api {
	t.Helper()
	h := startHub(t)
	a := newAPI(t, h, role)
	var nodes AppsNodes
	if m != nil {
		nodes = m
	}
	a.handler = NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth, StoreApps: src, Apps: nodes})
	return a
}

func TestInstallingAnAppFromTheStore(t *testing.T) {
	t.Parallel()
	src, f := &fakeAppSource{}, &fakeApps{}
	a := storeAppsAPI(t, auth.RoleAdmin, src, f)
	proof(t, a)
	if rec := a.do("POST", "/api/store/apps/ntfy/install", map[string]string{"version": "0.1.0"}); rec.Code != http.StatusOK {
		t.Fatalf("install = %d %s", rec.Code, rec.Body)
	}
	if got := strings.Join(src.asked, "|"); got != "ntfy@0.1.0" {
		t.Errorf("package asked for %q", got)
	}
	if got := strings.Join(f.calls, "|"); got != "catalog ntfy by admin" {
		t.Errorf("calls = %q", got)
	}
	// The node is the Apps page's: a server that does not exist is a 404.
	if rec := a.do("POST", "/api/store/apps/ntfy/install?node=ghost", struct{}{}); rec.Code != http.StatusNotFound {
		t.Errorf("ghost node = %d %s", rec.Code, rec.Body)
	}
}

func TestInstallingAnAppFromTheStoreRefusals(t *testing.T) {
	t.Parallel()
	for _, role := range []auth.Role{auth.RoleOperator, auth.RoleViewer} {
		a := storeAppsAPI(t, role, &fakeAppSource{}, &fakeApps{})
		if rec := a.do("POST", "/api/store/apps/ntfy/install", struct{}{}); rec.Code != http.StatusForbidden {
			t.Errorf("%s = %d, want 403", role, rec.Code)
		}
	}
	// The package is refused: the apps service is never reached.
	f := &fakeApps{}
	src := &fakeAppSource{err: &store.Error{CodeStr: store.ErrCodeAppNotFound, Msg: "no source offers an app called nothing"}}
	a := storeAppsAPI(t, auth.RoleAdmin, src, f)
	proof(t, a)
	if rec := a.do("POST", "/api/store/apps/nothing/install", struct{}{}); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), store.ErrCodeAppNotFound) {
		t.Errorf("unknown app = %d %s", rec.Code, rec.Body)
	}
	src.err = &store.Error{CodeStr: store.ErrCodeDownload, Msg: "the package does not match"}
	if rec := a.do("POST", "/api/store/apps/ntfy/install", struct{}{}); rec.Code != http.StatusBadGateway {
		t.Errorf("bad package = %d %s", rec.Code, rec.Body)
	}
	if len(f.calls) != 0 {
		t.Errorf("reached the apps service: %v", f.calls)
	}
	// No store of apps, no apps service.
	if rec := storeAppsAPI(t, auth.RoleAdmin, nil, &fakeApps{}).do("POST", "/api/store/apps/ntfy/install", struct{}{}); rec.Code != http.StatusConflict {
		t.Errorf("no source = %d", rec.Code)
	}
}

// fakeAnalyzer answers like the apps' GitHub reader.
type fakeAnalyzer struct {
	url string
	a   *apps.Analysis
	err error
}

func (f *fakeAnalyzer) Analyze(_ context.Context, url string) (*apps.Analysis, error) {
	f.url = url
	return f.a, f.err
}

func automatedAPI(t *testing.T, role auth.Role, m *fakeApps, src AppsAnalyzer) *api {
	t.Helper()
	h := startHub(t)
	a := newAPI(t, h, role)
	a.handler = NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth, Apps: m, AppsSource: src})
	return a
}

func TestAutomatedAnalyze(t *testing.T) {
	t.Parallel()
	f := &fakeAnalyzer{a: &apps.Analysis{Fields: []apps.Field{{ID: "image.web", Kind: "image"}}, Components: []apps.Component{}, Notes: []apps.Note{}}}
	a := automatedAPI(t, auth.RoleAdmin, &fakeApps{}, f)
	rec := a.do("POST", "/api/apps/automated/analyze", map[string]string{"url": "https://github.com/acme/web"})
	if rec.Code != http.StatusOK || f.url != "https://github.com/acme/web" || !strings.Contains(rec.Body.String(), `"image.web"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	for code, want := range map[string]int{
		apps.ErrGitHubURL: 400, apps.ErrGitHubNotFound: 404, apps.ErrGitHubRate: 429,
		apps.ErrGitHubNoDocker: 422, apps.ErrGitHubDown: 502,
	} {
		f.a, f.err = nil, &apps.AnalyzeError{Code: code, Msg: "x"}
		rec := a.do("POST", "/api/apps/automated/analyze", map[string]string{"url": "u"})
		if rec.Code != want || !strings.Contains(rec.Body.String(), code) {
			t.Errorf("%s: %d %s", code, rec.Code, rec.Body)
		}
	}
	if rec := a.do("POST", "/api/apps/automated/analyze", map[string]any{"url": "u", "x": 1}); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown field: %d", rec.Code)
	}
}

type fakeImages struct {
	res   apps.ImageResolution
	asked string
}

func (f *fakeImages) ResolveImage(_ context.Context, image string) apps.ImageResolution {
	f.asked = image
	return f.res
}

func TestAutomatedImageResolve(t *testing.T) {
	t.Parallel()
	f := &fakeImages{res: apps.ImageResolution{Status: apps.ImageResolved, Digest: "sha256:" + strings.Repeat("a", 64)}}
	h := startHub(t)
	a := newAPI(t, h, auth.RoleAdmin)
	a.handler = NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth, Apps: &fakeApps{}, AppsImages: f})
	rec := a.do("POST", "/api/apps/automated/image", map[string]string{"image": "ghcr.io/acme/web:1"})
	if rec.Code != http.StatusOK || f.asked != "ghcr.io/acme/web:1" || !strings.Contains(rec.Body.String(), `"resolved"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	// An unreadable registry is an answer, not an error, and has no digest.
	f.res = apps.ImageResolution{Status: apps.ImageNotResolved, Reason: apps.ReasonUnreach}
	rec = a.do("POST", "/api/apps/automated/image", map[string]string{"image": "x"})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "sha256") || !strings.Contains(rec.Body.String(), `"not_resolved"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := a.do("POST", "/api/apps/automated/image", map[string]any{"image": "x", "y": 1}); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown field: %d", rec.Code)
	}
}

func TestAutomatedNeedsThePermission(t *testing.T) {
	t.Parallel()
	for _, role := range []auth.Role{auth.RoleOperator, auth.RoleViewer} {
		a := automatedAPI(t, role, &fakeApps{}, &fakeAnalyzer{})
		for _, p := range []string{"/api/apps/automated/analyze", "/api/apps/automated/image", "/api/apps/automated/render"} {
			if rec := a.do("POST", p, map[string]string{}); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s = %d, want 403", role, p, rec.Code)
			}
		}
	}
}

func TestAutomatedRender(t *testing.T) {
	t.Parallel()
	f := &fakeApps{}
	a := automatedAPI(t, auth.RoleAdmin, f, &fakeAnalyzer{})
	tpl := "services:\n  web:\n    image: \"{{ field.image.web }}\"\n    ports:\n      - \"{{ field.port.web.0 }}:80\"\n"
	pinned := "traefik/whoami@sha256:" + strings.Repeat("a", 64)
	body := map[string]any{"name": "acme", "template": tpl, "values": map[string]string{"image.web": pinned, "port.web.0": "8080"}, "source": "https://github.com/acme/web@main"}
	rec := a.do("POST", "/api/apps/automated/render", body)
	var got struct {
		OK      bool   `json:"ok"`
		Compose string `json:"compose"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || !got.OK || !strings.Contains(got.Compose, "8080:80") || !strings.Contains(got.Compose, "name: acme") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(f.calls) != 1 || f.calls[0] != "check-automated acme" {
		t.Errorf("the file must be checked as an automated app: %v", f.calls)
	}
	// An unresolved image (tag without digest) is refused for an automated app (#1202).
	body["values"] = map[string]string{"image.web": "traefik/whoami:v1", "port.web.0": "8080"}
	rec = a.do("POST", "/api/apps/automated/render", body)
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.OK {
		t.Fatalf("unresolved automated image must be refused: %d %s", rec.Code, rec.Body)
	}
	body["values"] = map[string]string{}
	if rec := a.do("POST", "/api/apps/automated/render", body); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), apps.ErrGitHubBadRender) {
		t.Errorf("a missing value: %d %s", rec.Code, rec.Body)
	}
	body["name"] = "A B"
	if rec := a.do("POST", "/api/apps/automated/render", body); rec.Code != http.StatusBadRequest {
		t.Errorf("a bad name: %d %s", rec.Code, rec.Body)
	}
}

type fakeAppCatalog map[string]store.AppCatalogEntry

func (f fakeAppCatalog) AppCatalogInfo(_ context.Context, id string) (store.AppCatalogEntry, bool) {
	e, ok := f[id]
	return e, ok
}

func TestUpdatingAnAppFromTheStore(t *testing.T) {
	t.Parallel()
	src := &fakeAppSource{}
	ov := apps.Overview{
		Helper: "ready",
		Runtime: apps.Runtime{
			Installed: true, Compose: true, Running: true, Ready: true, Missing: []string{},
		},
		Apps: []apps.AppStatus{
			{State: apps.State{ID: "ntfy", Version: "0.0.9", Source: "regulus-apps"}, Status: "running"},
			{State: apps.State{ID: "whoami", Version: "", Custom: true}, Status: "running"},
		},
	}
	f := &fakeApps{ov: &ov}
	a := storeAppsAPI(t, auth.RoleAdmin, src, f)
	proof(t, a)

	if rec := a.do("POST", "/api/store/apps/ntfy/update", map[string]any{"version": "0.1.0"}); rec.Code != http.StatusOK {
		t.Fatalf("update = %d %s", rec.Code, rec.Body)
	}
	if len(f.calls) != 1 || f.calls[0] != "update ntfy by admin" {
		t.Errorf("calls = %v", f.calls)
	}
	// Unknown / uninstalled app -> 404.
	if rec := a.do("POST", "/api/store/apps/ghost/update", map[string]any{}); rec.Code != http.StatusNotFound {
		t.Errorf("not installed = %d %s", rec.Code, rec.Body)
	}
	// Custom app -> 422.
	if rec := a.do("POST", "/api/store/apps/whoami/update", map[string]any{}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("custom app = %d %s", rec.Code, rec.Body)
	}
	// Same version -> 409 up_to_date.
	ov.Apps[0].Version = "0.1.0"
	if rec := a.do("POST", "/api/store/apps/ntfy/update", map[string]any{}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), apps.ErrUpToDate) {
		t.Errorf("up to date = %d %s", rec.Code, rec.Body)
	}
	// Rollback error maps to 502 update_rolled_back.
	ov.Apps[0].Version = "0.0.9"
	f.err = &apps.Error{Code: apps.ErrUpdateRolledBack, Msg: "rolled back", Helper: apps.CodeUpdateRolledBack}
	if rec := a.do("POST", "/api/store/apps/ntfy/update", map[string]any{}); rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), apps.ErrUpdateRolledBack) {
		t.Errorf("rollback = %d %s", rec.Code, rec.Body)
	}
}

func TestUpdatePolicyAndConfirmGate(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	a := newAPI(t, h, auth.RoleAdmin)
	proof(t, a)
	ov := apps.Overview{
		Helper: "ready",
		Runtime: apps.Runtime{
			Installed: true, Compose: true, Running: true, Ready: true, Missing: []string{},
		},
		Apps: []apps.AppStatus{
			{State: apps.State{ID: "ntfy", Version: "0.0.9", Source: "regulus-apps", Images: []string{"img@sha256:old"}}, Status: "running"},
			{State: apps.State{ID: "wiki", Version: "1.0.0", Source: "regulus-apps", Images: []string{"wiki@sha256:old"}}, Status: "running"},
			{State: apps.State{ID: "custom1", Custom: true}, Status: "running"},
		},
	}
	f := &fakeApps{ov: &ov}
	cat := fakeAppCatalog{
		"ntfy": {
			Latest:         "0.1.0",
			Images:         []string{"img@sha256:new"},
			Permissions:    []string{"network.lan"},
			AuthorConfirm:  true,
			VersionConfirm: map[string]bool{"0.1.0": true},
		},
		"wiki": {
			Latest: "1.0.0",
			Images: []string{"wiki@sha256:changed"},
		},
	}
	a.handler = NewHandler(Deps{
		UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth,
		Apps: f, AppsPolicy: h, StoreApps: &fakeAppSource{}, StoreAppCatalog: cat,
	})

	// Initial GET /api/apps shows catalog default (confirm=true) for ntfy and digest notice for wiki.
	rec := a.do("GET", "/api/apps", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/apps = %d %s", rec.Code, rec.Body)
	}
	var gotOv apps.Overview
	if err := json.Unmarshal(rec.Body.Bytes(), &gotOv); err != nil {
		t.Fatal(err)
	}
	if len(gotOv.Apps) != 3 || !gotOv.Apps[0].UpdateConfirm || gotOv.Apps[0].UpdateConfirmSource != "catalog" || gotOv.Apps[0].UpdateAvailable != "0.1.0" {
		t.Fatalf("ntfy overview = %+v", gotOv.Apps[0])
	}
	if !gotOv.Apps[1].UpdateDigestNotice || gotOv.Apps[1].UpdateAvailable != "" {
		t.Fatalf("wiki overview = %+v", gotOv.Apps[1])
	}

	// Automatic update is refused while confirm=true.
	if rec := a.do("POST", "/api/store/apps/ntfy/update", map[string]any{"automatic": true}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), apps.ErrUpdateConfirmRequired) {
		t.Fatalf("automatic update blocked = %d %s", rec.Code, rec.Body)
	}

	// Override confirm=false persists and lets automatic update proceed.
	if rec := a.do("PUT", "/api/apps/ntfy/update-policy", map[string]any{"confirm": false}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"update_confirm_source":"override"`) {
		t.Fatalf("put policy = %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("POST", "/api/store/apps/ntfy/update", map[string]any{"automatic": true}); rec.Code != http.StatusOK {
		t.Fatalf("automatic update after override = %d %s", rec.Code, rec.Body)
	}
	// Custom app policy change is refused.
	if rec := a.do("PUT", "/api/apps/custom1/update-policy", map[string]any{"confirm": true}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("custom policy = %d %s", rec.Code, rec.Body)
	}
	// Removing with delete_data clears override back to catalog default.
	if rec := a.do("DELETE", "/api/apps/ntfy?delete_data=true&confirm=ntfy", struct{}{}); rec.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body)
	}
	if eff, src := resolveUpdateConfirm(context.Background(), h, cat, "", "ntfy", "0.1.0", "0.0.9"); !eff || src != "catalog" {
		t.Errorf("after delete override = (%v, %q), want (true, catalog)", eff, src)
	}
}

func TestAutomatedRenderWebPublish(t *testing.T) {
	t.Parallel()
	f := &fakeApps{}
	a := automatedAPI(t, auth.RoleAdmin, f, &fakeAnalyzer{})
	tpl := "services:\n  web:\n    image: \"{{ field.image.web }}\"\n    ports:\n      - \"{{ field.port.web.0 }}:80\"\n"
	body := map[string]any{
		"name": "acme", "template": tpl,
		"values":   map[string]string{"image.web": "traefik/whoami@sha256:" + strings.Repeat("a", 64), "port.web.0": "8080"},
		"web_port": 80, "web_path": "/app",
	}
	rec := a.do("POST", "/api/apps/automated/render", body)
	var got struct {
		OK      bool   `json:"ok"`
		Compose string `json:"compose"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || !got.OK || !strings.Contains(got.Compose, "publish:") || !strings.Contains(got.Compose, "path: /app") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestPublishEnrichmentAndStoreReinstall(t *testing.T) {
	h := startHub(t)
	a := newAPI(t, h, auth.RoleAdmin)
	proof(t, a)
	ov := apps.Overview{
		Helper:  "ready",
		Runtime: apps.Runtime{Installed: true, Compose: true, Running: true, Checked: true, Ready: true, Missing: []string{}},
		Apps: []apps.AppStatus{
			{State: apps.State{ID: "ntfy", CatalogID: "ntfy", Version: "0.1.0", Custom: false}, Status: "running"},
		},
	}
	f := &fakeApps{ov: &ov}
	cat := fakeAppCatalog{
		"ntfy": {
			Latest:  "0.1.0",
			Publish: &apps.RegulusPublish{Host: "ntfy", Port: 2586, Path: "/"},
		},
	}
	a.handler = NewHandler(Deps{
		UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth,
		Apps: f, AppsPolicy: h, StoreApps: &fakeAppSource{}, StoreAppCatalog: cat,
	})

	rec := a.do("GET", "/api/apps", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/apps = %d %s", rec.Code, rec.Body)
	}
	var gotOv apps.Overview
	if err := json.Unmarshal(rec.Body.Bytes(), &gotOv); err != nil {
		t.Fatal(err)
	}
	if len(gotOv.Apps) != 1 || gotOv.Apps[0].Publish == nil || gotOv.Apps[0].Publish.Port != 2586 {
		t.Fatalf("enriched publish = %+v", gotOv.Apps)
	}
	if !gotOv.Apps[0].ReinstallNeeded || !gotOv.Apps[0].ReinstallAvailable {
		t.Fatalf("reinstall flags = (%v, %v), want (true, true)", gotOv.Apps[0].ReinstallNeeded, gotOv.Apps[0].ReinstallAvailable)
	}

	// Same-version update is refused unless reinstall=true.
	if rec := a.do("POST", "/api/store/apps/ntfy/update", map[string]any{}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), apps.ErrUpToDate) {
		t.Fatalf("same-version without reinstall = %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("POST", "/api/store/apps/ntfy/update", map[string]any{"reinstall": true}); rec.Code != http.StatusOK {
		t.Fatalf("same-version with reinstall = %d %s", rec.Code, rec.Body)
	}
}
