package store

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/plugin"
	"github.com/CodexCircle/Regulus/internal/update"
)

// The tests here run the store with two test plugins, hello-world (provides
// hello.greet@1) and hello-guest (needs hello.greet@1 and, optionally,
// mail.send@1), through the hub's Installer and the root Applier (#517, #518).

type reqPlugin struct {
	id, version string
	provides    []string
	needs       []Need
}

type mapPins struct {
	mu sync.Mutex
	m  map[string]string
}

func (p *mapPins) Pinned(_ context.Context, id string) (string, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	v, ok := p.m[id]
	return v, ok, nil
}
func (p *mapPins) Pin(_ context.Context, id, version string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.m[id] = version
	return nil
}
func (p *mapPins) Unpin(_ context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.m, id)
	return nil
}

type reqEnv struct {
	t       *testing.T
	data    string
	plugins string
	pkgs    map[string][]byte
	specs   []reqPlugin
	srv     *httptest.Server
	svc     *Service
	inst    *Installer
	app     *Applier
	ver     *fakeVerifier
	pins    *mapPins
	mu      sync.Mutex
	health  map[string]string
	audits  []string
	reqN    int
}

func reqManifest(s reqPlugin) string {
	var b strings.Builder
	b.WriteString("id: " + s.id + "\nversion: " + s.version + "\nname: " + s.id + "\napi: 1\nrequires: \">=0.4.0-alpha.1\"\n")
	b.WriteString("components:\n  ui:\n    module: ui/main.js\n")
	if len(s.provides) > 0 {
		b.WriteString("provides:\n")
		for _, p := range s.provides {
			b.WriteString("  - " + p + "\n")
		}
	}
	if len(s.needs) > 0 {
		b.WriteString("needs:\n")
		for _, n := range s.needs {
			b.WriteString("  - capability: " + n.Capability + "\n")
			if n.Optional {
				b.WriteString("    optional: true\n")
			}
		}
	}
	return b.String()
}

func newReqEnv(t *testing.T, specs ...reqPlugin) *reqEnv {
	t.Helper()
	e := &reqEnv{t: t, data: t.TempDir(), pkgs: map[string][]byte{}, specs: specs, ver: &fakeVerifier{},
		pins: &mapPins{m: map[string]string{}}, health: map[string]string{}}
	e.plugins = filepath.Join(t.TempDir(), "plugins")
	if err := os.MkdirAll(e.plugins, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, s := range specs {
		e.pkgs[s.id+"/"+s.version] = pkg(t,
			entry{name: s.id + "/", typ: tar.TypeDir, mode: 0o755},
			entry{name: s.id + "/plugin.yaml", mode: 0o644, body: reqManifest(s)},
			entry{name: s.id + "/ui/main.js", mode: 0o644, body: "export {}"},
		)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(e.index()) })
	mux.HandleFunc("/index.json.sigstore.json", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{}")) })
	mux.HandleFunc("/pkg/", func(w http.ResponseWriter, r *http.Request) {
		if b, ok := e.pkgs[strings.TrimPrefix(r.URL.Path, "/pkg/")]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	})
	e.srv = httptest.NewServer(mux)
	t.Cleanup(e.srv.Close)
	src := Source{Name: "test", URL: e.srv.URL + "/index.json", Trust: TrustCustom, Signer: "s"}
	e.svc = New(Options{
		Sources: []Source{src}, Verifier: e.ver, Now: func() time.Time { return t0 }, TTL: time.Nanosecond,
		Env:       func() Env { return Env{Machine: Machine{OS: runtime.GOOS, Arch: runtime.GOARCH}} },
		Installed: e.installed,
	})
	e.svc.o.HubChannel = func(context.Context) update.Channel { return update.Alpha }
	e.inst = &Installer{Service: e.svc, DataDir: e.data, PluginsDir: e.plugins, Pins: e.pins,
		Poll: 5 * time.Millisecond, Wait: 5 * time.Second, HealthWait: 100 * time.Millisecond, HealthPoll: 5 * time.Millisecond,
		Reload: func() {},
		Health: func(id string) (string, string, bool) {
			e.mu.Lock()
			defer e.mu.Unlock()
			if state := e.health[id]; state != "" {
				return state, "boom", true
			}
			return "loaded", "", true
		},
		Audit: func(_ context.Context, _, event, target, detail string) {
			e.audits = append(e.audits, event+" "+target+" "+detail)
		},
	}
	e.app = &Applier{DataDir: e.data, StateDir: t.TempDir(), PluginsDir: e.plugins, Sources: []Source{src}, Verifier: e.ver,
		Machine: Machine{OS: runtime.GOOS, Arch: runtime.GOARCH}, Now: func() time.Time { return t0 }, OwnerUID: os.Getuid()}
	return e
}

func (e *reqEnv) installed() map[string]InstalledInfo {
	m := map[string]InstalledInfo{}
	for _, p := range plugin.ListInstalled(e.plugins) {
		needs := make([]Need, 0, len(p.Needs))
		for _, n := range p.Needs {
			needs = append(needs, Need{Capability: n.Capability, Optional: n.Optional})
		}
		in := InstalledInfo{Version: p.Version, Source: p.Source, Previous: p.Previous, Provides: p.Provides, Needs: needs}
		if _, ok := e.pins.m[p.ID]; ok {
			in.Pinned = true
		}
		m[p.ID] = in
	}
	return m
}

func (e *reqEnv) index() []byte {
	ix := Index{Format: 1, Source: "test", IssuedAt: t0.Add(-time.Hour), Expires: t0.Add(24 * time.Hour)}
	byID := map[string]*IndexPlugin{}
	var order []string
	for _, s := range e.specs {
		b := e.pkgs[s.id+"/"+s.version]
		sum := sha256.Sum256(b)
		p := byID[s.id]
		if p == nil {
			p = &IndexPlugin{ID: s.id, Name: s.id, Description: "test", Audience: "admin"}
			byID[s.id] = p
			order = append(order, s.id)
		}
		p.Versions = append(p.Versions, IndexVersion{Version: s.version, Channel: "stable", ReleasedAt: "2026-11-28T10:00:00Z",
			API: 1, Requires: ">=0.4.0-alpha.1", Provides: s.provides, Needs: s.needs,
			Permissions: []Permission{{ID: s.id + ".greet", Description: "Say hello."}},
			Artifacts: []Artifact{{OS: runtime.GOOS, Arch: runtime.GOARCH, URL: e.srv.URL + "/pkg/" + s.id + "/" + s.version,
				SHA256: hex.EncodeToString(sum[:]), Size: int64(len(b))}}})
	}
	for _, id := range order {
		ix.Plugins = append(ix.Plugins, *byID[id])
	}
	b, _ := json.Marshal(ix)
	return b
}

func (e *reqEnv) do(fn func() (Outcome, error)) (Outcome, error) {
	e.t.Helper()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			if RequestPending(ApplyDir(e.data)) {
				_, _ = e.app.Apply(context.Background())
				continue
			}
			time.Sleep(2 * time.Millisecond)
		}
	}()
	out, err := fn()
	close(stop)
	<-done
	return out, err
}

func reqCode(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code()
	}
	return "?" + err.Error()
}

func TestTheStoreEnforcesTheNeedsOfHelloGuest(t *testing.T) {
	ctx := context.Background()
	e := newReqEnv(t,
		reqPlugin{id: "hello-world", version: "0.1.0", provides: []string{"hello.greet@1"}},
		reqPlugin{id: "hello-guest", version: "0.1.0", needs: []Need{{Capability: "hello.greet@1"}, {Capability: "mail.send@1", Optional: true}}},
	)
	// The catalogue says what is missing before anything is installed.
	cat := e.svc.Catalogue(ctx)
	var guest *PluginJSON
	for i := range cat.Plugins {
		if cat.Plugins[i].ID == "hello-guest" {
			guest = &cat.Plugins[i]
		}
	}
	if guest == nil || len(guest.Versions) != 1 || len(guest.Versions[0].UnmetNeeds) != 1 || guest.Versions[0].UnmetNeeds[0] != "hello.greet@1" {
		t.Fatalf("catalogue guest = %+v", guest)
	}
	// Installing hello-guest first is refused with needs_unmet, naming both.
	_, err := e.do(func() (Outcome, error) { return e.inst.Install(ctx, "ann", "hello-guest", "", "") })
	var se *Error
	if !errors.As(err, &se) || se.Code() != ErrCodeNeedsUnmet || se.Args()["plugin"] != "hello-guest" || se.Args()["missing"] != "hello.greet@1" {
		t.Fatalf("install guest without world: %v (%v)", err, se)
	}
	if _, ok := e.inst.find("hello-guest"); ok {
		t.Fatal("hello-guest was installed without its provider")
	}
	// With hello-world installed the need is met and the optional one is not required.
	if _, err := e.do(func() (Outcome, error) { return e.inst.Install(ctx, "ann", "hello-world", "", "") }); err != nil {
		t.Fatal(err)
	}
	cat = e.svc.Catalogue(ctx)
	for _, p := range cat.Plugins {
		if p.ID == "hello-guest" && len(p.Versions[0].UnmetNeeds) != 0 {
			t.Fatalf("unmet after installing the provider: %v", p.Versions[0].UnmetNeeds)
		}
	}
	if _, err := e.do(func() (Outcome, error) { return e.inst.Install(ctx, "ann", "hello-guest", "", "") }); err != nil {
		t.Fatal(err)
	}
	// Removing the only provider is blocked and names who depends on it.
	_, err = e.do(func() (Outcome, error) { return e.inst.Remove(ctx, "ann", "hello-world") })
	if !errors.As(err, &se) || se.Code() != ErrCodeRequiredBy || se.Args()["dependents"] != "hello-guest" || se.Args()["capabilities"] != "hello.greet@1" {
		t.Fatalf("remove provider: %v (%+v)", err, se)
	}
	if _, ok := e.inst.find("hello-world"); !ok {
		t.Fatal("hello-world was removed although hello-guest needs it")
	}
}

func TestAnUpdateThatStopsProvidingANeededCapabilityIsBlocked(t *testing.T) {
	ctx := context.Background()
	e := newReqEnv(t,
		reqPlugin{id: "hello-world", version: "0.1.0", provides: []string{"hello.greet@1"}},
		reqPlugin{id: "hello-world", version: "0.2.0"},
		reqPlugin{id: "hello-guest", version: "0.1.0", needs: []Need{{Capability: "hello.greet@1"}}},
	)
	if _, err := e.do(func() (Outcome, error) { return e.inst.Install(ctx, "ann", "hello-world", "0.1.0", "") }); err != nil {
		t.Fatal(err)
	}
	if _, err := e.do(func() (Outcome, error) { return e.inst.Install(ctx, "ann", "hello-guest", "", "") }); err != nil {
		t.Fatal(err)
	}
	_, err := e.do(func() (Outcome, error) { return e.inst.Update(ctx, "ann", "hello-world", "") })
	var se *Error
	if !errors.As(err, &se) || se.Code() != ErrCodeRequiredBy || se.Args()["dependents"] != "hello-guest" || se.Args()["capabilities"] != "hello.greet@1" {
		t.Fatalf("update stopping the provision: %v (%+v)", err, se)
	}
	cur, ok := e.inst.find("hello-world")
	if !ok || cur.Version != "0.1.0" {
		t.Fatalf("hello-world = %+v, want still 0.1.0", cur)
	}
}

func TestTheHelperEnforcesRequirementsToo(t *testing.T) {
	// The requests are handed straight to the root helper, as if the hub had
	// skipped its own checks.
	stage := func(e *reqEnv, id, version string) {
		e.t.Helper()
		dir := stagedDir(e.data, id, version)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			e.t.Fatal(err)
		}
		for n, b := range map[string][]byte{stagedIndex: e.index(), stagedBundle: []byte("{}"), stagedPackage: e.pkgs[id+"/"+version]} {
			if err := os.WriteFile(filepath.Join(dir, n), b, 0o600); err != nil {
				e.t.Fatal(err)
			}
		}
	}
	apply := func(e *reqEnv, req Request) Result {
		e.t.Helper()
		if err := os.MkdirAll(ApplyDir(e.data), 0o750); err != nil {
			e.t.Fatal(err)
		}
		req.ID = "r" + string(rune('a'+e.reqN))
		e.reqN++
		if err := WriteRequest(ApplyDir(e.data), req); err != nil {
			e.t.Fatal(err)
		}
		res, err := e.app.Apply(context.Background())
		if err != nil && res.Outcome == "" {
			e.t.Fatal(err)
		}
		return res
	}
	install := func(e *reqEnv, id, version string) Result {
		e.t.Helper()
		stage(e, id, version)
		return apply(e, Request{Action: ActionInstall, Plugin: id, Version: version, Source: "test"})
	}

	e := newReqEnv(t,
		reqPlugin{id: "hello-world", version: "0.1.0", provides: []string{"hello.greet@1"}},
		reqPlugin{id: "hello-guest", version: "0.1.0", needs: []Need{{Capability: "hello.greet@1"}}},
	)
	// The guest alone is refused.
	if res := install(e, "hello-guest", "0.1.0"); res.Outcome != OutcomeFailed || res.Code != ErrCodeNeedsUnmet {
		t.Fatalf("helper install guest without provider = %+v", res)
	}
	if res := install(e, "hello-world", "0.1.0"); res.Outcome != OutcomeApplied {
		t.Fatalf("helper install world = %+v", res)
	}
	if res := install(e, "hello-guest", "0.1.0"); res.Outcome != OutcomeApplied {
		t.Fatalf("helper install guest = %+v", res)
	}
	// The provider cannot be removed while the guest needs it.
	if res := apply(e, Request{Action: ActionRemove, Plugin: "hello-world"}); res.Outcome != OutcomeFailed || res.Code != ErrCodeRequiredBy {
		t.Fatalf("helper remove provider = %+v", res)
	}
	if _, ok := os.Lstat(filepath.Join(e.plugins, "hello-world", "current")); ok != nil {
		t.Fatal("the helper removed the provider although the guest needs it")
	}
	// No previous version: a rollback says so.
	if res := apply(e, Request{Action: ActionRollback, Plugin: "hello-world"}); res.Outcome != OutcomeFailed || res.Code != ErrCodeNoPrevious {
		t.Fatalf("helper rollback without previous = %+v", res)
	}
}

func TestAPluginNeedingItselfThroughAnotherIsACycle(t *testing.T) {
	a := plugin.Requirement{ID: "a", Provides: []string{"a.cap@1"}, Needs: []plugin.Need{{Capability: "b.cap@1"}}}
	b := plugin.Requirement{ID: "b", Provides: []string{"b.cap@1"}, Needs: []plugin.Need{{Capability: "a.cap@1"}}}
	e := checkChange(a, nil, []plugin.Requirement{b})
	var se *Error
	if !errors.As(e, &se) || se.Code() != ErrCodeDependencyCycle || se.Args()["cycle"] != "a -> b -> a" {
		t.Fatalf("cycle check = %v", e)
	}
}

func TestStoreRollbackAndPin(t *testing.T) {
	ctx := context.Background()
	e := newReqEnv(t,
		reqPlugin{id: "hello-world", version: "0.1.0", provides: []string{"hello.greet@1"}},
		reqPlugin{id: "hello-world", version: "0.2.0", provides: []string{"hello.greet@1"}},
	)
	if _, err := e.do(func() (Outcome, error) { return e.inst.Install(ctx, "ann", "hello-world", "0.1.0", "") }); err != nil {
		t.Fatal(err)
	}
	// Nothing to roll back to after a fresh install.
	_, err := e.do(func() (Outcome, error) { return e.inst.Rollback(ctx, "ann", "hello-world") })
	var se *Error
	if !errors.As(err, &se) || se.Code() != ErrCodeNoPrevious || se.Args()["plugin"] != "hello-world" {
		t.Fatalf("rollback without previous = %v", err)
	}
	// Pin the installed version: an update is refused.
	out, err := e.inst.Pin(ctx, "ann", "hello-world")
	if err != nil || out.Action != "pin" || out.Version != "0.1.0" {
		t.Fatalf("pin = %+v, %v", out, err)
	}
	_, err = e.do(func() (Outcome, error) { return e.inst.Update(ctx, "ann", "hello-world", "") })
	if !errors.As(err, &se) || se.Code() != ErrCodePinned || se.Args()["version"] != "0.1.0" {
		t.Fatalf("update pinned = %v", err)
	}
	// Unpin and update: the previous version stays on disk.
	if _, err := e.inst.Unpin(ctx, "ann", "hello-world"); err != nil {
		t.Fatal(err)
	}
	out, err = e.do(func() (Outcome, error) { return e.inst.Update(ctx, "ann", "hello-world", "") })
	if err != nil || out.Version != "0.2.0" || out.From != "0.1.0" {
		t.Fatalf("update = %+v, %v", out, err)
	}
	cur, _ := e.inst.find("hello-world")
	if cur.Version != "0.2.0" || cur.Previous != "0.1.0" {
		t.Fatalf("installed after update = %+v", cur)
	}
	// A pinned plugin cannot be rolled back either.
	if _, err := e.inst.Pin(ctx, "ann", "hello-world"); err != nil {
		t.Fatal(err)
	}
	_, err = e.do(func() (Outcome, error) { return e.inst.Rollback(ctx, "ann", "hello-world") })
	if !errors.As(err, &se) || se.Code() != ErrCodePinned || se.Args()["version"] != "0.2.0" {
		t.Fatalf("rollback pinned = %v", err)
	}
	if _, err := e.inst.Unpin(ctx, "ann", "hello-world"); err != nil {
		t.Fatal(err)
	}
	out, err = e.do(func() (Outcome, error) { return e.inst.Rollback(ctx, "ann", "hello-world") })
	if err != nil || out.Action != "rollback" || out.Version != "0.1.0" || out.From != "0.2.0" {
		t.Fatalf("rollback = %+v, %v", out, err)
	}
	cur, _ = e.inst.find("hello-world")
	if cur.Version != "0.1.0" || cur.Previous != "0.2.0" {
		t.Fatalf("installed after rollback = %+v", cur)
	}
	if p, ok := e.inst.Progress(); !ok || p.Action != "rollback" || p.State != ProgressDone || p.Version != "0.1.0" {
		t.Fatalf("rollback progress = %+v %v", p, ok)
	}
	// The audit log has the rollback and the pin changes.
	want := []string{"plugin_installed", "plugin_pinned", "plugin_unpinned", "plugin_updated", "plugin_pinned", "plugin_unpinned", "plugin_rolled_back"}
	if len(e.audits) < len(want) {
		t.Fatalf("audit = %v", e.audits)
	}
	for i, w := range want {
		if !strings.HasPrefix(e.audits[i], w+" ") {
			t.Fatalf("audit[%d] = %q, want %s", i, e.audits[i], w)
		}
	}
	// Removing the plugin clears its pin.
	if _, err := e.inst.Pin(ctx, "ann", "hello-world"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.do(func() (Outcome, error) { return e.inst.Remove(ctx, "ann", "hello-world") }); err != nil {
		t.Fatal(err)
	}
	if v, ok, _ := e.pins.Pinned(ctx, "hello-world"); ok || v != "" {
		t.Fatalf("pin after remove = %q %v", v, ok)
	}
}

func TestARollbackThatIsNotHealthyIsUndone(t *testing.T) {
	ctx := context.Background()
	e := newReqEnv(t,
		reqPlugin{id: "hello-world", version: "0.1.0", provides: []string{"hello.greet@1"}},
		reqPlugin{id: "hello-world", version: "0.2.0", provides: []string{"hello.greet@1"}},
	)
	if _, err := e.do(func() (Outcome, error) { return e.inst.Install(ctx, "ann", "hello-world", "0.1.0", "") }); err != nil {
		t.Fatal(err)
	}
	if _, err := e.do(func() (Outcome, error) { return e.inst.Update(ctx, "ann", "hello-world", "") }); err != nil {
		t.Fatal(err)
	}
	// The previous version does not become healthy after the rollback.
	e.mu.Lock()
	e.health["hello-world"] = "failed"
	e.mu.Unlock()
	_, err := e.do(func() (Outcome, error) { return e.inst.Rollback(ctx, "ann", "hello-world") })
	var se *Error
	if !errors.As(err, &se) || se.Code() != ErrCodeRollbackUnhealthy || se.Args()["version"] != "0.1.0" || se.Args()["restored"] != "0.2.0" || se.Args()["reason"] != "boom" {
		t.Fatalf("unhealthy rollback = %v (%+v)", err, se)
	}
	cur, _ := e.inst.find("hello-world")
	if cur.Version != "0.2.0" || cur.Previous != "0.1.0" {
		t.Fatalf("after an unhealthy rollback the plugin = %+v, want 0.2.0 restored with 0.1.0 previous", cur)
	}
	if p, ok := e.inst.Progress(); !ok || p.State != ProgressFailed || p.Code != ErrCodeRollbackUnhealthy || p.Args["restored"] != "0.2.0" || p.Args["version"] != "0.1.0" {
		t.Fatalf("progress = %+v %v", p, ok)
	}
}
