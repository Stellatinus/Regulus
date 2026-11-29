package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/plugin"
)

func installed(t *testing.T) *env2 {
	t.Helper()
	e := newEnv2(t, "0.1.0")
	if _, err := e.do(func() (Outcome, error) { return e.inst.Install(context.Background(), "ann", "disks", "", "") }); err != nil {
		t.Fatal(err)
	}
	return e
}

func hasFinding(d Diagnosis, code string) bool {
	for _, f := range d.Findings {
		if f.Code == code {
			return true
		}
	}
	return false
}

// repair runs Repair with the helper answering every request it leaves (a
// repair that installs again leaves three).
func repair(e *env2) (Outcome, error) {
	stop, done := make(chan struct{}), make(chan struct{})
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
			}
			time.Sleep(2 * time.Millisecond)
		}
	}()
	out, err := e.inst.Repair(context.Background(), "ann", "disks")
	close(stop)
	<-done
	return out, err
}

func TestDiagnoseOfAHealthyInstallFindsNothing(t *testing.T) {
	e := installed(t)
	d := Diagnose(e.plugins, "disks")
	if !d.Present || !d.Usable || !d.Healthy() || len(d.Findings) != 0 || d.Source != "test" {
		t.Fatalf("%+v", d)
	}
	out, err := e.inst.Repair(context.Background(), "ann", "disks") // no helper: it must not ask for one
	if err != nil || len(out.Actions) != 0 {
		t.Fatalf("%+v %v", out, err)
	}
	if d := Diagnose(e.plugins, "nothing"); d.Present {
		t.Fatalf("%+v", d)
	}
}

func TestRepairFixesWhatTheHelperCanFixOnItsOwn(t *testing.T) {
	pdir := func(e *env2) string { return filepath.Join(e.plugins, "disks") }
	for _, c := range []struct {
		name, finding string
		break_        func(t *testing.T, p string)
	}{
		{"a current link that points nowhere", FindingCurrentBroken, func(t *testing.T, p string) {
			must(t, os.Remove(filepath.Join(p, "current")))
			must(t, os.Symlink("9.9.9", filepath.Join(p, "current")))
		}},
		{"no current link at all", FindingCurrentBroken, func(t *testing.T, p string) { must(t, os.Remove(filepath.Join(p, "current"))) }},
		{"a source.json that names another version", FindingRecordMismatch, func(t *testing.T, p string) {
			rec, _ := plugin.ReadSourceRecord(p)
			rec.Version = "0.0.1"
			must(t, plugin.WriteSourceRecord(p, rec))
		}},
		{"a directory the hub cannot read", FindingBadMode, func(t *testing.T, p string) { must(t, os.Chmod(filepath.Join(p, "0.1.0"), 0o700)) }},
		{"a source.json the hub cannot read", FindingBadMode, func(t *testing.T, p string) { must(t, os.Chmod(filepath.Join(p, "source.json"), 0o600)) }},
		{"leftovers of an interrupted change", FindingLeftovers, func(t *testing.T, p string) {
			must(t, os.MkdirAll(filepath.Join(p, ".stage-123"), 0o755))
			must(t, os.WriteFile(filepath.Join(p, ".tmp-source-1"), []byte("x"), 0o600))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := installed(t)
			c.break_(t, pdir(e))
			if d := Diagnose(e.plugins, "disks"); !hasFinding(d, c.finding) || d.Healthy() {
				t.Fatalf("diagnosis: %+v", d)
			}
			out, err := repair(e)
			if err != nil || len(out.Actions) == 0 || len(out.Findings) == 0 {
				t.Fatalf("repair: %+v %v", out, err)
			}
			if d := Diagnose(e.plugins, "disks"); !d.Healthy() || !d.Usable {
				t.Fatalf("still broken: %+v", d)
			}
			if _, ok := e.inst.find("disks"); !ok {
				t.Fatal("the store still does not see the plugin")
			}
		})
	}
}

func TestRepairInstallsAgainWhatCannotBeUsed(t *testing.T) {
	for name, brk := range map[string]func(t *testing.T, p string){
		"the version directory is gone": func(t *testing.T, p string) { must(t, os.RemoveAll(filepath.Join(p, "0.1.0"))) },
		"plugin.yaml is gone":           func(t *testing.T, p string) { must(t, os.Remove(filepath.Join(p, "0.1.0", plugin.ManifestName))) },
		"source.json is gone":           func(t *testing.T, p string) { must(t, os.Remove(filepath.Join(p, "source.json"))) },
	} {
		t.Run(name, func(t *testing.T) {
			e := installed(t)
			brk(t, filepath.Join(e.plugins, "disks"))
			if d := Diagnose(e.plugins, "disks"); d.Healthy() || !d.needsReinstall() {
				t.Fatalf("diagnosis: %+v", d)
			}
			out, err := repair(e)
			if err != nil || out.Version != "0.1.0" || len(out.Actions) < 2 {
				t.Fatalf("repair: %+v %v", out, err)
			}
			if d := Diagnose(e.plugins, "disks"); !d.Healthy() || !d.Usable || d.Source != "test" {
				t.Fatalf("still broken: %+v", d)
			}
		})
	}
}

func TestRepairKeepsWhatIsThereWhenTheSourceCannotBeReached(t *testing.T) {
	e := installed(t)
	p := filepath.Join(e.plugins, "disks")
	must(t, os.RemoveAll(filepath.Join(p, "0.1.0")))
	e.pkgs = map[string][]byte{} // the package is no longer served
	if _, err := repair(e); err == nil {
		t.Fatal("repair worked without a package")
	}
	if _, err := os.Lstat(p); err != nil {
		t.Fatalf("the directory was removed before the package was safe: %v", err)
	}
}

func TestRepairNeverRemovesAPluginPutThereByHand(t *testing.T) {
	e := newEnv2(t, "0.1.0")
	p := filepath.Join(e.plugins, "disks")
	must(t, os.MkdirAll(p, 0o755))
	must(t, os.WriteFile(filepath.Join(p, plugin.ManifestName), []byte(manifestYAML("disks", "0.1.0")), 0o644))
	d := Diagnose(e.plugins, "disks")
	if !d.Usable || !d.Healthy() || !hasFinding(d, FindingHandInstalled) {
		t.Fatalf("%+v", d)
	}
	if out, err := e.inst.Repair(context.Background(), "ann", "disks"); err != nil || len(out.Actions) != 0 {
		t.Fatalf("%+v %v", out, err)
	}
	must(t, os.MkdirAll(ApplyDir(e.data), 0o750))
	// Even a request that asks for a reinstall is refused by the helper itself.
	must(t, WriteRequest(ApplyDir(e.data), Request{ID: "x", Action: ActionRepair, Plugin: "disks", Reinstall: true}))
	if _, err := e.app.Apply(context.Background()); err == nil {
		t.Fatal("the helper removed a plugin put there by hand")
	}
	if _, err := os.Lstat(filepath.Join(p, plugin.ManifestName)); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveWorksOnAHalfInstalledPlugin(t *testing.T) {
	e := installed(t)
	p := filepath.Join(e.plugins, "disks")
	must(t, os.RemoveAll(filepath.Join(p, "0.1.0")))
	must(t, os.Remove(filepath.Join(p, "source.json")))
	if _, ok := e.inst.find("disks"); ok {
		t.Fatal("setup: the plugin should be unusable")
	}
	if _, err := e.do(func() (Outcome, error) { return e.inst.Remove(context.Background(), "ann", "disks") }); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := os.Lstat(p); !os.IsNotExist(err) {
		t.Fatalf("still there: %v", err)
	}
}

func TestRepairOfAMissingPlugin(t *testing.T) {
	e := newEnv2(t, "0.1.0")
	if _, err := e.inst.Repair(context.Background(), "ann", "disks"); code(err) != "not_installed/" {
		t.Fatalf("%v", err)
	}
	if _, err := e.inst.Repair(context.Background(), "ann", "../etc"); err == nil {
		t.Fatal("a bad id was accepted")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
