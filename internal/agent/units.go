package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/hostsync"
	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/update"
)

// UnitsOptions turn on the agent's check of its own Regulus units and the
// repair the hub can ask for (#643, #707, #791). The zero value reports
// nothing, which the hub shows as "not reported", never as "ok".
type UnitsOptions struct {
	// Check reads the units this version expects on the machine and their
	// state (hostsync.CheckAgent with the real paths); managed is false when
	// the machine does not install its agent updates through systemd. Nil turns
	// the check off. It only reads and needs no privilege.
	Check func(ctx context.Context) (items []hostsync.Item, managed bool)
	// Every is how long a reading is kept (default 30 seconds): each reading
	// asks systemd about a few units, and a heartbeat comes every few seconds.
	Every time.Duration
}

// unitsState caches the last reading of the agent's units.
type unitsState struct {
	mu    sync.Mutex
	cur   []hostsync.Item
	mng   bool
	at    time.Time
	valid bool
	// reported is what the hub was told on this connection.
	reported *agentv1.UnitsState
}

const maxRepairItems = 64

func (a *agent) unitsEnabled() bool { return a.opts.Units.Check != nil }

// unitsReading is the agent's units as read at most every Every; fresh forces a
// new reading (a repair was handed over, or an id is about to be checked).
func (a *agent) unitsReading(ctx context.Context, fresh bool) ([]hostsync.Item, bool) {
	every := durOr(a.opts.Units.Every, 30*time.Second)
	a.units.mu.Lock()
	defer a.units.mu.Unlock()
	if !fresh && a.units.valid && time.Since(a.units.at) < every {
		return a.units.cur, a.units.mng
	}
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	items, managed := a.opts.Units.Check(pctx)
	a.units.cur, a.units.mng, a.units.at, a.units.valid = items, managed, time.Now(), true
	return items, managed
}

// unitsSnapshot is the message for Heartbeat.units: the check and the last
// repair the update helper wrote. Nil when the check is off.
func (a *agent) unitsSnapshot(ctx context.Context) *agentv1.UnitsState {
	if !a.unitsEnabled() {
		return nil
	}
	items, managed := a.unitsReading(ctx, false)
	st := &agentv1.UnitsState{Managed: managed}
	for _, it := range items {
		st.Items = append(st.Items, &agentv1.UnitItem{
			Id: it.ID, Kind: it.Kind, Name: it.Name, Status: it.Status, Fixable: it.Fixable, Feature: it.Feature,
		})
	}
	if a.opts.UpdateDir != "" {
		if r, ok := update.ReadHostRepair(update.ApplyDir(a.opts.UpdateDir)); ok && r.State != "" {
			st.Repair = &agentv1.UnitsRepair{State: r.State, Changes: r.Changes, Error: r.Error, At: timestamppb.New(r.At)}
		}
	}
	return st
}

// unitsForHeartbeat returns the state to send, or nil when the hub already has
// it: it is sent when it changed and again after every connection.
func (a *agent) unitsForHeartbeat(ctx context.Context) *agentv1.UnitsState {
	cur := a.unitsSnapshot(ctx)
	if cur == nil {
		return nil
	}
	a.units.mu.Lock()
	defer a.units.mu.Unlock()
	if proto.Equal(cur, a.units.reported) {
		return nil
	}
	return cur
}

func (a *agent) unitsSent(st *agentv1.UnitsState) {
	a.units.mu.Lock()
	a.units.reported = st
	a.units.mu.Unlock()
}

// resetUnitsReported makes the next heartbeat carry the state again (a new
// connection: the hub has forgotten it).
func (a *agent) resetUnitsReported() {
	a.units.mu.Lock()
	a.units.reported = nil
	a.units.mu.Unlock()
}

// hostRepair runs the HostRepair command: it hands a repair request to the
// agent's own update helper (the one that installs its updates) and returns.
// The request carries ids and nothing else. Each id must be a problem the agent
// reads on this machine right now and that the repair can fix; the helper
// checks again as root (hostsync.Repair) and refuses the rest. The result says
// the request was handed over: what the helper did comes back as the units'
// state (UnitsState.repair, and the units that are no longer missing).
func (a *agent) hostRepair(ctx context.Context, id string, hr *agentv1.HostRepair) *agentv1.CommandResult {
	res := &agentv1.CommandResult{CommandId: id}
	if err := a.stageRepair(ctx, hr); err != nil {
		a.log.Warn("cannot repair the units", "err", err)
		res.Error = err.Error()
		return res
	}
	a.log.Info("a repair of the units was handed to the update helper", "items", hr.GetItems())
	res.Success = true
	return res
}

func (a *agent) stageRepair(ctx context.Context, hr *agentv1.HostRepair) error {
	dir := a.opts.UpdateDir
	if dir == "" || !a.unitsEnabled() {
		return errors.New("this agent is not set up to update itself (REGULUS_AGENT_UPDATES, and the regulus-agent-update.path unit that the installer enables), so it has no helper to repair with")
	}
	ids := hr.GetItems()
	if len(ids) == 0 || len(ids) > maxRepairItems {
		return errors.New("choose at least one item to repair")
	}
	items, managed := a.unitsReading(ctx, true)
	if !managed {
		return errors.New("this machine does not install its agent updates through systemd: there is nothing to repair here")
	}
	fixable := map[string]bool{}
	for _, it := range items {
		if it.Problem() && it.Fixable {
			fixable[it.ID] = true
		}
	}
	for _, id := range ids {
		if !fixable[id] {
			return fmt.Errorf("%q is not something this agent lacks and a repair can create", id)
		}
	}
	applyDir := update.ApplyDir(dir)
	if _, pending := update.ReadRequest(applyDir); pending {
		return errors.New("an update or a repair is already waiting for the helper on this server")
	}
	by := strings.TrimSpace(hr.GetRequestedBy())
	if by == "" || len(by) > 128 {
		by = "hub"
	}
	if err := os.MkdirAll(applyDir, 0o700); err != nil {
		return err
	}
	req := update.ApplyRequest{Action: update.ActionHostRepair, Items: slices.Clone(ids), RequestedBy: by, RequestedAt: time.Now().UTC()}
	handled := false
	if roothelper.Available(roothelper.DefaultSocketPath) {
		resp, err := roothelper.NewClient(roothelper.DefaultSocketPath).Call(ctx, update.OpUpdateHostRepair, "", update.HostRepairHelperArgs{
			Role:        "agent",
			Items:       slices.Clone(ids),
			RequestedBy: by,
		})
		if err != nil {
			return err
		}
		if handled, err = update.HostRepairTaken(resp); err != nil {
			return err
		}
	}
	if !handled {
		if err := update.WriteRequest(applyDir, req); err != nil {
			return err
		}
	}
	// The next reading and heartbeat show what the helper did.
	a.units.mu.Lock()
	a.units.valid = false
	a.units.mu.Unlock()
	return nil
}
