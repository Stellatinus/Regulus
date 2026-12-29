package hostsync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"
)

// agentRig is an agent that installs its updates, with a fake systemd that
// says which units are active (every one, until a test says otherwise).
type agentRig struct {
	*rig
	inactive map[string]bool
	usr      string
}

func newAgentRig(t *testing.T) *agentRig {
	t.Helper()
	r := newRig(t)
	r.enabled = map[string]bool{agentUpdateUnit: true}
	ar := &agentRig{rig: r, inactive: map[string]bool{}, usr: filepath.Join(r.dir, "usr-systemd")}
	for _, d := range []string{r.o.WriteDir, ar.usr} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	r.o.PackageDirs = []string{ar.usr}
	shipped := fstest.MapFS{}
	for k, v := range units {
		shipped[k] = v
	}
	for _, n := range agentUnits {
		shipped[n] = &fstest.MapFile{Data: []byte("shipped " + n)}
	}
	r.o.Units = shipped
	inner := r.o.Run
	r.o.Run = func(ctx context.Context, name string, args ...string) error {
		if len(args) >= 3 && args[0] == "is-active" {
			if ar.inactive[args[2]] {
				return errors.New("inactive")
			}
			return nil
		}
		return inner(ctx, name, args...)
	}
	return ar
}

// installAll puts the package's copy of every unit of the agent on the machine.
func (ar *agentRig) installAll(t *testing.T) {
	t.Helper()
	for _, n := range agentUnits {
		put(t, ar.usr, n, "shipped "+n)
	}
}

func byName(items []Item) map[string]Item {
	m := map[string]Item{}
	for _, i := range items {
		m[i.Name] = i
	}
	return m
}

func agentItems(ar *agentRig) map[string]Item {
	items, _ := CheckAgent(context.Background(), ar.o)
	return byName(items)
}

func TestCheckAgentWithEverythingInPlaceIsAllOK(t *testing.T) {
	ar := newAgentRig(t)
	ar.installAll(t)
	items, managed := CheckAgent(context.Background(), ar.o)
	if !managed {
		t.Fatal("an agent that installs its updates is not managed")
	}
	if len(items) != len(agentUnits) {
		t.Errorf("%d items, want %d", len(items), len(agentUnits))
	}
	for _, i := range items {
		if i.Problem() {
			t.Errorf("%+v is a problem", i)
		}
	}
}

// An agent updated from the dashboard from a version without the helpers: the
// units that host-sync writes are missing and fixable, the agent's own are
// missing and need install.sh (#643).
func TestCheckAgentOfAnInstallationWithoutTheHelpers(t *testing.T) {
	ar := newAgentRig(t)
	put(t, ar.usr, "regulus-agent.service", "shipped regulus-agent.service")
	put(t, ar.usr, "regulus-agent-update.path", "shipped regulus-agent-update.path")
	items, _ := CheckAgent(context.Background(), ar.o)
	got := byName(items)
	for _, n := range []string{"regulus-agent-apt.path", "regulus-agent-power.service", "regulus-agent-apps.path"} {
		if it := got[n]; it.Status != StatusMissing || !it.Fixable {
			t.Errorf("%s = %+v, want missing and fixable", n, it)
		}
	}
	if it := got["regulus-agent-update.service"]; it.Status != StatusMissing || it.Fixable {
		t.Errorf("regulus-agent-update.service = %+v, want missing and not fixable", it)
	}
	if got["regulus-agent-apt.path"].Feature != FeaturePackages || got["regulus-agent-power.path"].Feature != FeaturePower ||
		got["regulus-agent-apps.path"].Feature != FeatureApps || got["regulus-agent-update.path"].Feature != FeatureUpdates {
		t.Errorf("features: %+v", got)
	}
	// The hub's units are never asked of an agent.
	for n := range got {
		if !slices.Contains(agentUnits, n) {
			t.Errorf("%s is not a unit of an agent", n)
		}
	}
	// What host-sync writes is repaired, and then the check agrees.
	var ids []string
	for _, i := range items {
		if i.Fixable {
			ids = append(ids, i.ID)
		}
	}
	if len(ids) == 0 {
		t.Fatal("nothing is fixable")
	}
	if _, err := Repair(context.Background(), ar.o, ids); err != nil {
		t.Fatal(err)
	}
	for _, i := range agentItems(ar) {
		if i.Fixable {
			t.Errorf("%+v is still fixable after the repair", i)
		}
	}
	if it := agentItems(ar)["regulus-agent-apt.service"]; it.Status == StatusMissing {
		t.Errorf("the repaired unit is still missing: %+v", it)
	}
}

func TestCheckAgentSaysInactive(t *testing.T) {
	ar := newAgentRig(t)
	ar.installAll(t)
	ar.inactive["regulus-agent-apt.path"] = true
	it := agentItems(ar)["regulus-agent-apt.path"]
	if it.Status != StatusInactive || it.Fixable {
		t.Fatalf("%+v, want inactive and not fixable", it)
	}
	// Repair never changes a helper that is installed and not active.
	if _, err := Repair(context.Background(), ar.o, []string{it.ID}); !errors.Is(err, ErrNotRepairable) {
		t.Errorf("repair of an inactive unit: %v, want ErrNotRepairable", err)
	}
	// A service unit is not asked whether it is active: it runs when needed.
	ar.inactive["regulus-agent-apt.service"] = true
	if agentItems(ar)["regulus-agent-apt.service"].Problem() {
		t.Error("a oneshot helper service that is not running is not a problem")
	}
}

func TestCheckAgentSaysDiffers(t *testing.T) {
	ar := newAgentRig(t)
	ar.installAll(t)
	put(t, ar.usr, "regulus-agent.service", "an older service")
	it := agentItems(ar)["regulus-agent.service"]
	if it.Status != StatusDiffers || !it.Fixable || it.Feature != FeatureService {
		t.Fatalf("%+v, want differs, fixable, for the service", it)
	}
	if _, err := Repair(context.Background(), ar.o, []string{it.ID}); err != nil {
		t.Fatalf("repair differs unit: %v", err)
	}
	if got := agentItems(ar)["regulus-agent.service"]; got.Problem() {
		t.Errorf("still a problem after repair: %+v", got)
	}
	// A copy in /etc is an administrator's choice and is not reported.
	put(t, ar.o.WriteDir, "regulus-agent.service", "mine")
	if agentItems(ar)["regulus-agent.service"].Problem() {
		t.Error("an administrator's copy is reported")
	}
}

func TestCheckAgentOnAMachineThatDoesNotInstallItsUpdates(t *testing.T) {
	ar := newAgentRig(t)
	ar.enabled = map[string]bool{}
	items, managed := CheckAgent(context.Background(), ar.o)
	if managed || len(items) != 0 {
		t.Errorf("managed=%v items=%v: nothing is expected there, and that is not the same as ok", managed, items)
	}
	// A hub is not an agent either.
	ar.enabled = map[string]bool{hubUpdateUnit: true}
	if _, managed := CheckAgent(context.Background(), ar.o); managed {
		t.Error("a hub reports as an agent")
	}
}

// The hub's own units keep their old two states: a path unit that is not active
// on a hub is not this check's business.
func TestAHubsUnitsAreNotCheckedForActivity(t *testing.T) {
	r := newRig(t)
	if err := os.MkdirAll(r.o.WriteDir, 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, r.o.WriteDir, "regulus-apt.path", "x")
	inner := r.o.Run
	r.o.Run = func(ctx context.Context, name string, args ...string) error {
		if len(args) > 0 && args[0] == "is-active" {
			t.Error("a hub's unit was asked whether it is active")
		}
		return inner(ctx, name, args...)
	}
	if it := byName(Check(context.Background(), r.o))["regulus-apt.path"]; it.Status != StatusOK {
		t.Errorf("%+v", it)
	}
}
