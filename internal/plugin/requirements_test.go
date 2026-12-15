package plugin

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMissingNeeds(t *testing.T) {
	world := Requirement{ID: "hello-world", Provides: []string{"hello.greet@1"}}
	guest := Requirement{ID: "hello-guest", Needs: []Need{
		{Capability: "hello.greet@1"},
		{Capability: "mail.send@1", Optional: true},
		{Capability: "sms.send@1"},
	}}
	if got := MissingNeeds(guest, []Requirement{guest, world}); len(got) != 1 || got[0] != "sms.send@1" {
		t.Fatalf("missing = %v, want [sms.send@1]", got)
	}
	if got := MissingNeeds(world, []Requirement{world}); len(got) != 0 {
		t.Fatalf("a plugin satisfied its own need? %v", got)
	}
	if got := MissingNeeds(guest, []Requirement{guest}); len(got) != 2 || got[0] != "hello.greet@1" || got[1] != "sms.send@1" {
		t.Fatalf("missing without providers = %v", got)
	}
}

func TestStopsProviding(t *testing.T) {
	old := Requirement{ID: "hello-world", Provides: []string{"hello.greet@1"}}
	next := Requirement{ID: "hello-world", Provides: []string{"hello.other@1"}}
	guest := Requirement{ID: "hello-guest", Needs: []Need{{Capability: "hello.greet@1"}}}
	backup := Requirement{ID: "other-greeter", Provides: []string{"hello.greet@1"}}
	if deps, caps := StopsProviding(old, next, []Requirement{guest}); len(deps) != 1 || deps[0] != "hello-guest" || len(caps) != 1 || caps[0] != "hello.greet@1" {
		t.Fatalf("deps = %v caps = %v", deps, caps)
	}
	if deps, caps := StopsProviding(old, next, []Requirement{guest, backup}); len(deps) != 0 || len(caps) != 0 {
		t.Fatalf("another provider keeps the need met: deps = %v caps = %v", deps, caps)
	}
	if deps, caps := StopsProviding(old, old, []Requirement{guest}); len(deps) != 0 || len(caps) != 0 {
		t.Fatalf("nothing changed: deps = %v caps = %v", deps, caps)
	}
}

func TestFindCycle(t *testing.T) {
	a := Requirement{ID: "a", Provides: []string{"a.cap@1"}, Needs: []Need{{Capability: "b.cap@1"}}}
	b := Requirement{ID: "b", Provides: []string{"b.cap@1"}, Needs: []Need{{Capability: "a.cap@1"}}}
	cycle := FindCycle([]Requirement{a, b}, "a")
	if strings.Join(cycle, " ") != "a b a" {
		t.Fatalf("cycle = %v", cycle)
	}
	b.Needs = nil
	if cycle := FindCycle([]Requirement{a, b}, "a"); len(cycle) != 0 {
		t.Fatalf("no cycle expected: %v", cycle)
	}
	// Optional needs never make a cycle.
	b.Needs = []Need{{Capability: "a.cap@1", Optional: true}}
	if cycle := FindCycle([]Requirement{a, b}, "a"); len(cycle) != 0 {
		t.Fatalf("optional need made a cycle: %v", cycle)
	}
}

func TestAPluginWithUnmetNeedsIsNotStarted(t *testing.T) {
	dir := t.TempDir()
	write := func(id, extra string) {
		t.Helper()
		pdir := filepath.Join(dir, id)
		if err := os.MkdirAll(filepath.Join(pdir, "ui"), 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := "id: " + id + "\nversion: 0.1.0\nname: " + id + "\napi: 1\nrequires: \">=0.4.0-alpha.1\"\n" +
			extra + "components:\n  ui:\n    module: ui/main.js\n"
		if err := os.WriteFile(filepath.Join(pdir, ManifestName), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pdir, "ui", "main.js"), []byte("export {}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("hello-guest", "needs:\n  - capability: hello.greet@1\n  - capability: mail.send@1\n    optional: true\n")
	run := func() map[string]Status {
		t.Helper()
		s := &Supervisor{Dir: dir, RunDir: t.TempDir(), Role: RoleHub, CoreVersion: "0.4.1",
			Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		if err := s.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
		out := map[string]Status{}
		for _, st := range s.Status() {
			out[st.ID] = st
		}
		return out
	}
	st := run()
	if g := st["hello-guest"]; g.State != StateUnmet || !strings.Contains(g.LastError, "hello.greet@1") {
		t.Fatalf("hello-guest = %+v, want unmet naming hello.greet@1", g)
	}
	write("hello-world", "provides:\n  - hello.greet@1\n")
	st = run()
	if g := st["hello-guest"]; g.State != StateLoaded {
		t.Fatalf("hello-guest with its provider = %+v, want loaded", g)
	}
	if w := st["hello-world"]; w.State != StateLoaded {
		t.Fatalf("hello-world = %+v, want loaded", w)
	}
}
