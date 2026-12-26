package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/power"
	"github.com/CodexCircle/Regulus/internal/roothelper"
)

// PowerOptions configure the restart and shutdown of the agent's machine from
// the hub (#705). The zero value does nothing: the agent reports that the
// commands are disabled, and refuses them.
type PowerOptions struct {
	// Enabled says this agent may be restarted and shut down from the hub.
	Enabled bool
	// Dir is the directory the agent shares with the root helper (power.Dir of
	// its data directory). Empty means there is no helper: the agent reports
	// "no_helper" and refuses the commands.
	Dir string
	// Unit is the name of the helper's path unit (regulus-agent-power.path, or
	// regulus-power.path for the hub's own server). The agent reports the
	// helper as installed only when a unit file of that name exists.
	Unit string
	// UnitDirs are where unit files live; nil is the three places of systemd.
	UnitDirs []string
	// Role says whose configuration and data the unified root helper reads:
	// "hub" for the built-in agent; empty means "agent".
	Role string
	// HelperSocket is the socket of the unified root helper; empty is the
	// default one. Tests change it.
	HelperSocket string
	// PickupTimeout is how long a request may wait for the helper to take it
	// (default 60 seconds), and Poll how often the agent looks (default 500 ms).
	PickupTimeout, Poll time.Duration
}

// Why the commands are not available, as Heartbeat.power.reason says it.
const (
	powerNoHelper = "no_helper"
	powerDisabled = "disabled"
)

var defaultUnitDirs = []string{"/etc/systemd/system", "/usr/lib/systemd/system", "/lib/systemd/system"}

// powerState is the state for Heartbeat.power: whether the helper that
// restarts and shuts the machine down is on it. It reads files only.
func (a *agent) powerState() *agentv1.PowerState {
	o := a.opts.Power
	if !o.Enabled {
		return &agentv1.PowerState{Reason: powerDisabled}
	}
	if o.Dir == "" || o.Unit == "" {
		return &agentv1.PowerState{Reason: powerNoHelper}
	}
	dirs := o.UnitDirs
	if dirs == nil {
		dirs = defaultUnitDirs
	}
	for _, d := range dirs {
		if st, err := os.Stat(filepath.Join(d, o.Unit)); err == nil && !st.IsDir() {
			return &agentv1.PowerState{Available: true}
		}
	}
	return &agentv1.PowerState{Reason: powerNoHelper}
}

// startPower hands a power operation to the root helper in the background and
// delivers the result once the helper took the request: after that the machine
// goes down, and the connection with it.
func (a *agent) startPower(ctx context.Context, id, op string, results chan<- *agentv1.CommandResult) {
	if !a.powerBusy.CompareAndSwap(false, true) {
		select {
		case results <- &agentv1.CommandResult{CommandId: id, Error: "a power command is already running on this server"}:
		default:
		}
		return
	}
	go func() {
		res := &agentv1.CommandResult{CommandId: id}
		if err := a.doPower(ctx, op); err != nil {
			a.log.Warn("power operation failed", "op", op, "err", err)
			res.Error = err.Error()
			// Only a failure frees the slot: after an accepted request the
			// machine goes down, and a second one must not follow it.
			a.powerBusy.Store(false)
		} else {
			res.Success = true
		}
		select {
		case results <- res:
		case <-ctx.Done():
		}
	}()
}

// doPower leaves the request for the helper and waits until it took it. The
// request carries the name of the operation and nothing else.
func (a *agent) doPower(ctx context.Context, op string) error {
	o := a.opts.Power
	if st := a.powerState(); !st.GetAvailable() {
		if st.GetReason() == powerDisabled {
			return errors.New("this agent is not set up to be restarted or shut down from the hub")
		}
		return fmt.Errorf("the root helper for power commands is not installed on this server: run `sudo regulus host-sync`, or install.sh once (%s)", o.Unit)
	}
	if power.RequestPending(o.Dir) {
		return errors.New("a power request is already waiting for the helper on this server")
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return err
	}
	id := power.NewID()
	role, nodeConfig := "agent", "/etc/regulus/agent.yaml"
	if o.Role == "hub" {
		role, nodeConfig = "hub", "/etc/regulus/config.yaml"
	}
	// The unified helper is used where the node's opt-in allows it. When it
	// refuses, or is an older one still running that does not know the
	// operation, the request goes to the path unit as before (UPD-1, UPD-6).
	var refused string
	if roothelper.Available(o.HelperSocket) {
		resp, err := roothelper.NewClient(o.HelperSocket).Call(ctx, op, id, power.HelperArgs{
			Role:        role,
			RequestedBy: "hub",
		})
		switch {
		case err != nil:
			return err
		case resp.OK:
			return nil
		case resp.Code != roothelper.CodeRefused && resp.Code != roothelper.CodeUnknownOperation:
			return fmt.Errorf("%s: %s", resp.Code, resp.Message)
		}
		refused = resp.Message
	}
	if err := power.WriteRequest(o.Dir, power.Request{ID: id, Op: op, RequestedBy: "hub", RequestedAt: time.Now().UTC()}); err != nil {
		return err
	}
	pickup := durOr(o.PickupTimeout, 60*time.Second)
	start := time.Now()
	tick := time.NewTicker(durOr(o.Poll, 500*time.Millisecond))
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			power.RemoveRequest(o.Dir)
			return ctx.Err()
		case <-tick.C:
		}
		if r, ok := power.ReadResult(o.Dir); ok && r.ID == id {
			if r.Outcome == power.OutcomeFailed {
				return errors.New(r.Message)
			}
			return nil
		}
		if time.Since(start) > pickup {
			power.RemoveRequest(o.Dir)
			err := fmt.Errorf("the root helper did not take the request within %s: is %s enabled on this server?", pickup, o.Unit)
			if refused != "" {
				err = fmt.Errorf("%w The unified helper did not run it either (%s): set privileged_actions: true in %s", err, refused, nodeConfig)
			}
			return err
		}
	}
}
