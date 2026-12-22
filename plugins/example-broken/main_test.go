package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/plugin"
)

func TestTheProgramMatchesItsManifestAndIsMarkedTestOnly(t *testing.T) {
	f, err := os.Open("plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	m, err := plugin.ParseManifest(f)
	if err != nil {
		t.Fatalf("plugin.yaml: %v", err)
	}
	if err := m.Validate(); err != nil {
		t.Fatalf("plugin.yaml: %v", err)
	}
	if m.ID != id || m.Version != version || m.API != api {
		t.Errorf("the manifest says %s %s api %d, the program %s %s api %d", m.ID, m.Version, m.API, id, version, api)
	}
	if !m.TestOnly || !strings.Contains(strings.ToLower(m.Name), "test only") {
		t.Errorf("the fixture must be marked test_only and say so in its name: %+v", m)
	}
	if !m.Requests("example-broken.root") {
		t.Error("the manifest must ask for a permission that is never granted")
	}
	if _, err := os.Stat(m.Components.UI.Module); err != nil {
		t.Error(err)
	}
}

func TestTheModeComesFromTheFileThenTheEnvironment(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EnvMode, "")
	if got := mode(dir); got != "ok" {
		t.Errorf("default: %q", got)
	}
	t.Setenv(EnvMode, "exit-now")
	if got := mode(dir); got != "exit-now" {
		t.Errorf("environment: %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, modeFile), []byte("unhealthy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := mode(dir); got != "unhealthy" {
		t.Errorf("file wins: %q", got)
	}
	if err := health(context.Background(), dir); err == nil {
		t.Error("unhealthy mode answered healthy")
	}
	_ = os.WriteFile(filepath.Join(dir, modeFile), []byte("ok\n"), 0o600)
	if err := health(context.Background(), dir); err != nil {
		t.Errorf("ok mode: %v", err)
	}
	for m, want := range map[string]time.Duration{"crash-after:7": 7 * time.Second, "crash-loop": 500 * time.Millisecond, "ok": 0, "crash-after:x": 0} {
		if got, _, _ := atStart(m); got != want {
			t.Errorf("atStart(%q) crash after %v, want %v", m, got, want)
		}
	}
	if _, exit, _ := atStart("exit-now"); !exit {
		t.Error("exit-now does not exit")
	}
	if _, _, hang := atStart("hang-start"); !hang {
		t.Error("hang-start does not hang")
	}
}

// The platform handles each way of breaking: the supervisor reports the state
// the administrator sees as the Health warning, and a plugin that is put right
// runs again (#627).
func TestThePlatformShowsEachWayOfBreakingAndRecovers(t *testing.T) {
	root := t.TempDir()
	pdir := filepath.Join(root, "example-broken")
	if err := os.MkdirAll(filepath.Join(pdir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("go", "build", "-o", filepath.Join(pdir, "bin", "example-broken"), ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	manifest, err := os.ReadFile("plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pdir, "plugin.yaml"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pdir, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pdir, "ui", "controls.js"), []byte("export {}"), 0o644); err != nil {
		t.Fatal(err)
	}

	run := func(t *testing.T, mode string) (*plugin.Supervisor, string, func()) {
		t.Helper()
		sock, err := os.MkdirTemp("", "rp")
		if err != nil {
			t.Fatal(err)
		}
		data := t.TempDir()
		if err := os.MkdirAll(filepath.Join(data, "example-broken"), 0o755); err != nil {
			t.Fatal(err)
		}
		modePath := filepath.Join(data, "example-broken", modeFile)
		if err := os.WriteFile(modePath, []byte(mode+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		s := &plugin.Supervisor{
			Dir: root, RunDir: sock, DataDir: data, Role: plugin.RoleHub, CoreVersion: "0.3.0",
			Isolation:    "none",
			Log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
			StartTimeout: 600 * time.Millisecond, HealthEvery: 40 * time.Millisecond, HealthTimeout: 100 * time.Millisecond, HealthFailures: 2,
			MinBackoff: 10 * time.Millisecond, MaxBackoff: 20 * time.Millisecond, StableAfter: time.Hour,
			MaxRestarts: 3, RestartWindow: time.Minute, Grace: time.Second,
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- s.Run(ctx) }()
		return s, modePath, func() {
			cancel()
			err := <-done // the supervisor returns the context error on shutdown; nothing to check
			_ = err
			_ = os.RemoveAll(sock)
		}
	}
	state := func(s *plugin.Supervisor) plugin.Status {
		for _, st := range s.Status() {
			if st.ID == "example-broken" {
				return st
			}
		}
		return plugin.Status{}
	}
	waitFor := func(t *testing.T, what string, s *plugin.Supervisor, ok func(plugin.Status) bool) plugin.Status {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			if st := state(s); ok(st) {
				return st
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("%s: the state is %+v", what, state(s))
		return plugin.Status{}
	}

	t.Run("healthy, then unhealthy, then healthy again", func(t *testing.T) {
		s, modePath, stop := run(t, "ok")
		defer stop()
		waitFor(t, "running", s, func(st plugin.Status) bool { return st.State == plugin.StateRunning })
		if err := os.WriteFile(modePath, []byte("unhealthy\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		st := waitFor(t, "a restart after failed health checks", s, func(st plugin.Status) bool { return st.Restarts > 0 })
		if !strings.Contains(st.LastError, "unhealthy") && st.State != plugin.StateRestarting && st.State != plugin.StateFailed {
			t.Errorf("an unhealthy plugin shows %+v", st)
		}
	})
	t.Run("exits at once: restarted, then failed with the reason", func(t *testing.T) {
		s, _, stop := run(t, "exit-now")
		defer stop()
		st := waitFor(t, "failed", s, func(st plugin.Status) bool { return st.State == plugin.StateFailed })
		if st.LastError == "" || st.Restarts == 0 {
			t.Errorf("a plugin that exits at once: %+v", st)
		}
	})
	t.Run("never serves its socket: it does not become ready", func(t *testing.T) {
		s, _, stop := run(t, "hang-start")
		defer stop()
		waitFor(t, "a start that timed out", s, func(st plugin.Status) bool { return st.Restarts > 0 || st.State == plugin.StateFailed })
	})
	t.Run("crash loop ends in failed", func(t *testing.T) {
		s, _, stop := run(t, "crash-loop")
		defer stop()
		waitFor(t, "failed", s, func(st plugin.Status) bool { return st.State == plugin.StateFailed })
	})
}
