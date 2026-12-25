package agent

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/managers"
	"github.com/CodexCircle/Regulus/internal/protection"
	"github.com/CodexCircle/Regulus/internal/roothelper"
)

// ProtectionOptions configure protection manager detection on the agent
// (#762). The zero value reports nothing, which the hub shows as "not
// reported".
type ProtectionOptions struct {
	Enabled   bool
	Probe     protection.Probe
	Confirmed map[string]string
	// Every is how long a reading is kept (default 5 minutes): the tools are
	// slow to start on a small machine.
	Every time.Duration
	// Privileged reads one manager through the root helper, for data the
	// agent's user cannot read; nil calls the helper's manager.detect.
	Privileged func(ctx context.Context, manager string) (managers.Report, bool)
}

// protectionState caches the last reading. The tools run beside the session's
// loop, never in it, so a slow one never holds a heartbeat.
type protectionState struct {
	mu       sync.Mutex
	cur      []*agentv1.ManagerState
	at       time.Time
	running  bool
	reported []*agentv1.ManagerState
}

// protectionForHeartbeat returns the states to send, or nil when the hub
// already has them or none were read yet. It starts a new reading when the
// last one is old and never waits for it.
func (a *agent) protectionForHeartbeat() []*agentv1.ManagerState {
	if !a.opts.Protection.Enabled {
		return nil
	}
	st := &a.protection
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.running && (st.at.IsZero() || time.Since(st.at) >= durOr(a.opts.Protection.Every, 5*time.Minute)) {
		st.running = true
		go a.readProtection()
	}
	if slices.EqualFunc(st.cur, st.reported, func(x, y *agentv1.ManagerState) bool { return proto.Equal(x, y) }) {
		return nil
	}
	return st.cur
}

func (a *agent) readProtection() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	o := a.opts.Protection
	reps, err := protection.DetectAll(ctx, o.Probe, o.Confirmed)
	read := o.Privileged
	if read == nil {
		read = helperDetect
	}
	var out []*agentv1.ManagerState
	for _, r := range reps {
		if needsRoot(r) {
			if p, ok := read(ctx, r.Manager); ok && p.Backend == r.Backend && p.ObservationJSON != "" {
				r.State, r.ObservationJSON = p.State, p.ObservationJSON
			}
		}
		out = append(out, r.ToProto())
	}
	st := &a.protection
	st.mu.Lock()
	defer st.mu.Unlock()
	st.running, st.at = false, time.Now()
	if err != nil {
		a.log.Warn("detecting the protection managers failed", "err", err)
		return
	}
	st.cur = out
}

// needsRoot tells a report whose data the agent's user was not let read.
func needsRoot(r managers.Report) bool {
	if r.ObservationJSON != "" {
		return false
	}
	switch r.Manager {
	case protection.ManagerIntrusion:
		return r.State == managers.StateActive
	case protection.ManagerIntegrity:
		return r.Backend != ""
	}
	return false
}

// helperDetect asks the unified root helper for one manager. A helper that is
// missing, old or refuses leaves the data "not reported".
func helperDetect(ctx context.Context, manager string) (managers.Report, bool) {
	if !roothelper.Available(roothelper.DefaultSocketPath) {
		return managers.Report{}, false
	}
	resp, err := roothelper.NewClient(roothelper.DefaultSocketPath).Call(ctx, managers.OpManagerDetect, manager, nil)
	if err != nil || !resp.OK {
		return managers.Report{}, false
	}
	var r managers.Report
	if json.Unmarshal(resp.Data, &r) != nil {
		return managers.Report{}, false
	}
	return r, true
}

func (a *agent) protectionSent(sent []*agentv1.ManagerState) {
	a.protection.mu.Lock()
	a.protection.reported = sent
	a.protection.mu.Unlock()
}

// resetProtectionReported makes the next heartbeat carry the states again (a
// new connection: the hub has forgotten them).
func (a *agent) resetProtectionReported() {
	a.protection.mu.Lock()
	a.protection.reported = nil
	a.protection.mu.Unlock()
}
