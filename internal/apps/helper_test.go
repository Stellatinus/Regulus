package apps

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fake is a Runner that records every command and answers by a function.
type fake struct {
	calls []string
	reply func(call string) ([]byte, error)
}

func (f *fake) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	call := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, call)
	if f.reply != nil {
		return f.reply(call)
	}
	return nil, nil
}

func (f *fake) called(sub string) bool {
	for _, c := range f.calls {
		if strings.Contains(c, sub) {
			return true
		}
	}
	return false
}

// dockerUp answers like a machine with a working Docker.
func dockerUp(call string) ([]byte, error) {
	switch {
	case strings.HasPrefix(call, "docker --version"):
		return []byte("Docker version 27.3.1, build ce12230\n"), nil
	case strings.HasPrefix(call, "docker compose version"):
		return []byte("2.29.7\n"), nil
	case strings.HasPrefix(call, "docker info"):
		return []byte("27.3.1\n"), nil
	case strings.Contains(call, " ps "):
		return []byte(`{"Name":"a-1","State":"running","Health":""}` + "\n"), nil
	}
	return nil, nil
}

type env struct {
	h       Helper
	f       *fake
	dir, ad string
	chowned map[string]int
}

func newEnv(t *testing.T, osrelease string) *env {
	t.Helper()
	root := t.TempDir()
	e := &env{f: &fake{reply: dockerUp}, dir: filepath.Join(root, "apps-apply"), ad: filepath.Join(root, "apps"), chowned: map[string]int{}}
	if err := os.MkdirAll(e.dir, 0o750); err != nil {
		t.Fatal(err)
	}
	osr := filepath.Join(root, "os-release")
	if osrelease == "" {
		osrelease = "ID=ubuntu\nID_LIKE=debian\nPRETTY_NAME=\"Ubuntu 24.04 LTS\"\n"
	}
	if err := os.WriteFile(osr, []byte(osrelease), 0o644); err != nil {
		t.Fatal(err)
	}
	e.h = Helper{Dir: e.dir, AppsDir: e.ad, Run: e.f, OSRelease: osr, Sleep: func() {},
		Now:   func() time.Time { return time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC) },
		Chown: func(p string, uid, gid int) error { e.chowned[p] = uid; return nil }}
	return e
}

func (e *env) do(t *testing.T, req Request) (Result, error) {
	t.Helper()
	req.ID = "r1"
	if err := WriteRequest(e.dir, req); err != nil {
		t.Fatal(err)
	}
	res, err := e.h.Apply(context.Background())
	if RequestPending(e.dir) {
		t.Error("the request file was not taken")
	}
	if got, ok := ReadResult(e.dir); !ok || got.ID != "r1" || got.Outcome != res.Outcome {
		t.Errorf("result file = %+v (%v), want %+v", got, ok, res)
	}
	return res, err
}

const whoami = "services:\n  whoami:\n    image: traefik/whoami:v1.10\n    ports: [\"18080:80\"]\n"

func TestNoRequestAndBadRequests(t *testing.T) {
	e := newEnv(t, "")
	if _, err := e.h.Apply(context.Background()); !errors.Is(err, ErrNoRequest) {
		t.Fatalf("err = %v", err)
	}
	// A request that is not JSON is taken and removed.
	if err := os.WriteFile(filepath.Join(e.dir, requestName), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := e.h.Apply(context.Background())
	if err == nil || res.Code != CodeInvalidRequest {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if RequestPending(e.dir) {
		t.Error("an invalid request was left, so it would run again")
	}
	// An operation that is not on the list.
	res, err = e.do(t, Request{Op: "rm -rf /"})
	if err == nil || res.Code != CodeUnknownOp || res.Outcome != OutcomeFailed {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if len(e.f.calls) != 0 {
		t.Errorf("an unknown operation ran %v", e.f.calls)
	}
}

func TestRelativeAppsDirIsRefused(t *testing.T) {
	e := newEnv(t, "")
	e.h.AppsDir = "apps"
	res, err := e.do(t, Request{Op: OpRefresh})
	if err == nil || res.Code != CodeUnsafeDir {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
}

func TestInstallRuntimeOnUbuntu(t *testing.T) {
	e := newEnv(t, "")
	installed := false
	e.f.reply = func(call string) ([]byte, error) {
		switch {
		case call == "docker --version" && !installed:
			return nil, errors.New("not found")
		case strings.HasPrefix(call, "docker compose version") && !strings.Contains(strings.Join(e.f.calls, "\n"), "install docker-compose-v2"):
			return nil, errors.New("no compose")
		case strings.Contains(call, "install docker.io"):
			installed = true
			return nil, nil
		}
		return dockerUp(call)
	}
	res, err := e.do(t, Request{Op: OpRuntimeInstall})
	if err != nil || res.Outcome != OutcomeDone {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	for _, want := range []string{"apt-get -q -o DPkg::Lock::Timeout=120 update", "install docker.io", "install docker-compose-v2", "systemctl enable --now docker"} {
		if !e.f.called(want) {
			t.Errorf("did not run %q (ran %v)", want, e.f.calls)
		}
	}
	if e.f.called("docker-compose-plugin") {
		t.Error("tried the second Compose package although the first worked")
	}
	st, ok := ReadStatus(e.ad)
	if !ok || !st.Runtime.Ready {
		t.Errorf("status = %+v (%v)", st, ok)
	}
}

func TestInstallRuntimeLeavesAnInstalledDockerAlone(t *testing.T) {
	e := newEnv(t, "")
	res, err := e.do(t, Request{Op: OpRuntimeInstall})
	if err != nil || res.Outcome != OutcomeDone {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if e.f.called("apt-get") || e.f.called("dnf") {
		t.Errorf("installed over an existing Docker: %v", e.f.calls)
	}
}

func TestInstallRuntimeComposeUnavailable(t *testing.T) {
	e := newEnv(t, "")
	e.f.reply = func(call string) ([]byte, error) {
		if strings.HasPrefix(call, "docker compose version") || strings.Contains(call, "install docker-compose") {
			return []byte("E: Unable to locate package"), errors.New("exit 100")
		}
		return dockerUp(call)
	}
	res, err := e.do(t, Request{Op: OpRuntimeInstall})
	if err == nil || res.Code != CodeComposeMissing {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if !e.f.called("install docker-compose-v2") || !e.f.called("install docker-compose-plugin") {
		t.Errorf("did not try both packages: %v", e.f.calls)
	}
}

func TestInstallRuntimeUnsupportedSystemChangesNothing(t *testing.T) {
	e := newEnv(t, "ID=arch\nPRETTY_NAME=\"Arch Linux\"\n")
	res, err := e.do(t, Request{Op: OpRuntimeInstall})
	if err == nil || res.Code != CodeNotSupported {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if e.f.called("pacman") || e.f.called("apt-get") || e.f.called("install") {
		t.Errorf("changed an unsupported system: %v", e.f.calls)
	}
}

func TestInstallRuntimeOnFedora(t *testing.T) {
	e := newEnv(t, "ID=fedora\nVERSION_ID=41\n")
	composeOK := false
	e.f.reply = func(call string) ([]byte, error) {
		switch {
		case strings.Contains(call, "install docker-compose"):
			composeOK = true
		case strings.HasPrefix(call, "docker compose version") && !composeOK:
			return nil, errors.New("no compose")
		}
		return dockerUp(call)
	}
	if _, err := e.do(t, Request{Op: OpRuntimeInstall}); err != nil {
		t.Fatal(err)
	}
	if !e.f.called("dnf -y install docker-compose") {
		t.Errorf("ran %v", e.f.calls)
	}
}

func TestDaemonThatNeverAnswers(t *testing.T) {
	e := newEnv(t, "")
	e.f.reply = func(call string) ([]byte, error) {
		if strings.HasPrefix(call, "docker info") {
			return nil, errors.New("cannot connect")
		}
		return dockerUp(call)
	}
	res, err := e.do(t, Request{Op: OpRuntimeInstall})
	if err == nil || res.Code != CodeDaemonDown {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
}

func TestInstallCustomApp(t *testing.T) {
	e := newEnv(t, "")
	res, err := e.do(t, Request{Op: OpInstall, App: "whoami", Manifest: whoami, Custom: true})
	if err != nil || res.Outcome != OutcomeDone {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	dir := filepath.Join(e.ad, "whoami")
	if _, err := os.Stat(filepath.Join(dir, "app.yaml")); err != nil {
		t.Errorf("no app.yaml: %v", err)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "app.yaml")); fi.Mode().Perm() != 0o600 {
		t.Errorf("app.yaml mode = %v", fi.Mode().Perm())
	}
	var st State
	if !readJSON(t, filepath.Join(dir, "state.json"), &st) || !st.Custom || st.UID != firstUID || st.ID != "whoami" {
		t.Errorf("state = %+v", st)
	}
	if !e.f.called("docker compose -p regulus-whoami -f "+filepath.Join(dir, "app.yaml")) || !e.f.called(" up -d --remove-orphans") {
		t.Errorf("compose calls = %v", e.f.calls)
	}
	status, _ := ReadStatus(e.ad)
	if len(status.Apps) != 1 || status.Apps[0].Status != "running" {
		t.Errorf("status = %+v", status)
	}
	// A second app with the same name is refused and changes nothing.
	n := len(e.f.calls)
	res, err = e.do(t, Request{Op: OpInstall, App: "whoami", Manifest: whoami, Custom: true})
	if err == nil || res.Code != CodeAlreadyInstalled {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	for _, c := range e.f.calls[n:] {
		if strings.Contains(c, " up ") {
			t.Errorf("started an app that exists: %v", c)
		}
	}
	// Another app (on its own port) gets another user.
	secondManifest := strings.Replace(whoami, "18080:80", "18081:80", 1)
	if _, err := e.do(t, Request{Op: OpInstall, App: "second", Manifest: secondManifest, Custom: true}); err != nil {
		t.Fatal(err)
	}
	var st2 State
	readJSON(t, filepath.Join(e.ad, "second", "state.json"), &st2)
	if st2.UID != firstUID+1 {
		t.Errorf("second uid = %d", st2.UID)
	}
}

func readJSON(t *testing.T, path string, v any) bool {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return jsonUnmarshal(b, v) == nil
}

func TestInstallRefusesWhatTheValidatorRefuses(t *testing.T) {
	e := newEnv(t, "")
	bad := "services:\n  s:\n    image: a:1\n    privileged: true\n"
	res, err := e.do(t, Request{Op: OpInstall, App: "evil", Manifest: bad, Custom: true})
	if err == nil || res.Code != CodeManifest || res.Args["code"] != CodeRefusedKey {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if e.f.called("-p regulus-") {
		t.Error("ran compose for a refused manifest")
	}
	if _, err := os.Stat(filepath.Join(e.ad, "evil")); err == nil {
		t.Error("created a directory for a refused manifest")
	}
}

func TestInstallBadNamesAreRefused(t *testing.T) {
	e := newEnv(t, "")
	for _, name := range []string{"../etc", "a/b", "A", ""} {
		res, err := e.do(t, Request{Op: OpInstall, App: name, Manifest: whoami, Custom: true})
		if err == nil {
			t.Errorf("%q accepted", name)
		}
		_ = res
	}
	for _, id := range []string{"../x", "x/y", ""} {
		res, err := e.do(t, Request{Op: OpStop, App: id})
		if err == nil || res.Code != CodeBadID {
			t.Errorf("stop %q: res = %+v, err = %v", id, res, err)
		}
	}
	if e.f.called("-p regulus-") {
		t.Errorf("ran compose: %v", e.f.calls)
	}
}

func TestInstallNeedsAReadyRuntime(t *testing.T) {
	e := newEnv(t, "")
	e.f.reply = func(call string) ([]byte, error) {
		if strings.HasPrefix(call, "docker --version") {
			return nil, errors.New("not found")
		}
		return dockerUp(call)
	}
	res, err := e.do(t, Request{Op: OpInstall, App: "whoami", Manifest: whoami, Custom: true})
	if err == nil || res.Code != CodeRuntimeNotReady || res.Args["missing"] != "docker" {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(e.ad, "whoami")); err == nil {
		t.Error("left a directory behind")
	}
}

func TestFailedUpCleansUp(t *testing.T) {
	e := newEnv(t, "")
	e.f.reply = func(call string) ([]byte, error) {
		if strings.Contains(call, " up ") {
			return []byte("pull access denied"), errors.New("exit 1")
		}
		return dockerUp(call)
	}
	res, err := e.do(t, Request{Op: OpInstall, App: "whoami", Manifest: whoami, Custom: true})
	if err == nil || res.Code != CodeFailed || !strings.Contains(res.Output, "pull access denied") {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(e.ad, "whoami")); err == nil {
		t.Error("a failed install left its directory")
	}
	if !e.f.called(" down ") {
		t.Error("did not take down what may have started")
	}
}

func TestOfficialVolumesSecretsAndOwner(t *testing.T) {
	e := newEnv(t, "")
	res, err := e.do(t, Request{Op: OpInstall, Manifest: officialOK})
	if err != nil {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	dir := filepath.Join(e.ad, "radarr")
	fi, err := os.Stat(filepath.Join(dir, "config"))
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("config dir: %v %v", fi, err)
	}
	if e.chowned[filepath.Join(dir, "config")] != firstUID {
		t.Errorf("chowned = %v", e.chowned)
	}
	text, _ := os.ReadFile(filepath.Join(dir, "app.yaml"))
	if strings.Contains(string(text), "{{") {
		t.Errorf("a template was left in app.yaml:\n%s", text)
	}
	if !strings.Contains(string(text), filepath.Join(dir, "config")+":/config") || !strings.Contains(string(text), `PUID: "20000"`) {
		t.Errorf("app.yaml:\n%s", text)
	}
	var secrets map[string]string
	readJSON(t, filepath.Join(dir, "secrets.json"), &secrets)
	if len(secrets["api_key"]) != 64 || !strings.Contains(string(text), secrets["api_key"]) {
		t.Errorf("secrets = %v", secrets)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "secrets.json")); fi.Mode().Perm() != 0o600 {
		t.Errorf("secrets mode = %v", fi.Mode().Perm())
	}
	// The status the hub reads holds no secret.
	b, _ := os.ReadFile(filepath.Join(e.ad, "status.json"))
	if strings.Contains(string(b), secrets["api_key"]) {
		t.Error("the secret is in status.json")
	}
}

func TestStartStopRestartRemove(t *testing.T) {
	e := newEnv(t, "")
	if _, err := e.do(t, Request{Op: OpInstall, App: "whoami", Manifest: whoami, Custom: true}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(e.ad, "whoami")
	for op, want := range map[string]string{OpStop: " stop", OpRestart: " restart", OpStart: " up -d"} {
		e.f.calls = nil
		if _, err := e.do(t, Request{Op: op, App: "whoami"}); err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		if !e.f.called("-p regulus-whoami") || !e.f.called(want) {
			t.Errorf("%s ran %v", op, e.f.calls)
		}
	}
	// Remove keeping the data: the volumes and the secrets stay, the app does not.
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	e.f.calls = nil
	if _, err := e.do(t, Request{Op: OpRemove, App: "whoami"}); err != nil {
		t.Fatal(err)
	}
	if e.f.called("--volumes") {
		t.Error("deleted volumes although the data was kept")
	}
	if _, err := os.Stat(filepath.Join(dir, "state.json")); err == nil {
		t.Error("state.json is still there")
	}
	if _, err := os.Stat(filepath.Join(dir, "data")); err != nil {
		t.Error("the data was deleted")
	}
	if res, err := e.do(t, Request{Op: OpStop, App: "whoami"}); err == nil || res.Code != CodeNotInstalled {
		t.Errorf("stop of a removed app: %+v %v", res, err)
	}
	// Install again, then remove deleting the data.
	if _, err := e.do(t, Request{Op: OpInstall, App: "whoami", Manifest: whoami, Custom: true}); err != nil {
		t.Fatal(err)
	}
	e.f.calls = nil
	if _, err := e.do(t, Request{Op: OpRemove, App: "whoami", DeleteData: true}); err != nil {
		t.Fatal(err)
	}
	if !e.f.called("down --remove-orphans --volumes") {
		t.Errorf("ran %v", e.f.calls)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("the directory is still there after deleting the data")
	}
}

func TestRefreshSeesAContainerRemovedByHand(t *testing.T) {
	e := newEnv(t, "")
	if _, err := e.do(t, Request{Op: OpInstall, App: "whoami", Manifest: whoami, Custom: true}); err != nil {
		t.Fatal(err)
	}
	e.f.reply = func(call string) ([]byte, error) {
		if strings.Contains(call, " ps ") {
			return []byte(""), nil
		}
		return dockerUp(call)
	}
	if _, err := e.do(t, Request{Op: OpRefresh}); err != nil {
		t.Fatal(err)
	}
	st, _ := ReadStatus(e.ad)
	if len(st.Apps) != 1 || st.Apps[0].Status != "missing" {
		t.Errorf("status = %+v", st.Apps)
	}
}

func TestParsePS(t *testing.T) {
	line := func(state, health string) string { return `{"State":"` + state + `","Health":"` + health + `"}` + "\n" }
	for name, tc := range map[string]struct{ in, want string }{
		"none":      {"", "missing"},
		"running":   {line("running", "") + line("running", "healthy"), "running"},
		"unhealthy": {line("running", "unhealthy"), "unhealthy"},
		"partial":   {line("running", "") + line("exited", ""), "partial"},
		"stopped":   {line("exited", ""), "stopped"},
		"array":     {`[{"State":"running","Health":""}]`, "running"},
	} {
		if got := ParsePS(tc.in); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestProbeClientAndPlan(t *testing.T) {
	f := &fake{reply: func(call string) ([]byte, error) {
		if strings.HasPrefix(call, "docker --version") {
			return nil, errors.New("not found")
		}
		return nil, nil
	}}
	rt := ProbeClient(context.Background(), f, OSRelease{ID: "debian", Pretty: "Debian 12"})
	rt.Finish()
	if rt.Installed || rt.Ready || len(rt.Missing) != 1 || rt.Missing[0] != "docker" || !rt.Install.Supported || rt.Install.Manager != "apt" {
		t.Errorf("runtime = %+v", rt)
	}
	f.reply = dockerUp
	rt = ProbeClient(context.Background(), f, OSRelease{ID: "linuxmint", IDLike: "ubuntu debian"})
	rt.Finish()
	if !rt.Installed || !rt.Compose || rt.Version != "27.3.1" || rt.ComposeVersion != "2.29.7" || rt.Ready || rt.Checked {
		t.Errorf("runtime = %+v", rt)
	}
	if len(rt.Missing) != 0 {
		t.Errorf("the daemon is not checked by the hub, so it is not missing: %v", rt.Missing)
	}
	for _, id := range []string{"rhel", "arch", "alpine", ""} {
		if PlanInstall(OSRelease{ID: id}).Supported {
			t.Errorf("%q supported", id)
		}
	}
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

func TestRemoveDeletesUnusedImagesAndKeepsSharedOrForeignImages(t *testing.T) {
	e := newEnv(t, "")
	app1 := "services:\n  web:\n    image: ghcr.io/acme/shared:v1\n  worker:\n    image: ghcr.io/acme/only1:v1\n"
	app2 := "services:\n  web:\n    image: ghcr.io/acme/shared:v1\n"
	app3 := "services:\n  web:\n    image: ghcr.io/acme/foreign:v1\n  sidecar:\n    image: ghcr.io/acme/only3:v1\n"
	for id, m := range map[string]string{"app1": app1, "app2": app2, "app3": app3} {
		if _, err := e.do(t, Request{Op: OpInstall, App: id, Manifest: m, Custom: true}); err != nil {
			t.Fatal(err)
		}
	}
	e.f.reply = func(call string) ([]byte, error) {
		if strings.Contains(call, "ps -a --filter ancestor=ghcr.io/acme/foreign:v1") {
			return []byte("deadbeef1234\n"), nil
		}
		if strings.Contains(call, "ps -a --filter") {
			return nil, nil
		}
		return dockerUp(call)
	}
	// Keep-data removal keeps images too.
	e.f.calls = nil
	if _, err := e.do(t, Request{Op: OpRemove, App: "app3", DeleteData: false}); err != nil {
		t.Fatal(err)
	}
	if e.f.called("docker image rm") {
		t.Fatalf("keep-data remove must not delete images: %v", e.f.calls)
	}
	// Delete-data removal deletes only images unused by other apps/containers, without -f.
	e.f.calls = nil
	if _, err := e.do(t, Request{Op: OpRemove, App: "app1", DeleteData: true}); err != nil {
		t.Fatal(err)
	}
	if !e.f.called("docker image rm ghcr.io/acme/only1:v1") {
		t.Errorf("expected unused image removal, calls: %v", e.f.calls)
	}
	if e.f.called("docker image rm ghcr.io/acme/shared:v1") {
		t.Errorf("shared image must be kept, calls: %v", e.f.calls)
	}
	if e.f.called("image rm -f") {
		t.Errorf("must never force-remove images: %v", e.f.calls)
	}
	// Foreign container protects foreign image on delete_data=true.
	if _, err := e.do(t, Request{Op: OpInstall, App: "app3", Manifest: app3, Custom: true}); err != nil {
		t.Fatal(err)
	}
	e.f.calls = nil
	if _, err := e.do(t, Request{Op: OpRemove, App: "app3", DeleteData: true}); err != nil {
		t.Fatal(err)
	}
	if e.f.called("docker image rm ghcr.io/acme/foreign:v1") {
		t.Errorf("foreign image must be kept, calls: %v", e.f.calls)
	}
	if !e.f.called("docker image rm ghcr.io/acme/only3:v1") {
		t.Errorf("expected only3 removal, calls: %v", e.f.calls)
	}
}

func TestVerifyStoreReverifiesStoreApps(t *testing.T) {
	raw, err := os.ReadFile("testdata/ntfy-app.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ntfyText := string(raw)

	e := newEnv(t, "")
	e.h.VerifyStore = func(_ context.Context, source, id, version string) (string, string, error) {
		if source == "bad" {
			return "", "checksum", errors.New("bad sha256")
		}
		if source != "regulus-apps" || id != "ntfy" {
			return "", "not_verified", errors.New("wrong signature")
		}
		return ntfyText, "", nil
	}

	// Missing source/version refuses store app.
	if res, err := e.do(t, Request{Op: OpInstall, App: "ntfy", Manifest: ntfyText}); err == nil || res.Code != CodeNotVerified {
		t.Fatalf("missing source: res=%+v err=%v", res, err)
	}
	// Checksum failure propagates CodeChecksum.
	if res, err := e.do(t, Request{Op: OpInstall, App: "ntfy", Source: "bad", Version: "0.1.0-alpha.1"}); err == nil || res.Code != CodeChecksum {
		t.Fatalf("bad checksum: res=%+v err=%v", res, err)
	}
	// Verified package installs and records source and publish in state.json.
	withPublish := ntfyText + "  publish:\n    host: ntfy\n    port: 80\n"
	e.h.VerifyStore = func(_ context.Context, _, _, _ string) (string, string, error) {
		return withPublish, "", nil
	}
	if _, err := e.do(t, Request{Op: OpInstall, App: "ntfy", Source: "regulus-apps", Version: "0.1.0-alpha.1"}); err != nil {
		t.Fatal(err)
	}
	st, ok := ReadStatus(e.ad)
	if !ok || len(st.Apps) != 1 || st.Apps[0].Source != "regulus-apps" || st.Apps[0].Publish == nil || st.Apps[0].Publish.Port != 80 {
		t.Fatalf("status = %+v", st)
	}
}

func TestUpdateAndRollback(t *testing.T) {
	raw, err := os.ReadFile("testdata/ntfy-app.yaml")
	if err != nil {
		t.Fatal(err)
	}
	v1 := string(raw)
	v2 := strings.Replace(v1, "version: 0.1.0-alpha.1", "version: 0.2.0", 1)

	setup := func(t *testing.T) *env {
		t.Helper()
		e := newEnv(t, "")
		e.h.HealthWait = 60 * time.Millisecond
		e.h.HealthPoll = 5 * time.Millisecond
		e.h.VerifyStore = func(_ context.Context, _, _, ver string) (string, string, error) {
			if ver == "0.2.0" {
				return v2, "", nil
			}
			return v1, "", nil
		}
		if _, err := e.do(t, Request{Op: OpInstall, App: "ntfy", Source: "regulus-apps", Version: "0.1.0-alpha.1"}); err != nil {
			t.Fatal(err)
		}
		return e
	}

	t.Run("healthy update succeeds and preserves state", func(t *testing.T) {
		e := setup(t)
		var before State
		beforeBytes, err := os.ReadFile(filepath.Join(e.ad, "ntfy", "state.json"))
		if err != nil {
			t.Fatal(err)
		}
		_ = json.Unmarshal(beforeBytes, &before)

		if _, err := e.do(t, Request{Op: OpUpdate, App: "ntfy", Source: "regulus-apps", Version: "0.2.0"}); err != nil {
			t.Fatal(err)
		}
		st, _ := ReadStatus(e.ad)
		if len(st.Apps) != 1 || st.Apps[0].Version != "0.2.0" || st.Apps[0].PreviousVersion != "0.1.0-alpha.1" || st.Apps[0].UpdatedAt == nil {
			t.Fatalf("updated state = %+v", st.Apps)
		}
		if st.Apps[0].UID != before.UID {
			t.Errorf("UID changed across update: %d != %d", st.Apps[0].UID, before.UID)
		}
		if _, err := os.Stat(filepath.Join(e.ad, "ntfy", "app.yaml.prev")); err != nil {
			t.Errorf("app.yaml.prev missing: %v", err)
		}
	})

	t.Run("unhealthy container triggers rollback to v1", func(t *testing.T) {
		e := setup(t)
		origManifest, _ := os.ReadFile(filepath.Join(e.ad, "ntfy", "app.yaml"))
		e.f.reply = func(call string) ([]byte, error) {
			if strings.Contains(call, " ps ") {
				return []byte(`{"State":"running","Health":"unhealthy"}` + "\n"), nil
			}
			return dockerUp(call)
		}
		res, err := e.do(t, Request{Op: OpUpdate, App: "ntfy", Source: "regulus-apps", Version: "0.2.0"})
		if err == nil || res.Code != CodeUpdateRolledBack {
			t.Fatalf("got res=%+v err=%v, want %s", res, err, CodeUpdateRolledBack)
		}
		if res.Args["from"] != "0.1.0-alpha.1" || res.Args["to"] != "0.2.0" || res.Args["reason"] != "unhealthy" {
			t.Errorf("args = %+v", res.Args)
		}
		restored, _ := os.ReadFile(filepath.Join(e.ad, "ntfy", "app.yaml"))
		if string(restored) != string(origManifest) {
			t.Error("app.yaml was not restored on rollback")
		}
		st, _ := ReadStatus(e.ad)
		if st.Apps[0].Version != "0.1.0-alpha.1" {
			t.Errorf("version = %q, want 0.1.0-alpha.1", st.Apps[0].Version)
		}
	})

	t.Run("compose up failure triggers rollback", func(t *testing.T) {
		e := setup(t)
		upCalls := 0
		e.f.reply = func(call string) ([]byte, error) {
			if strings.Contains(call, " up -d") {
				upCalls++
				if upCalls == 1 {
					return []byte("pull failed"), errors.New("exit 1")
				}
			}
			return dockerUp(call)
		}
		res, err := e.do(t, Request{Op: OpUpdate, App: "ntfy", Source: "regulus-apps", Version: "0.2.0"})
		if err == nil || res.Code != CodeUpdateRolledBack || res.Args["reason"] != "compose_up_failed" {
			t.Fatalf("got res=%+v err=%v", res, err)
		}
		if upCalls < 2 {
			t.Errorf("expected rollback compose up call, upCalls=%d", upCalls)
		}
	})
}

func TestUpdateVolumeSnapshotAndManualRollback(t *testing.T) {
	manifestV1 := `x-regulus:
  id: ntfy
  version: 0.1.0
  title: {en: ntfy, it: ntfy}
  description: {en: ntfy, it: ntfy}
  volumes:
    data: {role: data}
services:
  ntfy:
    image: binwiederhier/ntfy@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
    volumes:
      - "{{ volume.data }}:/var/cache/ntfy"
`
	manifestV2 := strings.ReplaceAll(manifestV1, "0.1.0", "0.2.0")

	setup := func(t *testing.T) *env {
		t.Helper()
		e := newEnv(t, "")
		e.h.HealthWait = 60 * time.Millisecond
		e.h.HealthPoll = 5 * time.Millisecond
		e.h.VerifyStore = func(_ context.Context, _, _, ver string) (string, string, error) {
			if ver == "0.2.0" {
				return manifestV2, "", nil
			}
			return manifestV1, "", nil
		}
		if _, err := e.do(t, Request{Op: OpInstall, App: "ntfy", Source: "regulus-apps", Version: "0.1.0"}); err != nil {
			t.Fatal(err)
		}
		return e
	}

	// Test 1: failed update restores pre-upgrade volume data and cleans up .upgrade-backup.
	t.Run("failed update restores volumes", func(t *testing.T) {
		e := setup(t)
		volFile := filepath.Join(e.ad, "ntfy", "data", "db.sqlite")
		if err := os.WriteFile(volFile, []byte("v1-data"), 0o600); err != nil {
			t.Fatal(err)
		}
		e.f.reply = func(call string) ([]byte, error) {
			if strings.Contains(call, " up -d") && strings.Contains(string(mustReadFile(t, filepath.Join(e.ad, "ntfy", manifest))), "0.2.0") {
				_ = os.WriteFile(volFile, []byte("corrupted-v2-data"), 0o600)
			}
			if strings.Contains(call, " ps ") && strings.Contains(string(mustReadFile(t, filepath.Join(e.ad, "ntfy", manifest))), "0.2.0") {
				return []byte(`[{"State":"running","Health":"unhealthy"}]`), nil
			}
			return dockerUp(call)
		}

		res, err := e.do(t, Request{Op: OpUpdate, App: "ntfy", Source: "regulus-apps", Version: "0.2.0"})
		if err == nil || res.Code != CodeUpdateRolledBack {
			t.Fatalf("got res=%+v err=%v, want CodeUpdateRolledBack", res, err)
		}
		got, err := os.ReadFile(volFile)
		if err != nil || string(got) != "v1-data" {
			t.Fatalf("volume file = %q err=%v, want v1-data", string(got), err)
		}
		if _, err := os.Stat(filepath.Join(e.ad, "ntfy", upgradeBackupDir)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf(".upgrade-backup not cleaned up: %v", err)
		}
	})

	// Test 2: successful update cleans up .upgrade-backup and manual OpRollback restores v0.1.0.
	t.Run("success cleanup and manual rollback", func(t *testing.T) {
		e := setup(t)
		if err := os.WriteFile(filepath.Join(e.ad, "ntfy", "data", "db.sqlite"), []byte("v1-data"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := e.do(t, Request{Op: OpUpdate, App: "ntfy", Source: "regulus-apps", Version: "0.2.0"}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(e.ad, "ntfy", upgradeBackupDir)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf(".upgrade-backup not cleaned up after success: %v", err)
		}
		volFile := filepath.Join(e.ad, "ntfy", "data", "db.sqlite")
		if err := os.WriteFile(volFile, []byte("v2-data"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := e.do(t, Request{Op: OpRollback, App: "ntfy"}); err != nil {
			t.Fatal(err)
		}
		// The data of 0.1.0 is back and the newer one is kept aside.
		if got := string(mustReadFile(t, volFile)); got != "v1-data" {
			t.Fatalf("volume file after rollback = %q, want v1-data", got)
		}
		aside, _ := filepath.Glob(filepath.Join(e.ad, "ntfy", replacedPrefix+"*", "data", "db.sqlite"))
		if len(aside) != 1 || string(mustReadFile(t, aside[0])) != "v2-data" {
			t.Fatalf("newer data not kept aside: %v", aside)
		}
		st, _ := ReadStatus(e.ad)
		if len(st.Apps) != 1 || st.Apps[0].Version != "0.1.0" {
			t.Fatalf("state after manual rollback = %+v, want version 0.1.0", st.Apps)
		}
	})
}

func mustReadFile(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	return b
}
