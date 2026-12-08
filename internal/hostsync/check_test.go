package hostsync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func problems(items []Item) map[string]Item {
	m := map[string]Item{}
	for _, i := range items {
		if i.Problem() {
			m[i.ID] = i
		}
	}
	return m
}

func TestCheckListsWhatAnOldInstallationLacks(t *testing.T) {
	r := newRig(t)
	got := problems(Check(context.Background(), r.o))
	for _, id := range []string{
		"unit:regulus-apps.path", "unit:regulus-apps.service",
		"unit:regulus-power.path", "unit:regulus-apt.service",
		"unit:regulus-plugin-apply.path",
		"dir:" + r.o.PluginsDir, "setting:plugins_dir",
	} {
		it, ok := got[id]
		if !ok {
			t.Errorf("%s is not reported", id)
		} else if !it.Fixable {
			t.Errorf("%s should be fixable", id)
		}
	}
	// The service of the hub is not something Repair writes: install.sh is.
	if it, ok := got["unit:regulus.service"]; !ok || it.Fixable {
		t.Errorf("regulus.service: %+v, want missing and not fixable", it)
	}
}

func TestRepairFixesOnlyTheChosenItems(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	changes, err := Repair(ctx, r.o, []string{"unit:regulus-apps.path", "unit:regulus-apps.service"})
	if err != nil {
		t.Fatalf("%v (%v)", err, changes)
	}
	for _, n := range appsHubUnits {
		if _, err := os.Stat(filepath.Join(r.o.WriteDir, n)); err != nil {
			t.Errorf("%s was not written", n)
		}
	}
	if !r.enabled["regulus-apps.path"] || !r.called("systemctl daemon-reload") {
		t.Errorf("the path unit was not enabled after a reload: %v", r.calls)
	}
	for _, n := range []string{"regulus-power.path", "regulus-apt.path", "regulus-plugin-apply.path"} {
		if _, err := os.Stat(filepath.Join(r.o.WriteDir, n)); err == nil {
			t.Errorf("%s was written but was not chosen", n)
		}
	}
	if _, err := os.Stat(r.o.PluginsDir); err == nil {
		t.Error("the plugins directory was made but was not chosen")
	}
	if _, err := os.Stat(r.o.EnvFile); err == nil {
		t.Error("the environment file was changed but plugins_dir was not chosen")
	}
	if r.called("systemctl try-restart") {
		t.Error("the hub was restarted for a setting nobody chose")
	}
	if p := problems(Check(ctx, r.o)); p["unit:regulus-apps.path"].ID != "" {
		t.Error("the apps helper is still reported")
	}
}

func TestRepairEverythingThenNothingToDo(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	var ids []string
	for _, it := range Check(ctx, r.o) {
		if it.Problem() && it.Fixable {
			ids = append(ids, it.ID)
		}
	}
	if _, err := Repair(ctx, r.o, ids); err != nil {
		t.Fatal(err)
	}
	for id, it := range problems(Check(ctx, r.o)) {
		if it.Fixable {
			t.Errorf("%s is still a problem after repairing everything", id)
		}
	}
	// A second run has nothing it may fix: the same ids are now refused.
	if _, err := Repair(ctx, r.o, ids[:1]); !errors.Is(err, ErrNotRepairable) {
		t.Errorf("second repair: %v, want ErrNotRepairable", err)
	}
}

func TestRepairRefusesWhatCheckDoesNotOffer(t *testing.T) {
	r := newRig(t)
	for _, id := range []string{
		"unit:regulus.service",       // not something Repair writes
		"unit:../../etc/cron.d/evil", // not a unit of this version
		"dir:/etc",                   // not the plugins directory
		"setting:something_else",     // unknown
		"",
	} {
		before := len(r.calls)
		if _, err := Repair(context.Background(), r.o, []string{"unit:regulus-apps.path", id}); !errors.Is(err, ErrNotRepairable) {
			t.Errorf("%q: %v, want ErrNotRepairable", id, err)
		}
		// Nothing, not even the valid id next to it, was changed.
		if _, err := os.Stat(filepath.Join(r.o.WriteDir, "regulus-apps.path")); err == nil {
			t.Fatalf("%q: the valid id was written although the request was refused", id)
		}
		for _, c := range r.calls[before:] {
			if len(c) > 0 && c[:len("systemctl is-enabled")] != "systemctl is-enabled" {
				t.Errorf("%q: unexpected call %s", id, c)
			}
		}
	}
}

func TestRepairKeepsADisabledHelperDisabled(t *testing.T) {
	r := newRig(t)
	if err := os.MkdirAll(r.o.WriteDir, 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, r.o.WriteDir, "regulus-plugin-apply.path", "[Path]\n")
	put(t, r.o.WriteDir, "regulus-plugin-apply.service", "[Service]\n")
	if _, err := Repair(context.Background(), r.o, []string{"unit:regulus-apps.path", "unit:regulus-apps.service"}); err != nil {
		t.Fatal(err)
	}
	if r.enabled["regulus-plugin-apply.path"] {
		t.Error("an existing helper that was disabled was enabled by a repair of something else")
	}
}

func TestCheckOnAnAgentOnly(t *testing.T) {
	r := newRig(t)
	r.enabled = map[string]bool{agentUpdateUnit: true}
	got := problems(Check(context.Background(), r.o))
	if _, ok := got["unit:regulus-agent-apps.path"]; !ok {
		t.Error("an agent that installs its updates lacks regulus-agent-apps.path and it is not reported")
	}
	if _, ok := got["unit:regulus-apps.path"]; ok {
		t.Error("an agent is asked for the hub's units")
	}
	if _, ok := got["setting:plugins_dir"]; ok {
		t.Error("an agent is asked for plugins_dir")
	}
}

func TestCheckListsNothingOnAMachineThatDoesNotInstallUpdates(t *testing.T) {
	r := newRig(t)
	r.enabled = map[string]bool{}
	if got := Check(context.Background(), r.o); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}
