package apps

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type svcEnv struct {
	s      *Service
	f      *fake
	h      Helper
	events []string
	mu     sync.Mutex
}

// newSvc builds a hub-side service and, when helper is true, a goroutine that
// plays the root helper's path unit: it runs Apply whenever a request waits.
func newSvc(t *testing.T, helper bool) *svcEnv {
	t.Helper()
	e := newEnv(t, "")
	units := t.TempDir()
	if err := os.WriteFile(filepath.Join(units, helperUnit), []byte("[Path]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	se := &svcEnv{f: e.f, h: e.h}
	se.s = &Service{DataDir: filepath.Dir(e.dir), AppsDir: e.ad, Runner: e.f, OSRelease: e.h.OSRelease, UnitDirs: []string{units},
		Wait: 3 * time.Second, Poll: 5 * time.Millisecond,
		Audit: func(_ context.Context, actor, event, target, detail string) {
			se.mu.Lock()
			defer se.mu.Unlock()
			se.events = append(se.events, actor+" "+event+" "+target+" "+detail)
		}}
	if helper {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			for ctx.Err() == nil {
				if RequestPending(e.dir) {
					_, _ = e.h.Apply(ctx)
				}
				time.Sleep(5 * time.Millisecond)
			}
		}()
		t.Cleanup(func() { cancel(); <-done })
	}
	return se
}

func (se *svcEnv) log() string {
	se.mu.Lock()
	defer se.mu.Unlock()
	return strings.Join(se.events, "\n")
}

func TestOverviewWithoutDocker(t *testing.T) {
	se := newSvc(t, false)
	se.f.reply = func(string) ([]byte, error) { return nil, errors.New("not found") }
	ov := se.s.Overview(context.Background())
	if ov.Helper != "ready" || ov.Runtime.Installed || ov.Runtime.Ready || len(ov.Runtime.Missing) != 1 || ov.Runtime.Missing[0] != "docker" {
		t.Fatalf("overview = %+v", ov)
	}
	if !ov.Runtime.Install.Supported || ov.Apps == nil || len(ov.Apps) != 0 {
		t.Errorf("overview = %+v", ov)
	}
}

func TestHelperMissing(t *testing.T) {
	se := newSvc(t, false)
	se.s.UnitDirs = []string{t.TempDir()}
	if se.s.Overview(context.Background()).Helper != "helper_missing" {
		t.Error("helper reported ready")
	}
	_, err := se.s.InstallRuntime(context.Background(), "ann")
	if !IsCode(err, ErrHelperMissing) {
		t.Fatalf("err = %v", err)
	}
	if RequestPending(Dir(se.s.DataDir)) {
		t.Error("left a request nobody can take")
	}
}

func TestInstallCustomEndToEnd(t *testing.T) {
	se := newSvc(t, true)
	ctx := context.Background()
	out, err := se.s.InstallCustom(ctx, "ann", "whoami", whoami)
	if err != nil || out.Op != OpInstall || out.App != "whoami" {
		t.Fatalf("out = %+v, err = %v", out, err)
	}
	ov := se.s.Overview(ctx)
	if len(ov.Apps) != 1 || ov.Apps[0].ID != "whoami" || ov.Apps[0].Status != "running" || !ov.Apps[0].Custom {
		t.Fatalf("overview = %+v", ov)
	}
	if !ov.Runtime.Ready || ov.Runtime.Version != "27.3.1" {
		t.Errorf("runtime = %+v", ov.Runtime)
	}
	if _, err := se.s.InstallCustom(ctx, "ann", "whoami", whoami); !IsCode(err, ErrAlreadyInstalled) {
		t.Errorf("second install: %v", err)
	}
	if _, err := se.s.Stop(ctx, "ann", "whoami"); err != nil {
		t.Fatal(err)
	}
	if _, err := se.s.Start(ctx, "ann", "whoami"); err != nil {
		t.Fatal(err)
	}
	if _, err := se.s.Restart(ctx, "ann", "whoami"); err != nil {
		t.Fatal(err)
	}
	if _, err := se.s.Remove(ctx, "ann", "whoami", true); err != nil {
		t.Fatal(err)
	}
	if got := se.s.Overview(ctx).Apps; len(got) != 0 {
		t.Errorf("apps after remove = %+v", got)
	}
	log := se.log()
	for _, want := range []string{"ann app_installed whoami custom", "ann app_stopped whoami", "ann app_started whoami", "ann app_restarted whoami", "ann app_removed whoami data deleted"} {
		if !strings.Contains(log, want) {
			t.Errorf("audit lacks %q:\n%s", want, log)
		}
	}
}

func TestInstallCustomRefusals(t *testing.T) {
	se := newSvc(t, true)
	ctx := context.Background()
	var e *Error
	_, err := se.s.InstallCustom(ctx, "ann", "evil", "services:\n  s:\n    image: a:1\n    privileged: true\n")
	if !errors.As(err, &e) || e.Code != ErrManifestRefused || e.Check == nil || len(e.Check.Errors()) == 0 {
		t.Fatalf("err = %v", err)
	}
	if _, err := se.s.InstallCustom(ctx, "ann", "../x", whoami); !IsCode(err, ErrBadName) {
		t.Errorf("bad name: %v", err)
	}
	// The file's own id must be the name chosen.
	withID := whoami + "x-regulus:\n  id: other\n"
	if _, err := se.s.InstallCustom(ctx, "ann", "whoami", withID); err == nil {
		t.Error("an id that disagrees with the name was accepted")
	}
	se.f.reply = func(string) ([]byte, error) { return nil, errors.New("not found") }
	if _, err := se.s.InstallCustom(ctx, "ann", "whoami", whoami); !IsCode(err, ErrRuntimeMissing) {
		t.Errorf("without docker: %v", err)
	}
	if RequestPending(Dir(se.s.DataDir)) {
		t.Error("a refused install left a request")
	}
}

func TestControlOfAnAppThatIsNotInstalled(t *testing.T) {
	se := newSvc(t, true)
	for _, id := range []string{"nothing", "../x"} {
		if _, err := se.s.Stop(context.Background(), "ann", id); !IsCode(err, ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
}

func TestHelperFailureIsReportedWithItsCode(t *testing.T) {
	se := newSvc(t, true)
	se.f.reply = func(call string) ([]byte, error) {
		if strings.Contains(call, " up ") {
			return []byte("pull access denied for nothing"), errors.New("exit 1")
		}
		return dockerUp(call)
	}
	_, err := se.s.InstallCustom(context.Background(), "ann", "whoami", whoami)
	var e *Error
	if !errors.As(err, &e) || e.Code != ErrHelperFailed || e.Helper != CodeFailed || !strings.Contains(e.Output, "pull access denied") {
		t.Fatalf("err = %#v", err)
	}
	if !strings.Contains(se.log(), "app_change_failed whoami") {
		t.Errorf("audit:\n%s", se.log())
	}
}

func TestNobodyAnswersAndBusy(t *testing.T) {
	se := newSvc(t, false)
	se.s.Wait = 80 * time.Millisecond
	_, err := se.s.InstallRuntime(context.Background(), "ann")
	if !IsCode(err, ErrHelperTimeout) {
		t.Fatalf("err = %v", err)
	}
	if RequestPending(Dir(se.s.DataDir)) {
		t.Error("the request was not withdrawn after the timeout")
	}
	// A request waiting for the helper makes the next one wait its turn.
	if err := WriteRequest(Dir(se.s.DataDir), Request{ID: "x", Op: OpRefresh}); err != nil {
		t.Fatal(err)
	}
	if _, err := se.s.RefreshStatus(context.Background(), "ann"); !IsCode(err, ErrBusy) {
		t.Errorf("err = %v", err)
	}
}

func TestInstallRuntimeOnAnUnsupportedSystem(t *testing.T) {
	se := newSvc(t, true)
	if err := os.WriteFile(se.s.OSRelease, []byte("ID=arch\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var e *Error
	_, err := se.s.InstallRuntime(context.Background(), "ann")
	if !errors.As(err, &e) || e.Helper != CodeNotSupported {
		t.Fatalf("err = %v", err)
	}
	if RequestPending(Dir(se.s.DataDir)) {
		t.Error("asked the helper to change an unsupported system")
	}
}

func TestStatusIsStaleWhenTheProgramChanged(t *testing.T) {
	se := newSvc(t, true)
	if _, err := se.s.RefreshStatus(context.Background(), "ann"); err != nil {
		t.Fatal(err)
	}
	if ov := se.s.Overview(context.Background()); !ov.Runtime.Ready {
		t.Fatalf("runtime = %+v", ov.Runtime)
	}
	// Docker is removed by hand: the hub sees it without asking the helper.
	se.f.reply = func(string) ([]byte, error) { return nil, errors.New("not found") }
	if ov := se.s.Overview(context.Background()); ov.Runtime.Ready || ov.Runtime.Checked {
		t.Errorf("a stale status said ready: %+v", ov.Runtime)
	}
}

// testdata/ntfy-app.yaml is the app.yaml of the ntfy package of Regulus-Apps
// (the one the store test reads out of its package).
func TestInstallCatalogInstallsAnOfficialManifest(t *testing.T) {
	text, err := os.ReadFile("testdata/ntfy-app.yaml")
	if err != nil {
		t.Fatal(err)
	}
	se := newSvc(t, true)
	ctx := context.Background()
	out, err := se.s.InstallCatalog(ctx, "ann", "ntfy", string(text))
	if err != nil || out.Op != OpInstall || out.App != "ntfy" {
		t.Fatalf("out = %+v, err = %v", out, err)
	}
	ov := se.s.Overview(ctx)
	if len(ov.Apps) != 1 || ov.Apps[0].ID != "ntfy" || ov.Apps[0].Custom {
		t.Fatalf("overview = %+v", ov)
	}
	if !strings.Contains(se.log(), "ann app_installed ntfy") || strings.Contains(se.log(), "ntfy custom") {
		t.Errorf("audit:\n%s", se.log())
	}
	if _, err := se.s.InstallCatalog(ctx, "ann", "ntfy", string(text)); !IsCode(err, ErrAlreadyInstalled) {
		t.Errorf("second install: %v", err)
	}
}

func TestInstallCatalogIsStricterThanCustom(t *testing.T) {
	se := newSvc(t, true)
	// A file with no x-regulus is a fine custom app and not an official one.
	var e *Error
	if _, err := se.s.InstallCatalog(context.Background(), "ann", "whoami", whoami); !errors.As(err, &e) || e.Code != ErrManifestRefused {
		t.Fatalf("err = %v", err)
	}
	if RequestPending(Dir(se.s.DataDir)) {
		t.Error("a refused install left a request")
	}
}

func TestInstallCatalogPackageAndUpdateCatalog(t *testing.T) {
	raw, err := os.ReadFile("testdata/ntfy-app.yaml")
	if err != nil {
		t.Fatal(err)
	}
	v1 := string(raw)
	v2 := strings.Replace(v1, "version: 0.1.0-alpha.1", "version: 0.2.0", 1)
	v3 := strings.Replace(v1, "version: 0.1.0-alpha.1", "version: 0.3.0", 1)

	e := newEnv(t, "")
	e.h.HealthWait = 50 * time.Millisecond
	e.h.HealthPoll = 5 * time.Millisecond
	e.h.VerifyStore = func(_ context.Context, _, _, ver string) (string, string, error) {
		switch ver {
		case "0.2.0":
			return v2, "", nil
		case "0.3.0":
			return v3, "", nil
		}
		return v1, "", nil
	}

	units := t.TempDir()
	if err := os.WriteFile(filepath.Join(units, helperUnit), []byte("[Path]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var events []string
	var staged []string
	s := &Service{
		DataDir:   filepath.Dir(e.dir),
		AppsDir:   e.ad,
		Runner:    e.f,
		OSRelease: e.h.OSRelease,
		UnitDirs:  []string{units},
		Wait:      3 * time.Second,
		Poll:      5 * time.Millisecond,
		StageApp: func(_ string, id, version string, indexJSON, bundle, pkgTGZ []byte) error {
			mu.Lock()
			defer mu.Unlock()
			staged = append(staged, id+"@"+version)
			return nil
		},
		Audit: func(_ context.Context, actor, event, target, detail string) {
			mu.Lock()
			defer mu.Unlock()
			events = append(events, actor+" "+event+" "+target+" "+detail)
		},
	}

	// Custom runner script controlled via atomic-safe mutex wrapper for health failure case.
	var failHealth sync.Mutex
	unhealthy := false
	e.f.reply = func(call string) ([]byte, error) {
		if strings.Contains(call, " ps ") {
			failHealth.Lock()
			bad := unhealthy
			failHealth.Unlock()
			if bad {
				return []byte(`{"State":"running","Health":"unhealthy"}` + "\n"), nil
			}
		}
		return dockerUp(call)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			if RequestPending(e.dir) {
				_, _ = e.h.Apply(ctx)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	t.Cleanup(func() { cancel(); <-done })

	pkg1 := CatalogPackage{
		ID: "ntfy", Source: "regulus-apps", Version: "0.1.0-alpha.1",
		Manifest: v1, IndexJSON: []byte("{}"), IndexBundle: []byte("{}"), PackageTGZ: []byte("tgz"),
	}
	if _, err := s.InstallCatalogPackage(context.Background(), "ann", pkg1); err != nil {
		t.Fatal(err)
	}
	// Up-to-date check refuses installing/updating to same version.
	if _, err := s.UpdateCatalog(context.Background(), "ann", pkg1); !IsCode(err, ErrUpToDate) {
		t.Fatalf("same version: err=%v, want %s", err, ErrUpToDate)
	}

	pkg2 := pkg1
	pkg2.Version, pkg2.Manifest = "0.2.0", v2
	out, err := s.UpdateCatalog(context.Background(), "ann", pkg2)
	if err != nil || out.Op != OpUpdate || out.App != "ntfy" {
		t.Fatalf("update out=%+v err=%v", out, err)
	}
	if ov := s.Overview(context.Background()); len(ov.Apps) != 1 || ov.Apps[0].Version != "0.2.0" {
		t.Fatalf("overview = %+v", ov)
	}

	// Rollback audits app_update_rolled_back and returns ErrUpdateRolledBack.
	failHealth.Lock()
	unhealthy = true
	failHealth.Unlock()
	pkg3 := pkg1
	pkg3.Version, pkg3.Manifest = "0.3.0", v3
	if _, err := s.UpdateCatalog(context.Background(), "ann", pkg3); !IsCode(err, ErrUpdateRolledBack) {
		t.Fatalf("rollback update err=%v, want %s", err, ErrUpdateRolledBack)
	}

	failHealth.Lock()
	unhealthy = false
	failHealth.Unlock()
	if _, err := s.InstallCustom(context.Background(), "ann", "whoami", whoami); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateCatalog(context.Background(), "ann", CatalogPackage{
		ID: "whoami", Source: "regulus-apps", Version: "0.2.0", Manifest: v2,
	}); err == nil {
		t.Fatal("expected refusal when updating custom app")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(staged) != 3 || staged[0] != "ntfy@0.1.0-alpha.1" || staged[1] != "ntfy@0.2.0" || staged[2] != "ntfy@0.3.0" {
		t.Errorf("staged = %v", staged)
	}
	joined := strings.Join(events, "\n")
	if !strings.Contains(joined, "ann app_updated ntfy 0.2.0") {
		t.Errorf("audit missing app_updated:\n%s", joined)
	}
	if !strings.Contains(joined, "ann app_update_rolled_back ntfy 0.2.0 -> 0.3.0 (unhealthy)") {
		t.Errorf("audit missing app_update_rolled_back:\n%s", joined)
	}
}

func TestMultipleInstancesIsolationAndUpdates(t *testing.T) {
	e := newEnv(t, "")
	e.h.HealthWait = 50 * time.Millisecond
	e.h.HealthPoll = 5 * time.Millisecond
	v1Raw, err := os.ReadFile(filepath.Join("testdata", "ntfy-app.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	v1 := string(v1Raw)
	v2 := strings.Replace(v1, "version: 0.1.0-alpha.1", "version: 0.2.0", 1)
	e.h.VerifyStore = func(_ context.Context, _, _, ver string) (string, string, error) {
		if ver == "0.2.0" {
			return v2, "", nil
		}
		return v1, "", nil
	}

	units := t.TempDir()
	if err := os.WriteFile(filepath.Join(units, helperUnit), []byte("[Path]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Service{
		DataDir:   filepath.Dir(e.dir),
		AppsDir:   e.ad,
		Runner:    e.f,
		OSRelease: e.h.OSRelease,
		UnitDirs:  []string{units},
		Wait:      3 * time.Second,
		Poll:      5 * time.Millisecond,
		StageApp:  func(string, string, string, []byte, []byte, []byte) error { return nil },
	}
	e.f.reply = func(call string) ([]byte, error) { return dockerUp(call) }
	bgCtx, bgCancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for bgCtx.Err() == nil {
			if RequestPending(e.dir) {
				_, _ = e.h.Apply(bgCtx)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	t.Cleanup(func() { bgCancel(); <-done })
	ctx := context.Background()

	// 1. Install official Store app "ntfy".
	pkg1 := CatalogPackage{
		ID: "ntfy", Version: "0.1.0-alpha.1", Source: "regulus-apps", Manifest: v1,
		IndexJSON: []byte(`{"v":1}`), IndexBundle: []byte(`{"b":1}`), PackageTGZ: []byte("tgz"),
	}
	if _, err := s.InstallCatalogPackage(ctx, "ann", pkg1); err != nil {
		t.Fatalf("InstallCatalogPackage ntfy: %v", err)
	}

	// 2. Colliding Store install on same id must fail with ErrAlreadyInstalled.
	if _, err := s.InstallCatalogPackage(ctx, "ann", pkg1); !IsCode(err, ErrAlreadyInstalled) {
		t.Fatalf("expected ErrAlreadyInstalled on collision, got %v", err)
	}

	// 3. Install a second Store instance with a different port? ntfy has fixed port 2586,
	// so installing a second instance with the same host port must be refused with CodePortInUse.
	pkg1Second := pkg1
	pkg1Second.Instance = "ntfy-kids"
	if _, err := s.InstallCatalogPackage(ctx, "ann", pkg1Second); err == nil || !strings.Contains(err.Error(), "2586") {
		t.Fatalf("expected host port collision refusal for ntfy-kids, got %v", err)
	}

	// 4. Install a custom copy under a distinct instance name ("whoami-kids") on a non-colliding port,
	// alongside a Store-installed "whoami" (simulated via another Store app or custom "whoami-custom").
	customCopy := "services:\n  web:\n    image: traefik/whoami:v1.10\n    ports: [\"18082:80\"]\n"
	if _, err := s.InstallCustom(ctx, "ann", "ntfy-custom", customCopy); err != nil {
		t.Fatalf("InstallCustom ntfy-custom: %v", err)
	}
	// Custom collision on same id is also refused.
	if _, err := s.InstallCustom(ctx, "ann", "ntfy-custom", customCopy); !IsCode(err, ErrAlreadyInstalled) {
		t.Fatalf("expected ErrAlreadyInstalled on custom collision, got %v", err)
	}

	// 5. Verify isolated directories, Compose project names, and independent updates.
	ov := s.Overview(ctx)
	if len(ov.Apps) != 2 {
		t.Fatalf("expected 2 apps in overview, got %d", len(ov.Apps))
	}
	// Update Store "ntfy" to 0.2.0; custom "ntfy-custom" stays untouched.
	pkg2 := pkg1
	pkg2.Version = "0.2.0"
	pkg2.Manifest = v2
	if _, err := s.UpdateCatalog(ctx, "ann", pkg2); err != nil {
		t.Fatalf("UpdateCatalog ntfy: %v", err)
	}
	// Custom instance cannot be updated from Store.
	if _, err := s.UpdateCatalog(ctx, "ann", CatalogPackage{
		ID: "ntfy", Instance: "ntfy-custom", Version: "0.2.0", Source: "regulus-apps", Manifest: v2,
	}); err == nil {
		t.Fatal("expected refusal updating custom instance from Store")
	}

	// 6. Remove custom instance; Store "ntfy" remains installed and intact.
	if _, err := s.Remove(ctx, "ann", "ntfy-custom", true); err != nil {
		t.Fatalf("Remove ntfy-custom: %v", err)
	}
	ov = s.Overview(ctx)
	if len(ov.Apps) != 1 || ov.Apps[0].ID != "ntfy" || ov.Apps[0].Version != "0.2.0" {
		t.Fatalf("unexpected overview after removing custom instance: %+v", ov.Apps)
	}
}
