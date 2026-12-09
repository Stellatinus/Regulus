package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/hostsync"
	"github.com/CodexCircle/Regulus/internal/update"
)

// fakeUnits is a pretend machine: the check of the agent's units, answered from
// a list a test changes.
type fakeUnits struct {
	mu      sync.Mutex
	items   []hostsync.Item
	managed bool
	calls   int
}

func (f *fakeUnits) check(context.Context) ([]hostsync.Item, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return append([]hostsync.Item(nil), f.items...), f.managed
}

func (f *fakeUnits) set(items ...hostsync.Item) {
	f.mu.Lock()
	f.items = items
	f.mu.Unlock()
}

var (
	unitOK      = hostsync.Item{ID: "unit:regulus-agent-update.path", Kind: "unit", Name: "regulus-agent-update.path", Status: "ok", Feature: "updates"}
	unitMissing = hostsync.Item{ID: "unit:regulus-agent-apps.path", Kind: "unit", Name: "regulus-agent-apps.path", Status: "missing", Fixable: true, Feature: "apps"}
	unitNoFix   = hostsync.Item{ID: "unit:regulus-agent-update.service", Kind: "unit", Name: "regulus-agent-update.service", Status: "missing", Feature: "updates"}
)

func unitsOptions(f *fakeUnits, updateDir string) Options {
	o := opts()
	o.UpdateDir = updateDir
	o.Units = UnitsOptions{Check: f.check, Every: time.Millisecond}
	return o
}

func (h *aptHub) nextUnits(t *testing.T, within time.Duration) *agentv1.UnitsState {
	t.Helper()
	deadline := time.After(within)
	for {
		select {
		case hb := <-h.heartbeats:
			if hb.GetUnits() != nil {
				return hb.GetUnits()
			}
		case <-deadline:
			return nil
		}
	}
}

func TestHeartbeatCarriesTheUnitsOnlyWhenTheyChanged(t *testing.T) {
	f := &fakeUnits{managed: true}
	f.set(unitOK, unitMissing)
	hub, conn := newAptHub(t)
	runAgent(t, conn, unitsOptions(f, ""))

	first := hub.nextUnits(t, 5*time.Second)
	if first == nil || !first.GetManaged() || len(first.GetItems()) != 2 {
		t.Fatalf("first state = %v", first)
	}
	if it := first.GetItems()[1]; it.GetId() != "unit:regulus-agent-apps.path" || it.GetStatus() != "missing" || !it.GetFixable() || it.GetFeature() != "apps" {
		t.Errorf("item = %v", it)
	}
	deadline := time.After(300 * time.Millisecond)
	beats := 0
loop:
	for {
		select {
		case hb := <-hub.heartbeats:
			beats++
			if hb.GetUnits() != nil {
				t.Fatal("an unchanged state was sent again")
			}
		case <-deadline:
			break loop
		}
	}
	if beats < 3 {
		t.Errorf("only %d heartbeats", beats)
	}
	// A change goes at once.
	f.set(unitOK)
	next := hub.nextUnits(t, 5*time.Second)
	if next == nil || len(next.GetItems()) != 1 {
		t.Errorf("changed state = %v", next)
	}
}

func TestUnitsAreSentAgainAfterAReconnection(t *testing.T) {
	f := &fakeUnits{managed: true}
	f.set(unitMissing)
	states := make(chan *agentv1.UnitsState, 4)
	conn := newFakeHub(t, func(n int, stream grpc.BidiStreamingServer[agentv1.AgentMessage, agentv1.HubMessage]) error {
		if _, err := stream.Recv(); err != nil {
			return err
		}
		if err := stream.Send(welcome("a", 20*time.Millisecond, time.Hour)); err != nil {
			return err
		}
		for {
			msg, err := stream.Recv()
			if err != nil {
				return nil
			}
			if hb := msg.GetHeartbeat(); hb != nil && hb.GetUnits() != nil {
				states <- hb.GetUnits()
				if n == 1 {
					return errors.New("drop the first connection")
				}
			}
		}
	})
	runAgent(t, conn, unitsOptions(f, ""))
	for i := range 2 {
		select {
		case <-states:
		case <-time.After(5 * time.Second):
			t.Fatalf("state %d never arrived", i+1)
		}
	}
}

// An agent without the check (an older one, or one that was not given it)
// sends nothing: the hub reads that as "not reported", never as ok.
func TestAnAgentWithoutTheCheckReportsNoUnits(t *testing.T) {
	hub, conn := newAptHub(t)
	runAgent(t, conn, opts())
	if st := hub.nextUnits(t, 300*time.Millisecond); st != nil {
		t.Errorf("sent %v without being asked to check", st)
	}
}

// A machine that does not install its updates through systemd says so; it does
// not send an empty list that would read as "all ok".
func TestAnUnmanagedMachineSaysSo(t *testing.T) {
	f := &fakeUnits{managed: false}
	hub, conn := newAptHub(t)
	runAgent(t, conn, unitsOptions(f, ""))
	st := hub.nextUnits(t, 5*time.Second)
	if st == nil || st.GetManaged() || len(st.GetItems()) != 0 {
		t.Errorf("state = %v, want unmanaged and empty", st)
	}
}

func repairCommand(id string, items ...string) *agentv1.Command {
	return &agentv1.Command{Id: id, Kind: &agentv1.Command_HostRepair{HostRepair: &agentv1.HostRepair{Items: items, RequestedBy: "admin"}}}
}

func TestHostRepairHandsARequestToTheHelper(t *testing.T) {
	f := &fakeUnits{managed: true}
	f.set(unitOK, unitMissing, unitNoFix)
	dir := t.TempDir()
	hub, conn := newAptHub(t)
	runAgent(t, conn, unitsOptions(f, dir))
	hub.nextUnits(t, 5*time.Second)

	hub.cmds <- repairCommand("r1", "unit:regulus-agent-apps.path")
	if res := hub.result(t); !res.GetSuccess() {
		t.Fatalf("result = %v", res)
	}
	req, ok := update.ReadRequest(update.ApplyDir(dir))
	if !ok || req.Action != update.ActionHostRepair || len(req.Items) != 1 || req.Items[0] != "unit:regulus-agent-apps.path" || req.RequestedBy != "admin" {
		t.Fatalf("request = %+v (%v)", req, ok)
	}
	if req.Version != "" {
		t.Error("a repair names no version")
	}
	// The helper has not taken it yet: another one waits.
	hub.cmds <- repairCommand("r2", "unit:regulus-agent-apps.path")
	if res := hub.result(t); res.GetSuccess() || res.GetError() == "" {
		t.Errorf("a second request while one waits: %v", res)
	}
}

func TestHostRepairRefusesWhatTheAgentDoesNotReportAsFixable(t *testing.T) {
	f := &fakeUnits{managed: true}
	f.set(unitOK, unitMissing, unitNoFix)
	dir := t.TempDir()
	hub, conn := newAptHub(t)
	runAgent(t, conn, unitsOptions(f, dir))
	hub.nextUnits(t, 5*time.Second)

	for _, items := range [][]string{
		{"unit:regulus-agent-update.service"},        // missing, but not something a repair writes
		{"unit:regulus-agent-update.path"},           // fine
		{"unit:../../etc/cron.d/x"},                  // not an item at all
		{"unit:regulus-agent-apps.path", "dir:/etc"}, // one bad id refuses all
		{}, // nothing chosen
		append(make([]string, 64), "unit:regulus-agent-apps.path"), // too many (and blank)
	} {
		hub.cmds <- repairCommand("x", items...)
		if res := hub.result(t); res.GetSuccess() {
			t.Errorf("%v was accepted", items)
		}
		if _, ok := update.ReadRequest(update.ApplyDir(dir)); ok {
			t.Fatalf("%v left a request for the root helper", items)
		}
	}
}

func TestHostRepairWithoutAnUpdateHelper(t *testing.T) {
	f := &fakeUnits{managed: true}
	f.set(unitMissing)
	hub, conn := newAptHub(t)
	runAgent(t, conn, unitsOptions(f, ""))
	hub.nextUnits(t, 5*time.Second)
	hub.cmds <- repairCommand("r", "unit:regulus-agent-apps.path")
	if res := hub.result(t); res.GetSuccess() {
		t.Errorf("repaired without a helper: %v", res)
	}
}

func TestHostRepairOnAnUnmanagedMachine(t *testing.T) {
	f := &fakeUnits{managed: false}
	hub, conn := newAptHub(t)
	runAgent(t, conn, unitsOptions(f, t.TempDir()))
	hub.nextUnits(t, 5*time.Second)
	hub.cmds <- repairCommand("r", "unit:regulus-agent-apps.path")
	if res := hub.result(t); res.GetSuccess() {
		t.Errorf("repaired on a machine that is not managed: %v", res)
	}
}

// The result the helper wrote travels with the units, so the hub can say that
// a repair is queued, done or failed.
func TestTheHelpersRepairResultTravelsWithTheUnits(t *testing.T) {
	f := &fakeUnits{managed: true}
	f.set(unitMissing)
	dir := t.TempDir()
	hub, conn := newAptHub(t)
	runAgent(t, conn, unitsOptions(f, dir))
	first := hub.nextUnits(t, 5*time.Second)
	if first.GetRepair() != nil {
		t.Fatalf("a repair nobody asked for: %v", first.GetRepair())
	}
	body := update.HostRepairResult{State: update.RepairDone, Items: []string{"unit:regulus-agent-apps.path"}, Changes: []string{"wrote it"}, At: time.Now().UTC()}
	if err := os.MkdirAll(update.ApplyDir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := update.WriteControl(filepath.Join(update.ApplyDir(dir), "host-repair.json"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	st := hub.nextUnits(t, 5*time.Second)
	if st == nil || st.GetRepair().GetState() != "done" || len(st.GetRepair().GetChanges()) != 1 {
		t.Errorf("state = %v", st)
	}
}
