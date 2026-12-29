package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/store"
)

type fakeStore struct{}

func (fakeStore) Catalogue(context.Context) store.CatalogueJSON {
	latest := "0.1.0"
	return store.CatalogueJSON{
		Sources: []store.SourceJSON{{Name: "regulus-plugins", Trust: "official", State: "ok", IssuedAt: "2026-12-01T09:00:00Z", Expires: "2026-12-22T09:00:00Z"}},
		Plugins: []store.PluginJSON{{ID: "disks", Name: "Disks", Source: "regulus-plugins", Audience: "admin", Latest: &latest,
			Versions: []store.VersionJSON{{Version: "0.1.0", Channel: "stable", Compatible: true,
				Permissions: []store.Permission{{ID: "disks.read", Description: "See disks."}}, Provides: []string{}, Needs: []store.Need{}}}}},
	}
}

func storeAPI(t *testing.T, role auth.Role, src StoreSource) *api {
	t.Helper()
	h := startHub(t)
	a := newAPI(t, h, role)
	a.handler = NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth, Store: src})
	return a
}

func TestStoreCatalogueContract(t *testing.T) {
	t.Parallel()
	rec := storeAPI(t, auth.RoleAdmin, fakeStore{}).do("GET", "/api/store", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	p := body["plugins"].([]any)[0].(map[string]any)
	for _, k := range []string{"id", "name", "description", "source", "homepage", "audience", "installed", "latest", "versions"} {
		if _, ok := p[k]; !ok {
			t.Errorf("plugin has no %q: %v", k, p)
		}
	}
	v := p["versions"].([]any)[0].(map[string]any)
	for _, k := range []string{"version", "channel", "released_at", "compatible", "permissions", "provides", "needs", "unmet_needs", "yanked"} {
		if _, ok := v[k]; !ok {
			t.Errorf("version has no %q: %v", k, v)
		}
	}
	if p["installed"] != nil {
		t.Errorf("installed = %v, want null", p["installed"])
	}
	s := body["sources"].([]any)[0].(map[string]any)
	if s["state"] != "ok" || s["trust"] != "official" {
		t.Errorf("source = %v", s)
	}
}

func TestPluginPinsAreKeptInTheHubSettings(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	pins := hubStorePins{h: h}
	ctx := context.Background()
	if v, ok, err := pins.Pinned(ctx, "hello-world"); err != nil || ok || v != "" {
		t.Fatalf("before any pin: %q %v %v", v, ok, err)
	}
	if err := pins.Pin(ctx, "hello-world", "0.1.0"); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := pins.Pinned(ctx, "hello-world"); err != nil || !ok || v != "0.1.0" {
		t.Fatalf("pinned: %q %v %v", v, ok, err)
	}
	// A second pin replaces it, and Eviction/Unpin removes only that plugin.
	if err := pins.Pin(ctx, "hello-guest", "0.1.0-beta.1"); err != nil {
		t.Fatal(err)
	}
	if err := pins.Unpin(ctx, "hello-world"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := pins.Pinned(ctx, "hello-world"); ok {
		t.Fatal("hello-world is still pinned")
	}
	if v, ok, _ := pins.Pinned(ctx, "hello-guest"); !ok || v != "0.1.0-beta.1" {
		t.Fatalf("hello-guest = %q %v", v, ok)
	}
}

func TestStoreWithoutASourceIsEmptyNotAnError(t *testing.T) {
	t.Parallel()
	rec := storeAPI(t, auth.RoleAdmin, nil).do("GET", "/api/store", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"plugins":[]`) || !strings.Contains(rec.Body.String(), `"sources":[]`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestStoreNeedsThePluginsPermission(t *testing.T) {
	t.Parallel()
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator} {
		a := storeAPI(t, role, fakeStore{})
		if rec := a.do("GET", "/api/store", nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s: GET = %d, want 403", role, rec.Code)
		}
		if rec := a.do("POST", "/api/store/plugins/disks/install", nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s: install = %d, want 403", role, rec.Code)
		}
	}
}

// fakeInstaller records what the handlers pass and answers as told.
type fakeInstaller struct {
	err                               error
	by, id, version, source, lastKind string
}

func (f *fakeInstaller) Install(_ context.Context, by, id, version, source string) (store.Outcome, error) {
	f.lastKind, f.by, f.id, f.version, f.source = "install", by, id, version, source
	return store.Outcome{Plugin: id, Action: "install", Version: "0.1.0", Source: "regulus-plugins"}, f.err
}
func (f *fakeInstaller) Update(_ context.Context, by, id, version string) (store.Outcome, error) {
	f.lastKind, f.by, f.id, f.version = "update", by, id, version
	return store.Outcome{Plugin: id, Action: "install", Version: "0.2.0", From: "0.1.0"}, f.err
}
func (f *fakeInstaller) Remove(_ context.Context, by, id string) (store.Outcome, error) {
	f.lastKind, f.by, f.id = "remove", by, id
	return store.Outcome{Plugin: id, Action: "remove"}, f.err
}
func (f *fakeInstaller) Rollback(_ context.Context, by, id string) (store.Outcome, error) {
	f.lastKind, f.by, f.id = "rollback", by, id
	return store.Outcome{Plugin: id, Action: "rollback", Version: "0.1.0", From: "0.2.0"}, f.err
}
func (f *fakeInstaller) Pin(_ context.Context, by, id string) (store.Outcome, error) {
	f.lastKind, f.by, f.id = "pin", by, id
	return store.Outcome{Plugin: id, Action: "pin", Version: "0.1.0"}, f.err
}
func (f *fakeInstaller) Unpin(_ context.Context, by, id string) (store.Outcome, error) {
	f.lastKind, f.by, f.id = "unpin", by, id
	return store.Outcome{Plugin: id, Action: "unpin", Version: "0.1.0"}, f.err
}

func storeAPIWith(t *testing.T, role auth.Role, in StoreInstaller) *api {
	t.Helper()
	h := startHub(t)
	a := newAPI(t, h, role)
	a.handler = NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth, Store: fakeStore{}, StoreInstaller: in})
	return a
}

func TestStoreLifecycleRoutes(t *testing.T) {
	t.Parallel()
	f := &fakeInstaller{}
	a := storeAPIWith(t, auth.RoleAdmin, f)
	for _, c := range []struct {
		method, path string
		body         any
		kind         string
	}{
		{"POST", "/api/store/plugins/disks/install", map[string]string{"version": "0.1.0", "source": "regulus-plugins"}, "install"},
		{"POST", "/api/store/plugins/disks/update", map[string]string{}, "update"},
		{"DELETE", "/api/store/plugins/disks", nil, "remove"},
		{"POST", "/api/store/plugins/disks/rollback", map[string]string{}, "rollback"},
		{"POST", "/api/store/plugins/disks/pin", map[string]string{}, "pin"},
		{"DELETE", "/api/store/plugins/disks/pin", nil, "unpin"},
	} {
		rec := a.do(c.method, c.path, c.body)
		if rec.Code != http.StatusOK || f.lastKind != c.kind || f.id != "disks" || f.by == "" {
			t.Errorf("%s %s: %d %s (kind %q, id %q, by %q)", c.method, c.path, rec.Code, rec.Body, f.lastKind, f.id, f.by)
		}
	}
}

func TestStoreRefusalsKeepTheirCodeAndStatus(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{&store.Error{CodeStr: store.ErrCodeNotFound, Msg: "x"}, http.StatusNotFound, "plugin_not_found"},
		{&store.Error{CodeStr: store.ErrCodeAlreadyInstalled, Msg: "x"}, http.StatusConflict, "already_installed"},
		{&store.Error{CodeStr: store.ErrCodeHelperTimeout, Msg: "x"}, http.StatusGatewayTimeout, "helper_timeout"},
		{&store.Error{CodeStr: store.ErrCodeHelperFailed, Msg: "x", Helper: store.CodeChecksum}, http.StatusUnprocessableEntity, "helper_failed"},
		{&store.Error{CodeStr: store.ErrCodePluginsOff, Msg: "x"}, http.StatusConflict, "plugins_off"},
		{&store.Error{CodeStr: store.ErrCodeNeedsUnmet, Msg: "x", Extra: map[string]any{"plugin": "disks", "missing": "hello.greet@1"}}, http.StatusConflict, "needs_unmet"},
		{&store.Error{CodeStr: store.ErrCodeRequiredBy, Msg: "x", Extra: map[string]any{"plugin": "disks", "dependents": "hello-guest", "capabilities": "hello.greet@1"}}, http.StatusConflict, "required_by"},
		{&store.Error{CodeStr: store.ErrCodeDependencyCycle, Msg: "x", Extra: map[string]any{"cycle": "a -> b -> a"}}, http.StatusConflict, "dependency_cycle"},
		{&store.Error{CodeStr: store.ErrCodePinned, Msg: "x", Extra: map[string]any{"plugin": "disks", "version": "0.1.0"}}, http.StatusConflict, "plugin_pinned"},
		{&store.Error{CodeStr: store.ErrCodeNoPrevious, Msg: "x", Extra: map[string]any{"plugin": "disks"}}, http.StatusConflict, "no_previous_version"},
		{&store.Error{CodeStr: store.ErrCodeRollbackUnhealthy, Msg: "x", Extra: map[string]any{"plugin": "disks", "version": "0.1.0", "reason": "failed", "restored": "0.2.0"}}, http.StatusUnprocessableEntity, "rollback_unhealthy"},
	} {
		a := storeAPIWith(t, auth.RoleAdmin, &fakeInstaller{err: c.err})
		rec := a.do("POST", "/api/store/plugins/disks/install", map[string]string{})
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != c.status || body["code"] != c.code {
			t.Errorf("%v: %d %s, want %d %s", c.err, rec.Code, rec.Body, c.status, c.code)
		}
	}
}

func TestStoreWritesNeedThePermissionAndTheInstaller(t *testing.T) {
	t.Parallel()
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator} {
		a := storeAPIWith(t, role, &fakeInstaller{})
		for _, m := range [][2]string{{"POST", "/api/store/plugins/disks/install"}, {"POST", "/api/store/plugins/disks/update"}, {"DELETE", "/api/store/plugins/disks"}, {"POST", "/api/store/plugins/disks/rollback"}, {"POST", "/api/store/plugins/disks/pin"}, {"DELETE", "/api/store/plugins/disks/pin"}} {
			if rec := a.do(m[0], m[1], nil); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s %s = %d, want 403", role, m[0], m[1], rec.Code)
			}
		}
	}
	// No installer (plugins off): a clear refusal, never a fake success.
	rec := storeAPIWith(t, auth.RoleAdmin, nil).do("POST", "/api/store/plugins/disks/install", map[string]string{})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "plugins_off") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

// progressInstaller is a fakeInstaller that also reports progress.
type progressInstaller struct {
	fakeInstaller
	p  store.Progress
	ok bool
}

func (f *progressInstaller) Progress() (store.Progress, bool) { return f.p, f.ok }

func TestStoreProgressRoute(t *testing.T) {
	t.Parallel()
	type answer struct {
		Progress *struct {
			Plugin  string `json:"plugin"`
			Action  string `json:"action"`
			State   string `json:"state"`
			Step    string `json:"step"`
			Percent int    `json:"percent"`
			Code    string `json:"code"`
			Helper  string `json:"helper_code"`
		} `json:"progress"`
	}
	read := func(a *api) (int, answer) {
		rec := a.do("GET", "/api/store/progress", nil)
		var out answer
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	// The operation in progress, with the step and the percentage.
	in := &progressInstaller{p: store.Progress{Plugin: "disks", Action: "install", State: store.ProgressRunning, Step: store.StepDownloading, Percent: 42}, ok: true}
	code, out := read(storeAPIWith(t, auth.RoleAdmin, in))
	if code != http.StatusOK || out.Progress == nil || out.Progress.Step != "downloading" || out.Progress.Percent != 42 || out.Progress.Plugin != "disks" {
		t.Fatalf("running: %d %+v", code, out)
	}
	// A failed one carries its codes, not text to show.
	in = &progressInstaller{p: store.Progress{Plugin: "disks", Action: "update", State: store.ProgressFailed, Percent: -1, Code: store.ErrCodeHelperFailed, Helper: store.CodeChecksum}, ok: true}
	if _, out = read(storeAPIWith(t, auth.RoleAdmin, in)); out.Progress == nil || out.Progress.State != "failed" || out.Progress.Code != "helper_failed" || out.Progress.Helper != "checksum" {
		t.Fatalf("failed: %+v", out)
	}
	// Nothing in progress, an installer that does not report, and no installer at all: null.
	for name, in := range map[string]StoreInstaller{"idle": &progressInstaller{}, "no progress source": &fakeInstaller{}, "plugins off": nil} {
		if code, out = read(storeAPIWith(t, auth.RoleAdmin, in)); code != http.StatusOK || out.Progress != nil {
			t.Errorf("%s: %d %+v", name, code, out)
		}
	}
	// It is for those who manage plugins.
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator} {
		if code, _ := read(storeAPIWith(t, role, &progressInstaller{})); code != http.StatusForbidden {
			t.Errorf("%s = %d, want 403", role, code)
		}
	}
}

// repairInstaller adds the repair side to fakeInstaller.
type repairInstaller struct {
	fakeInstaller
	diag store.Diagnosis
}

func (f *repairInstaller) Diagnose(id string) (store.Diagnosis, error) { return f.diag, f.err }
func (f *repairInstaller) Repair(_ context.Context, by, id string) (store.Outcome, error) {
	f.lastKind, f.by, f.id = "repair", by, id
	return store.Outcome{Plugin: id, Action: "repair", Actions: []string{"pointed current at version 0.1.0"}}, f.err
}

// raw sends a request the way the dashboard's fetch does, with the headers the
// caller gives and nothing else: a.do always sets Content-Type, which is why
// the removal that sent no body passed every test (#573).
func (a *api) raw(method, path, contentType, body string) *httptest.ResponseRecorder {
	a.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.AddCookie(a.cookie)
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, req)
	return rec
}

// The store's three changes need a JSON body through the real router; the
// dashboard sends {} for each, and a DELETE with no body is refused (#573).
func TestStoreChangesThroughTheRealRouterNeedAJSONBody(t *testing.T) {
	t.Parallel()
	f := &repairInstaller{}
	a := storeAPIWith(t, auth.RoleAdmin, f)
	for _, c := range []struct{ method, path, kind string }{
		{"POST", "/api/store/plugins/disks/install", "install"},
		{"POST", "/api/store/plugins/disks/update", "update"},
		{"DELETE", "/api/store/plugins/disks", "remove"},
		{"POST", "/api/store/plugins/disks/repair", "repair"},
		{"POST", "/api/store/plugins/disks/rollback", "rollback"},
		{"POST", "/api/store/plugins/disks/pin", "pin"},
		{"DELETE", "/api/store/plugins/disks/pin", "unpin"},
	} {
		f.lastKind = ""
		if rec := a.raw(c.method, c.path, "", ""); rec.Code != http.StatusUnsupportedMediaType || f.lastKind != "" {
			t.Errorf("%s %s with no body: %d, want 415 and no call", c.method, c.path, rec.Code)
		}
		if rec := a.raw(c.method, c.path, "application/json", "{}"); rec.Code != http.StatusOK || f.lastKind != c.kind {
			t.Errorf("%s %s with {}: %d %s (kind %q)", c.method, c.path, rec.Code, rec.Body, f.lastKind)
		}
	}
}

func TestStoreDiagnosisAndRepairRoutes(t *testing.T) {
	t.Parallel()
	f := &repairInstaller{diag: store.Diagnosis{Plugin: "disks", Present: true, Findings: []store.Finding{{Code: store.FindingCurrentBroken, Fixable: true}}}}
	a := storeAPIWith(t, auth.RoleAdmin, f)
	rec := a.raw("GET", "/api/store/plugins/disks/diagnosis", "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"current_broken"`) {
		t.Fatalf("diagnosis: %d %s", rec.Code, rec.Body)
	}
	rec = a.do("POST", "/api/store/plugins/disks/repair", map[string]string{})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pointed current") || f.by == "" {
		t.Fatalf("repair: %d %s", rec.Code, rec.Body)
	}
	f.err = &store.Error{CodeStr: store.ErrCodeNotInstalled, Msg: "disks is not installed"}
	if rec := a.do("POST", "/api/store/plugins/disks/repair", map[string]string{}); rec.Code != http.StatusNotFound {
		t.Fatalf("not installed: %d", rec.Code)
	}
	// A stand-in installer that cannot repair answers like plugins off, not a 500.
	b := storeAPIWith(t, auth.RoleAdmin, &fakeInstaller{})
	if rec := b.do("POST", "/api/store/plugins/disks/repair", map[string]string{}); rec.Code != http.StatusConflict {
		t.Fatalf("no repairer: %d", rec.Code)
	}
	// An installer without rollback or pin answers the same way.
	type noRollback struct{ StoreInstaller }
	nb := storeAPIWith(t, auth.RoleAdmin, &noRollback{StoreInstaller: &fakeInstaller{}})
	for _, m := range [][2]string{{"POST", "/api/store/plugins/disks/rollback"}, {"POST", "/api/store/plugins/disks/pin"}, {"DELETE", "/api/store/plugins/disks/pin"}} {
		if rec := nb.do(m[0], m[1], map[string]string{}); rec.Code != http.StatusConflict {
			t.Errorf("%s %s without the capability: %d, want 409", m[0], m[1], rec.Code)
		}
	}
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator} {
		c := storeAPIWith(t, role, f)
		if rec := c.do("POST", "/api/store/plugins/disks/repair", map[string]string{}); rec.Code != http.StatusForbidden {
			t.Errorf("%s: repair = %d, want 403", role, rec.Code)
		}
	}
}

// readyInstaller is a fakeInstaller that says whether it can work (#524).
type readyInstaller struct {
	fakeInstaller
	state string
}

func (f *readyInstaller) Readiness() store.Readiness { return store.Readiness{State: f.state} }

func TestStoreCatalogueSaysWhetherAnInstallCanWork(t *testing.T) {
	t.Parallel()
	for _, state := range []string{store.ReadyOK, store.ReadyPluginsOff, store.ReadyHelperMissing} {
		a := storeAPIWith(t, auth.RoleAdmin, &readyInstaller{state: state})
		rec := a.do("GET", "/api/store", nil)
		var body struct {
			Installer *struct {
				State string `json:"state"`
			} `json:"installer"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != http.StatusOK || body.Installer == nil || body.Installer.State != state {
			t.Errorf("%s: %d %s", state, rec.Code, rec.Body)
		}
	}
	// An installer that cannot tell says nothing: the page then offers the buttons.
	rec := storeAPIWith(t, auth.RoleAdmin, &fakeInstaller{}).do("GET", "/api/store", nil)
	if strings.Contains(rec.Body.String(), `"installer"`) {
		t.Errorf("an installer without Readiness was reported: %s", rec.Body)
	}
}

type fakeMixedStore struct{}

func (fakeMixedStore) Catalogue(context.Context) store.CatalogueJSON {
	latest := "0.1.0"
	return store.CatalogueJSON{
		Sources: []store.SourceJSON{
			{Name: "regulus-plugins", Type: "plugins", Trust: "official", State: "ok"},
			{Name: "regulus-apps", Type: "apps", Trust: "official", State: "ok"},
		},
		Plugins: []store.PluginJSON{{ID: "disks", Name: "Disks", Source: "regulus-plugins", Audience: "admin", Latest: &latest}},
		Apps: []store.AppJSON{{
			ID:     "ntfy",
			Source: "regulus-apps",
			Latest: &latest,
			Title:  store.Text{EN: "ntfy", IT: "ntfy"},
		}},
		AppNodes: &store.AppNodesSummaryJSON{Ready: 2, Unknown: []string{}},
	}
}

func TestStoreAccessForAppsManageOnlyUser(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	ctx := context.Background()
	admin, _, _, err := h.auth.Setup(ctx, h.auth.SetupToken(), "admin", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.auth.CreateRole(ctx, admin, "apps-only", "", []string{auth.PermAppsManage}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.auth.CreateRole(ctx, admin, "plugins-only", "", []string{auth.PermPluginsManage}); err != nil {
		t.Fatal(err)
	}
	as := func(username string, role auth.Role) *api {
		t.Helper()
		if _, err := h.auth.CreateUser(ctx, admin, username, "correct horse battery", role); err != nil {
			t.Fatal(err)
		}
		_, session, _, err := h.auth.Login(ctx, "1.1.1.1", username, "correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		return &api{
			t:       t,
			handler: NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Log: quiet(), Auth: h.auth, Store: fakeMixedStore{}, StoreInstaller: &readyInstaller{state: store.ReadyOK}}),
			cookie:  &http.Cookie{Name: auth.CookieName, Value: session},
		}
	}

	// Viewer has neither permission -> 403.
	if rec := as("viewer1", auth.RoleViewer).do("GET", "/api/store", nil); rec.Code != http.StatusForbidden {
		t.Errorf("viewer = %d, want 403", rec.Code)
	}

	// apps.manage-only receives only apps sources/apps and no plugins or installer.
	rec := as("appsuser", "apps-only").do("GET", "/api/store", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("apps-only = %d %s", rec.Code, rec.Body)
	}
	var got store.CatalogueJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Sources) != 1 || got.Sources[0].Type != "apps" || len(got.Apps) != 1 || got.AppNodes == nil || got.AppNodes.Ready != 2 {
		t.Errorf("apps-only store = %+v", got)
	}
	if len(got.Plugins) != 0 || got.Installer != nil {
		t.Errorf("apps-only must not see plugins or installer: %+v", got)
	}

	// plugins.manage-only receives only plugins and installer, no apps/app_nodes.
	rec = as("pluginsuser", "plugins-only").do("GET", "/api/store", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("plugins-only = %d %s", rec.Code, rec.Body)
	}
	got = store.CatalogueJSON{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Sources) != 1 || got.Sources[0].Type != "plugins" || len(got.Plugins) != 1 || got.Installer == nil {
		t.Errorf("plugins-only store = %+v", got)
	}
	if len(got.Apps) != 0 || got.AppNodes != nil {
		t.Errorf("plugins-only must not see apps or app_nodes: %+v", got)
	}
}
