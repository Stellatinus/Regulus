package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/CodexCircle/Regulus/internal/apt"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/roothelper"
)

// AptOptions configure what the agent does about the packages of its machine
// (#451). The zero value does nothing: no state is read or sent, and the
// commands are refused as unknown to this agent's setup.
type AptOptions struct {
	// Enabled turns the reading on: the agent reads the state of the packages
	// without privileges and sends it with its heartbeats when it changed.
	Enabled bool
	// Dir is the directory the agent shares with the root helper (apt.Dir of
	// its data directory). Empty means the agent can report but cannot refresh
	// or upgrade: the commands are refused with the reason.
	Dir string
	// Observer reads the state; the zero value reads this machine.
	Observer apt.Observer
	// Role says whose configuration and data the unified root helper reads:
	// "hub" for the built-in agent; empty means "agent".
	Role string
	// HelperSocket is the socket of the unified root helper; empty is the
	// default one. Tests change it.
	HelperSocket string
	// Interval is how often the state is read again (default 30 minutes), and
	// Poll how often the agent looks for the helper's answer (default 1 second).
	Interval, Poll time.Duration
	// PickupTimeout is how long a request may wait for the helper to take it
	// (default 90 seconds); the operations have their own time: RefreshTimeout
	// (default 10 minutes) and UpgradeTimeout (default 45 minutes).
	PickupTimeout, RefreshTimeout, UpgradeTimeout time.Duration
}

func durOr(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

// toProtoApt turns what was read into the message.
func toProtoApt(st apt.State) *agentv1.AptState {
	out := &agentv1.AptState{Supported: st.Supported}
	if !st.Supported {
		return out
	}
	// This agent can upgrade only the packages it is told to (#711).
	out.Selectable = true
	if !st.RefreshedAt.IsZero() {
		out.RefreshedAt = timestamppb.New(st.RefreshedAt)
	}
	out.Upgradable = uint32(st.Upgradable) //nolint:gosec // a count of packages
	out.Security = uint32(st.Security)     //nolint:gosec // a count of packages
	out.Held = uint32(st.Held)             //nolint:gosec // a count of packages
	out.RebootRequired = st.RebootRequired
	for _, p := range st.Packages {
		out.Packages = append(out.Packages, &agentv1.AptPackage{Name: p.Name, OldVersion: p.Old, NewVersion: p.New, Security: p.Security})
	}
	return out
}

// aptSnapshot is the last state read, or nil when none was read yet.
func (a *agent) aptSnapshot() *agentv1.AptState {
	a.aptMu.Lock()
	defer a.aptMu.Unlock()
	return a.aptCur
}

// securityFacts are the last ones read, or nil: not read yet, or no apt.
func (a *agent) securityFacts() *agentv1.SecurityFacts {
	a.aptMu.Lock()
	defer a.aptMu.Unlock()
	return a.factsCur
}

// readSecurityFacts reads the facts that go with the packages (#1115). A fact
// that cannot be told is left unset, which the hub reads as not known.
func (a *agent) readSecurityFacts(ctx context.Context, obs apt.Observer) {
	if !obs.Supported() {
		return
	}
	cur := &agentv1.SecurityFacts{UnattendedUpgrades: obs.UnattendedUpgrades(ctx)}
	a.aptMu.Lock()
	changed := !proto.Equal(a.factsCur, cur)
	a.factsCur = cur
	a.aptMu.Unlock()
	if changed {
		select {
		case a.aptChanged <- struct{}{}:
		default:
		}
	}
}

// aptProgress is the last progress of an apt operation, or nil.
func (a *agent) aptProgress() *agentv1.AptProgress {
	a.aptMu.Lock()
	defer a.aptMu.Unlock()
	return a.aptProg
}

// setAptProgress keeps p and tells the loop to send it when it changed.
func (a *agent) setAptProgress(p *agentv1.AptProgress) {
	a.aptMu.Lock()
	changed := !proto.Equal(a.aptProg, p)
	a.aptProg = p
	a.aptMu.Unlock()
	if changed && p != nil {
		select {
		case a.aptChanged <- struct{}{}:
		default:
		}
	}
}

// readAptProgress reads what the root helper wrote about request id and keeps
// it for the heartbeat (#871). A file of another request, or none, is ignored.
func (a *agent) readAptProgress(dir, id string) {
	p, ok := apt.ReadProgress(dir)
	if !ok || p.ID != id {
		return
	}
	out := &agentv1.AptProgress{Finished: p.Finished}
	if apt.ValidName(p.Current) {
		out.Current = p.Current
	}
	for _, n := range p.Done {
		if apt.ValidName(n) && len(out.Done) < apt.MaxProgressDone {
			out.Done = append(out.Done, n)
		}
	}
	if p.Total > 0 && p.Total <= 1<<20 {
		out.Total = uint32(p.Total) //nolint:gosec // bounded just above
	}
	a.setAptProgress(out)
}

// readApt reads the state and, when it differs from the last one, keeps it and
// tells the loop to send it. A reading that fails keeps what there was.
func (a *agent) readApt(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	obs := a.opts.Apt.Observer
	if obs.Dir == "" {
		obs.Dir = a.opts.Apt.Dir
	}
	// Read on its own: it does not depend on the packages being listed.
	a.readSecurityFacts(ctx, obs)
	st, err := obs.Observe(ctx)
	if err != nil {
		// The protocol reports numbers, and "unknown" is not one: keep the last
		// state, and say why in the log.
		a.log.Warn("reading the state of the packages failed", "err", err)
		return
	}
	cur := toProtoApt(st)
	a.aptMu.Lock()
	changed := !proto.Equal(a.aptCur, cur)
	a.aptCur = cur
	a.aptMu.Unlock()
	if changed {
		select {
		case a.aptChanged <- struct{}{}:
		default:
		}
	}
}

// watchApt reads the state now and then every Interval until ctx ends. A
// command that changed the packages reads it again at once (doApt).
func (a *agent) watchApt(ctx context.Context) {
	t := time.NewTicker(durOr(a.opts.Apt.Interval, 30*time.Minute))
	defer t.Stop()
	a.readApt(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.readApt(ctx)
		}
	}
}

// startApt runs an apt command in the background and delivers its result: the
// helper takes minutes, and heartbeats go on meanwhile.
func (a *agent) startApt(ctx context.Context, id, op string, packages []string, results chan<- *agentv1.CommandResult) {
	if !a.aptBusy.CompareAndSwap(false, true) {
		select {
		case results <- &agentv1.CommandResult{CommandId: id, Error: "another apt operation is still running on this server"}:
		default:
		}
		return
	}
	go func() {
		res := &agentv1.CommandResult{CommandId: id}
		if err := a.doApt(ctx, op, packages); err != nil {
			a.log.Warn("apt operation failed", "op", op, "err", err)
			res.Error = err.Error()
		} else {
			res.Success = true
		}
		// Free the slot before the result is delivered: the hub may send the
		// next command the moment it sees this result.
		a.aptBusy.Store(false)
		select {
		case results <- res:
		case <-ctx.Done():
		}
	}()
}

// doApt hands one of the fixed operations to the root helper and waits for its
// answer. The agent never runs apt as root itself, and the request carries the
// name of the operation; for apt.upgrade_selected it also carries the chosen
// package names, which the helper checks against its own reading.
func (a *agent) doApt(ctx context.Context, op string, packages []string) error {
	o := a.opts.Apt
	if op == apt.OpUpgradeSelected {
		if len(packages) == 0 || len(packages) > apt.MaxSelected {
			return errors.New("choose between one and " + strconv.Itoa(apt.MaxSelected) + " packages")
		}
		for _, n := range packages {
			if !apt.ValidName(n) || apt.Protected(n) {
				return errors.New("a chosen package is not one this server can upgrade")
			}
		}
	} else {
		packages = nil
	}
	if !o.Enabled {
		return errors.New("this agent does not manage packages")
	}
	if cur := a.aptSnapshot(); cur != nil && !cur.GetSupported() {
		return errors.New("this server has no apt")
	}
	if o.Dir == "" {
		return errors.New("this server is not set up to run apt through the root helper (REGULUS_AGENT_UPDATES, and the regulus-agent-apt.path unit that the installer enables)")
	}
	if apt.RequestPending(o.Dir) {
		return errors.New("an apt operation is already waiting for the helper on this server")
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return err
	}
	id := apt.NewID()
	role := "agent"
	if o.Role == "hub" {
		role = "hub"
	}
	sock := o.HelperSocket
	if sock == "" {
		sock = roothelper.DefaultSocketPath
	}
	// The unified helper is used where the node's opt-in allows it. When it
	// refuses, or is an older one still running that does not know the
	// operation, the request goes to the path unit as before (UPD-1, UPD-6).
	accepted := false
	if roothelper.Available(sock) {
		resp, err := roothelper.NewClient(sock).Call(ctx, op, id, apt.HelperArgs{
			Role:        role,
			Packages:    packages,
			RequestedBy: "hub",
		})
		switch {
		case err != nil:
			return err
		case resp.OK:
			accepted = true
		case resp.Code != roothelper.CodeRefused && resp.Code != roothelper.CodeUnknownOperation:
			return fmt.Errorf("%s: %s", resp.Code, resp.Message)
		}
	}
	if !accepted {
		if err := apt.WriteRequest(o.Dir, apt.Request{ID: id, Op: op, RequestedBy: "hub", RequestedAt: time.Now().UTC(), Packages: packages}); err != nil {
			return err
		}
	}
	opTimeout := durOr(o.RefreshTimeout, 10*time.Minute)
	if op != apt.OpUpdate {
		opTimeout = durOr(o.UpgradeTimeout, 45*time.Minute)
	}
	start := time.Now()
	a.setAptProgress(nil)
	tick := time.NewTicker(durOr(o.Poll, time.Second))
	defer tick.Stop()
	var res apt.Result
	for {
		select {
		case <-ctx.Done():
			apt.RemoveRequest(o.Dir)
			return ctx.Err()
		case <-tick.C:
		}
		a.readAptProgress(o.Dir, id)
		if r, ok := apt.ReadResult(o.Dir); ok && r.ID == id {
			if r.Outcome != apt.OutcomeRunning {
				res = r
				break
			}
		} else if apt.RequestPending(o.Dir) && time.Since(start) > durOr(o.PickupTimeout, 90*time.Second) {
			// Nobody took it: the unit is not there or not enabled.
			apt.RemoveRequest(o.Dir)
			return fmt.Errorf("the root helper did not take the request within %s: is regulus-apt.path (regulus-agent-apt.path on an agent) enabled on this server?", durOr(o.PickupTimeout, 90*time.Second))
		}
		if time.Since(start) > opTimeout {
			return fmt.Errorf("the root helper did not finish %s within %s", op, opTimeout)
		}
	}
	// What changed is read at once, before the answer, so that the state the
	// hub gets next is the new one. It is sent even when it is the same as the
	// last one (a refresh that found nothing new): the hub waits for a state
	// that is newer than its command, and "nothing changed" is an answer.
	a.readAptProgress(o.Dir, id) // the final one, before the answer
	a.readApt(ctx)
	a.aptResend.Store(true)
	select {
	case a.aptChanged <- struct{}{}:
	default:
	}
	if res.Outcome == apt.OutcomeFailed {
		msg := res.Message
		if d := res.Args["detail"]; d != "" {
			msg += ": " + d
		}
		return errors.New(msg)
	}
	return nil
}
