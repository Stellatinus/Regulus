// apt.go refreshes and upgrades the operating system's packages of the
// connected servers, from the Updates page (#451): what the agents reported
// (AgentInfo.Apt), and two runs, "refresh the lists" and "apply", that visit the
// servers one at a time through the commands AptRefresh and AptUpgrade. The
// agent side is internal/agent/apt.go, the root helper is internal/apt. See
// docs/updates.md, "System packages (apt)".

package hub

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/CodexCircle/Regulus/internal/agent"
	"github.com/CodexCircle/Regulus/internal/apt"
	"github.com/CodexCircle/Regulus/internal/auth"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/power"
	"github.com/CodexCircle/Regulus/internal/smart"
)

// Errors of the apt runs. Each has a code the dashboard translates
// (errorcodes.go).
var (
	ErrAptRunning         = errors.New("an apt operation is already running on the servers")
	ErrAptNoServers       = errors.New("choose at least one server")
	ErrAptConfirm         = errors.New("applying the updates needs the administrator's confirmation")
	ErrAptNothing         = errors.New("none of the chosen servers has a package to upgrade")
	ErrAptRefreshRequired = errors.New("refresh the package lists of the chosen servers first")
	ErrAptServer          = errors.New("a chosen server cannot be updated")
	ErrAptNoPackages      = errors.New("choose at least one package on each chosen server")
	ErrAptPackage         = errors.New("a chosen package is not an upgradable package of that server")
	errAptScope           = errors.New("scope must be security, all or selected")
)

// Audit events of the apt runs (they start with update_, so the audit log
// groups them with the other updates).
const (
	EventAptRefreshStarted = "update_apt_refresh_started"
	EventAptApplyStarted   = "update_apt_apply_started"
	EventAptServerDone     = "update_apt_server_done"
	EventAptFailed         = "update_apt_failed"
	EventAptFinished       = "update_apt_finished"
)

// The scopes of an apply, and the kinds of run.
const (
	AptScopeSecurity = "security"
	AptScopeAll      = "all"
	// AptScopeSelected upgrades only the packages named for each server (#711).
	AptScopeSelected = "selected"
	AptKindRefresh   = "refresh"
	AptKindApply     = "apply"
)

// Status of one server in an apt run.
const (
	AptPending = "pending"
	AptRunning = "running"
	AptDone    = "done"
	AptFailed  = "failed"
	AptSkipped = "skipped" // an earlier failure stopped the run
)

// The state of an apt run reuses the rollout's words.
const aptFreshFor = time.Hour

// Codes of the message of a step of a run: `updates.apt.msg.<code>` in the
// dashboard, in both languages.
const (
	AptCodeNothing  = "apt_nothing_to_do" // the server had nothing to upgrade
	AptCodeStopped  = "apt_stopped"       //
	AptCodeNotThere = "apt_not_connected" //
)

// AptPackage is one upgradable package of a server.
type AptPackage struct {
	Name       string `json:"name"`
	OldVersion string `json:"old_version"`
	NewVersion string `json:"new_version"`
	Security   bool   `json:"security"`
}

// AptServer is what the hub knows about the packages of one connected server.
type AptServer struct {
	ID       string `json:"id"`
	Hostname string `json:"hostname,omitempty"`
	// Reporting is true once the agent has sent its state. An agent older than
	// this feature never does: it is shown as one that does not report.
	Reporting bool `json:"reporting"`
	// Supported is false on a machine without apt.
	Supported bool `json:"supported"`
	// RefreshedAt is when the lists were last refreshed on the server.
	RefreshedAt    *time.Time   `json:"refreshed_at"`
	Upgradable     int          `json:"upgradable"`
	Security       int          `json:"security"`
	Held           int          `json:"held"`
	RebootRequired bool         `json:"reboot_required"`
	Packages       []AptPackage `json:"packages"`
	// Selectable is true when the agent can upgrade only chosen packages
	// (#711). False from an older agent: the dashboard then says it is too old.
	Selectable bool `json:"selectable"`
	// Fresh is true when the lists were refreshed within the last hour: an
	// apply is refused for a server that is not (refresh first).
	Fresh bool `json:"fresh"`
}

// AptProgress is what the root helper is doing on a server during an apply
// (#871): the package it is working on and the ones it has finished. Absent
// from a server whose agent does not report it.
type AptProgress struct {
	Current string   `json:"current,omitempty"`
	Done    []string `json:"done"`
	// Total is how many packages the operation upgrades, 0 when not known.
	Total    int  `json:"total"`
	Finished bool `json:"finished"`
}

// AptRunServer is a server in an apt run.
type AptRunServer struct {
	ID       string            `json:"id"`
	Hostname string            `json:"hostname,omitempty"`
	Status   string            `json:"status"`
	Message  string            `json:"message,omitempty"`
	Code     string            `json:"code,omitempty"`
	Args     map[string]string `json:"args,omitempty"`
	// Selected is how many packages were chosen on this server, for a run of
	// scope "selected" (the names are not kept in the run).
	Selected int `json:"selected,omitempty"`
	// Progress is kept with the run: live while the server is being worked on,
	// final afterwards.
	Progress *AptProgress `json:"progress,omitempty"`
	// began is when the hub started working on this server; a progress older
	// than that belongs to an earlier run.
	began time.Time
}

// AptRun is a refresh or an apply across servers.
type AptRun struct {
	Kind       string         `json:"kind"`
	Scope      string         `json:"scope,omitempty"`
	State      string         `json:"state"` // running, done, failed or stopped, as for a rollout
	Servers    []AptRunServer `json:"servers"`
	StartedBy  string         `json:"started_by,omitempty"`
	StartedAt  *time.Time     `json:"started_at"`
	FinishedAt *time.Time     `json:"finished_at"`
}

// AptWindow is the maintenance window of the update settings (the one that
// bounds the automatic mode of Regulus's own updates), read for the apply: it
// advises and never blocks.
type AptWindow struct {
	Start string `json:"start"`
	End   string `json:"end"`
	// Open says whether the hub's local time is inside it now.
	Open bool `json:"open"`
}

// AptStatus is the answer of GET /api/updates/apt.
type AptStatus struct {
	// Window is the maintenance window if one is set; an apply outside it is
	// allowed, and the page says so before it asks for the confirmation.
	Window *AptWindow `json:"window,omitempty"`
	// Servers are the connected servers, the hub's own first.
	Servers []AptServer `json:"servers"`
	// Run is the current or the last run; nil before the first since the hub
	// started (a run is kept in memory and in the audit log).
	Run *AptRun `json:"run"`
}

// AptApplyOptions say what an apply does.
type AptApplyOptions struct {
	// Agents are the servers to upgrade, listed one by one: there is no "all".
	Agents []string `json:"agents"`
	// Scope is "security", "all" or "selected".
	Scope string `json:"scope"`
	// Packages are the names to upgrade on each server, by server id, for the
	// scope "selected" and for no other. Every name must be in the list that
	// server last reported (an installed, upgradable package): anything else
	// is refused with a 400 before a run starts, and the helper of the server
	// checks them again against its own reading.
	Packages map[string][]string `json:"packages,omitempty"`
	// Confirm is the administrator's yes, after seeing the list of packages.
	Confirm bool `json:"confirm"`
	// fromAutomation marks a run an automation started: its end fires no
	// job_finished trigger, so that an automation cannot feed itself.
	fromAutomation bool
}

// AptControl is what the HTTP API needs for the packages. *Hub implements it.
type AptControl interface {
	AptStatus(ctx context.Context) (AptStatus, error)
	StartAptRefresh(ctx context.Context, by string, agents []string) (AptStatus, error)
	StartAptApply(ctx context.Context, by string, opts AptApplyOptions) (AptStatus, error)
	StopApt(ctx context.Context, by string) (AptStatus, error)
}

// AptServerError says which server cannot be updated and why: not_connected,
// not_reporting (an agent that does not send its packages), unsupported (no
// apt) or update_only.
type AptServerError struct {
	Server string
	Reason string
}

func (e *AptServerError) Error() string {
	return fmt.Sprintf("server %s cannot be updated: %s", e.Server, strings.ReplaceAll(e.Reason, "_", " "))
}
func (e *AptServerError) Is(target error) bool { return target == ErrAptServer }
func (e *AptServerError) Code() string {
	if e.Reason == aptReasonNoSelection {
		return "apt_selection_unsupported"
	}
	return "apt_server_unavailable"
}
func (e *AptServerError) Args() map[string]any {
	return map[string]any{"server": e.Server, "reason": e.Reason}
}

// aptReasonNoSelection is the reason of an AptServerError for an agent that
// cannot upgrade only chosen packages (an older one).
const aptReasonNoSelection = "selection_unsupported"

// AptPackageError says which chosen package of which server is refused.
type AptPackageError struct {
	Server  string
	Package string
}

func (e *AptPackageError) Error() string {
	return fmt.Sprintf("%s: %q is not an installed, upgradable package of server %s", ErrAptPackage.Error(), cleanText(e.Package), e.Server)
}
func (e *AptPackageError) Is(target error) bool { return target == ErrAptPackage }
func (e *AptPackageError) Code() string         { return "apt_unknown_package" }
func (e *AptPackageError) Args() map[string]any {
	return map[string]any{"server": e.Server, "package": cleanText(e.Package)}
}

// AptRefreshError lists the servers whose lists are older than an hour.
type AptRefreshError struct{ Servers []string }

func (e *AptRefreshError) Error() string {
	return ErrAptRefreshRequired.Error() + ": " + strings.Join(e.Servers, ", ")
}
func (e *AptRefreshError) Is(target error) bool { return target == ErrAptRefreshRequired }
func (e *AptRefreshError) Code() string         { return "apt_refresh_required" }
func (e *AptRefreshError) Args() map[string]any {
	return map[string]any{"servers": strings.Join(e.Servers, ", ")}
}

type aptRunState struct {
	status AptRun
	// names are the packages chosen on each server, for the scope "selected".
	// They are kept here for the run and nowhere else: not in the status, not
	// in the audit log (#711).
	names  map[string][]string
	cancel context.CancelFunc
	// fromAutomation is AptApplyOptions.fromAutomation.
	fromAutomation bool
	done           chan struct{}
}

type aptState struct {
	mu  sync.Mutex
	run *aptRunState
	// refreshed is when this hub last refreshed the lists of a server through
	// AptRefresh, by the hub's clock: the agent's clock is not compared with
	// the hub's.
	refreshed map[string]time.Time
	base      context.Context
	// How long a server gets for each operation, and how long the hub waits for
	// the new state after one. Replaced in tests.
	refreshTimeout, upgradeTimeout, stateTimeout time.Duration
	// progressWait is how long the hub waits for an agent's final progress
	// after a command ended (keepProgress).
	progressWait time.Duration
}

func newAptState() *aptState {
	return &aptState{
		refreshed: map[string]time.Time{}, base: context.Background(),
		refreshTimeout: 15 * time.Minute, upgradeTimeout: 50 * time.Minute, stateTimeout: 30 * time.Second, progressWait: 2 * time.Second,
	}
}

// aptOptions are what the built-in agent does about the hub server's packages:
// it always reads them, and the commands go through the root helper when the
// hub installs updates from the dashboard (the helper's units come with it).
func (h *Hub) aptOptions() agent.AptOptions {
	o := agent.AptOptions{Enabled: true, Role: "hub"}
	if h.cfg.Updates.Apply {
		o.Dir = apt.Dir(h.cfg.DataDir)
	}
	return o
}

// powerOptions are what the built-in agent does about restarting and shutting
// down the hub's own server (#705): through the root helper of the power
// commands, which comes with the hub's installation of updates.
func (h *Hub) powerOptions() agent.PowerOptions {
	o := agent.PowerOptions{Enabled: true, Unit: "regulus-power.path", Role: "hub"}
	if h.cfg.Updates.Apply {
		o.Dir = power.Dir(h.cfg.DataDir)
	}
	return o
}

// smartOptions are what the built-in agent does about the health of the hub
// server's disks (#149): through the root helper regulus-smart.path, which the
// package installs off until an administrator turns it on.
func (h *Hub) smartOptions() agent.SmartOptions {
	return agent.SmartOptions{Unit: "regulus-smart.path", Dir: smart.Dir(h.cfg.DataDir), Role: "hub"}
}

func aptTime(ts *timestamppb.Timestamp) *time.Time {
	if ts == nil || !ts.IsValid() {
		return nil
	}
	t := ts.AsTime()
	return &t
}

// fresh reports whether the server's lists are recent: refreshed through this
// hub within the hour, or refreshed on the server (by cron, or by hand) within
// the hour by the agent's own report.
func (h *Hub) aptFresh(info AgentInfo) bool {
	h.apt.mu.Lock()
	at := h.apt.refreshed[info.ID]
	h.apt.mu.Unlock()
	if time.Since(at) < aptFreshFor {
		return true
	}
	if rt := info.Apt.GetRefreshedAt(); rt != nil && rt.IsValid() {
		return time.Since(rt.AsTime()) < aptFreshFor
	}
	return false
}

func (h *Hub) aptServer(info AgentInfo) AptServer {
	s := AptServer{ID: info.ID, Hostname: info.System.GetHostname(), Packages: []AptPackage{}}
	a := info.Apt
	if a == nil {
		return s
	}
	s.Reporting, s.Supported = true, a.GetSupported()
	if !s.Supported {
		return s
	}
	s.RefreshedAt = aptTime(a.GetRefreshedAt())
	s.Upgradable, s.Security, s.Held = int(a.GetUpgradable()), int(a.GetSecurity()), int(a.GetHeld())
	s.RebootRequired = a.GetRebootRequired()
	s.Selectable = a.GetSelectable()
	for _, p := range a.GetPackages() {
		s.Packages = append(s.Packages, AptPackage{Name: p.GetName(), OldVersion: p.GetOldVersion(), NewVersion: p.GetNewVersion(), Security: p.GetSecurity()})
	}
	s.Fresh = h.aptFresh(info)
	return s
}

// AptStatus reports the connected servers and the current or last run.
func (h *Hub) AptStatus(ctx context.Context) (AptStatus, error) {
	st := AptStatus{Servers: []AptServer{}}
	if h.updates != nil {
		if set, err := h.updates.Settings(ctx); err == nil && set.WindowStart != "" && set.WindowEnd != "" {
			st.Window = &AptWindow{Start: set.WindowStart, End: set.WindowEnd, Open: set.InWindow(time.Now())}
		}
	}
	infos := h.agents.agents()
	slices.SortStableFunc(infos, func(a, b AgentInfo) int {
		switch {
		case a.ID == BuiltinAgentID && b.ID != BuiltinAgentID:
			return -1
		case b.ID == BuiltinAgentID && a.ID != BuiltinAgentID:
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	for _, info := range infos {
		st.Servers = append(st.Servers, h.aptServer(info))
	}
	h.apt.mu.Lock()
	if run := h.apt.run; run != nil {
		cp := run.status
		cp.Servers = slices.Clone(run.status.Servers)
		// A server being worked on shows what its agent says the helper is
		// doing now (#871), when that is from this run and not an earlier one.
		for i := range cp.Servers {
			sv := &cp.Servers[i]
			if sv.Status != AptRunning {
				continue
			}
			for _, info := range infos {
				if info.ID == sv.ID && info.AptProgress != nil && info.AptProgressAt.After(sv.began) {
					sv.Progress = toAptProgress(info.AptProgress)
				}
			}
		}
		st.Run = &cp
	}
	h.apt.mu.Unlock()
	return st, nil
}

func toAptProgress(p *agentv1.AptProgress) *AptProgress {
	return &AptProgress{Current: p.GetCurrent(), Done: append([]string{}, p.GetDone()...), Total: int(p.GetTotal()), Finished: p.GetFinished()}
}

// chooseApt checks that every named server can be updated: it is connected,
// reports its packages, has apt, and is not an agent kept only for its own
// update.
func (h *Hub) chooseApt(ids []string) ([]AgentInfo, error) {
	if len(ids) == 0 {
		return nil, ErrAptNoServers
	}
	var chosen []AgentInfo
	for _, id := range ids {
		if slices.ContainsFunc(chosen, func(a AgentInfo) bool { return a.ID == id }) {
			continue
		}
		info, ok := h.agentInfo(id)
		switch {
		case !ok:
			return nil, &AptServerError{Server: id, Reason: "not_connected"}
		case info.UpdateOnly:
			return nil, &AptServerError{Server: id, Reason: "update_only"}
		case info.Apt == nil:
			return nil, &AptServerError{Server: id, Reason: "not_reporting"}
		case !info.Apt.GetSupported():
			return nil, &AptServerError{Server: id, Reason: "unsupported"}
		}
		chosen = append(chosen, info)
	}
	return chosen, nil
}

func (h *Hub) startApt(kind, scope, by string, chosen []AgentInfo, names map[string][]string) (*aptRunState, context.Context, AptStatus, error) {
	h.apt.mu.Lock()
	if run := h.apt.run; run != nil && run.status.State == RolloutRunning {
		h.apt.mu.Unlock()
		return nil, nil, AptStatus{}, ErrAptRunning
	}
	now := time.Now().UTC()
	ctx, cancel := context.WithCancel(h.apt.base)
	run := &aptRunState{cancel: cancel, done: make(chan struct{}), names: names, status: AptRun{Kind: kind, Scope: scope, State: RolloutRunning, StartedBy: by, StartedAt: &now}}
	for _, a := range chosen {
		run.status.Servers = append(run.status.Servers, AptRunServer{ID: a.ID, Hostname: a.System.GetHostname(), Status: AptPending, Selected: len(names[a.ID])})
	}
	h.apt.run = run
	h.apt.mu.Unlock()
	st, _ := h.AptStatus(context.Background())
	return run, ctx, st, nil
}

// StartAptRefresh runs "apt-get update" on the chosen servers, one at a time.
// A server that fails does not stop the others: refreshing the lists changes
// nothing that is installed.
func (h *Hub) StartAptRefresh(ctx context.Context, by string, ids []string) (AptStatus, error) {
	chosen, err := h.chooseApt(ids)
	if err != nil {
		return AptStatus{}, err
	}
	run, runCtx, st, err := h.startApt(AptKindRefresh, "", by, chosen, nil)
	if err != nil {
		return AptStatus{}, err
	}
	h.audit(auth.WithCode(ctx, auth.CodeAptRefreshStarted, "servers", strconv.Itoa(len(chosen))), by, EventAptRefreshStarted, "", fmt.Sprintf("%d servers", len(chosen)))
	h.log.Info("refreshing the package lists", "servers", len(chosen), "by", by)
	go func() {
		defer close(run.done)
		h.runApt(runCtx, run, by, func(ctx context.Context, id string) bool { return h.aptRefreshOne(ctx, run, id, by) }, false)
	}()
	return st, nil
}

// RefreshAndWaitApt runs StartAptRefresh and waits until the refresh finishes
// or ctx is canceled (#1298).
func (h *Hub) RefreshAndWaitApt(ctx context.Context, by string, ids []string) error {
	if _, err := h.StartAptRefresh(ctx, by, ids); err != nil {
		return err
	}
	h.apt.mu.Lock()
	run := h.apt.run
	h.apt.mu.Unlock()
	if run == nil {
		return nil
	}
	select {
	case <-run.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// StartAptApply upgrades the packages of the chosen servers, one at a time,
// and stops at the first failure. It is refused unless the administrator
// confirmed, every chosen server's lists are fresh, and something is there to
// upgrade.
func (h *Hub) StartAptApply(ctx context.Context, by string, opts AptApplyOptions) (AptStatus, error) {
	if opts.Scope != AptScopeSecurity && opts.Scope != AptScopeAll && opts.Scope != AptScopeSelected {
		return AptStatus{}, errAptScope
	}
	if !opts.Confirm {
		return AptStatus{}, ErrAptConfirm
	}
	chosen, err := h.chooseApt(opts.Agents)
	if err != nil {
		return AptStatus{}, err
	}
	var names map[string][]string
	if opts.Scope == AptScopeSelected {
		if names, err = h.checkSelectedPackages(chosen, opts.Packages); err != nil {
			return AptStatus{}, err
		}
	} else if len(opts.Packages) > 0 {
		return AptStatus{}, errAptScope // names go with the scope "selected" and with no other
	}
	var stale []string
	nothing := true
	for _, a := range chosen {
		if aptCountOf(a, opts.Scope, names) > 0 {
			nothing = false
			if !h.aptFresh(a) {
				stale = append(stale, a.ID)
			}
		}
	}
	if nothing {
		return AptStatus{}, ErrAptNothing
	}
	if len(stale) > 0 {
		return AptStatus{}, &AptRefreshError{Servers: stale}
	}
	run, runCtx, st, err := h.startApt(AptKindApply, opts.Scope, by, chosen, names)
	if err != nil {
		return AptStatus{}, err
	}
	h.audit(auth.WithCode(ctx, applyStartedCode(opts.Scope), "servers", strconv.Itoa(len(chosen))), by, EventAptApplyStarted, opts.Scope, fmt.Sprintf("%d servers, %s", len(chosen), opts.Scope))
	h.log.Info("upgrading packages", "servers", len(chosen), "scope", opts.Scope, "by", by)
	run.fromAutomation = opts.fromAutomation
	go func() {
		defer close(run.done)
		h.runApt(runCtx, run, by, func(ctx context.Context, id string) bool {
			return h.aptUpgradeOne(ctx, run, id, opts.Scope, by, names[id])
		}, true)
	}()
	return st, nil
}

// checkSelectedPackages validates the names of a chosen upgrade before a run
// starts (#711): every chosen server needs at least one name and an agent that
// can upgrade only chosen packages, and every name must be in the list that
// server last reported, which holds only installed, upgradable packages that
// are not on hold. Anything else is refused whole, so that nothing is upgraded
// that the administrator did not see. The package named "regulus" is never in
// those lists and is refused here as well. The names are returned sorted and
// without repeats.
func (h *Hub) checkSelectedPackages(chosen []AgentInfo, packages map[string][]string) (map[string][]string, error) {
	out := map[string][]string{}
	for id := range packages {
		if !slices.ContainsFunc(chosen, func(a AgentInfo) bool { return a.ID == id }) {
			return nil, &AptPackageError{Server: id, Package: "(a server that is not chosen)"}
		}
	}
	for _, a := range chosen {
		if !a.Apt.GetSelectable() {
			return nil, &AptServerError{Server: a.ID, Reason: aptReasonNoSelection}
		}
		asked := packages[a.ID]
		if len(asked) == 0 {
			return nil, ErrAptNoPackages
		}
		if len(asked) > apt.MaxSelected {
			return nil, &AptPackageError{Server: a.ID, Package: "(too many packages)"}
		}
		known := map[string]bool{}
		for _, p := range a.Apt.GetPackages() {
			known[p.GetName()] = true
		}
		for _, n := range asked {
			if !apt.ValidName(n) || apt.Protected(n) || !known[n] {
				return nil, &AptPackageError{Server: a.ID, Package: n}
			}
		}
		names := slices.Clone(asked)
		slices.Sort(names)
		out[a.ID] = slices.Compact(names)
	}
	return out, nil
}

// aptCountOf is what an apply of this scope would upgrade on the server.
func aptCountOf(a AgentInfo, scope string, names map[string][]string) int {
	if scope == AptScopeSelected {
		return len(names[a.ID])
	}
	return aptCount(a, scope)
}

func aptCount(a AgentInfo, scope string) int {
	if scope == AptScopeSecurity {
		return int(a.Apt.GetSecurity())
	}
	return int(a.Apt.GetUpgradable())
}

// StopApt lets the server being worked on finish and visits no other.
func (h *Hub) StopApt(ctx context.Context, by string) (AptStatus, error) {
	h.apt.mu.Lock()
	run := h.apt.run
	if run == nil || run.status.State != RolloutRunning {
		h.apt.mu.Unlock()
		return h.AptStatus(ctx)
	}
	run.status.State = RolloutStopped
	h.apt.mu.Unlock()
	run.cancel()
	<-run.done
	h.audit(auth.WithCode(ctx, aptFinishedCode(RolloutStopped)), by, EventAptFinished, run.status.Kind, RolloutStopped)
	return h.AptStatus(ctx)
}

// runApt visits the servers of a run in order. With stopOnFailure the first
// failure ends it and the rest are skipped.
func (h *Hub) runApt(ctx context.Context, run *aptRunState, by string, one func(context.Context, string) bool, stopOnFailure bool) {
	h.apt.mu.Lock()
	ids := make([]string, len(run.status.Servers))
	for i, s := range run.status.Servers {
		ids[i] = s.ID
	}
	h.apt.mu.Unlock()

	failed := false
	for _, id := range ids {
		if ctx.Err() != nil || (failed && stopOnFailure) {
			break
		}
		if !one(ctx, id) {
			failed = true
		}
	}
	final := RolloutDone
	if failed {
		final = RolloutFailed
	}
	h.apt.mu.Lock()
	stopped := run.status.State == RolloutStopped
	h.apt.mu.Unlock()
	// The audit entry is written before the state turns final, so that whoever
	// sees "done" or "failed" finds it in the log (as for a rollout).
	if !stopped {
		h.audit(auth.WithCode(context.Background(), aptFinishedCode(final)), by, EventAptFinished, run.status.Kind, final)
	}
	h.apt.mu.Lock()
	for i := range run.status.Servers {
		if run.status.Servers[i].Status == AptPending {
			run.status.Servers[i].Status = AptSkipped
			run.status.Servers[i].Code = AptCodeStopped
			run.status.Servers[i].Message = "not reached: the run stopped"
		}
	}
	end := time.Now().UTC()
	run.status.FinishedAt = &end
	if run.status.State != RolloutStopped {
		run.status.State = final
	}
	state := run.status.State
	h.apt.mu.Unlock()
	h.log.Info("apt run finished", "kind", run.status.Kind, "state", state)
	if !run.fromAutomation {
		h.fireAutomationEvent("event.job_finished", "apt", state)
	}
}

func (h *Hub) setApt(run *aptRunState, id, status, message, code string, kv ...string) {
	h.apt.mu.Lock()
	defer h.apt.mu.Unlock()
	for i := range run.status.Servers {
		s := &run.status.Servers[i]
		if s.ID != id {
			continue
		}
		s.Status, s.Message, s.Code, s.Args = status, message, code, nil
		if status == AptRunning {
			s.began = time.Now()
		}
		if len(kv) > 0 {
			s.Args = map[string]string{}
			for j := 0; j+1 < len(kv); j += 2 {
				s.Args[kv[j]] = kv[j+1]
			}
		}
	}
}

// waitApt waits until the server has reported its state after since: the agent
// reads it again when a command ends and sends it at once. It returns the
// newest information it has when the time is up.
func (h *Hub) waitApt(ctx context.Context, id string, since time.Time) AgentInfo {
	deadline := time.NewTimer(h.apt.stateTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		info, ok := h.agentInfo(id)
		if ok && info.AptAt.After(since) {
			return info
		}
		select {
		case <-ctx.Done():
			return info
		case <-deadline.C:
			return info
		case <-tick.C:
		}
	}
}

// aptCommand sends one command to a server and returns the failure, if any, as
// the text to show.
func (h *Hub) aptCommand(ctx context.Context, id string, cmd *agentv1.Command, limit time.Duration) (failure string, code string) {
	cctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	res, err := h.agents.sendCommand(cctx, id, cmd)
	switch {
	case ctx.Err() != nil:
		return "stopped", AptCodeStopped
	case errors.Is(err, ErrAgentNotFound):
		return "the server is not connected", AptCodeNotThere
	case err != nil:
		return err.Error(), ""
	case !res.GetSuccess() && res.GetError() == "unsupported command":
		return "this agent is too old to manage packages: update it", "apt_agent_too_old"
	case !res.GetSuccess():
		return res.GetError(), ""
	}
	return "", ""
}

func (h *Hub) aptFail(run *aptRunState, id, by, op, text, code string) bool {
	h.setApt(run, id, AptFailed, text, code, "detail", text)
	h.audit(auth.WithCode(context.Background(), auth.CodeAptFailed, "op", op, "detail", text), by, EventAptFailed, id, text)
	h.log.Warn("apt operation failed", "agent", id, "op", op, "err", text)
	return false
}

func (h *Hub) aptRefreshOne(ctx context.Context, run *aptRunState, id, by string) bool {
	h.setApt(run, id, AptRunning, "", "")
	since := time.Now()
	if text, code := h.aptCommand(ctx, id, &agentv1.Command{Kind: &agentv1.Command_AptRefresh{AptRefresh: &agentv1.AptRefresh{}}}, h.apt.refreshTimeout); text != "" {
		return h.aptFail(run, id, by, apt.OpUpdate, text, code)
	}
	h.apt.mu.Lock()
	h.apt.refreshed[id] = time.Now()
	h.apt.mu.Unlock()
	info := h.waitApt(ctx, id, since)
	h.setApt(run, id, AptDone, "", "")
	h.audit(auth.WithCode(context.Background(), auth.CodeAptRefreshed, "upgradable", strconv.Itoa(int(info.Apt.GetUpgradable())), "security", strconv.Itoa(int(info.Apt.GetSecurity()))), by, EventAptServerDone, id, fmt.Sprintf("%s: %d upgradable, %d security", apt.OpUpdate, info.Apt.GetUpgradable(), info.Apt.GetSecurity()))
	return true
}

func (h *Hub) aptUpgradeOne(ctx context.Context, run *aptRunState, id, scope, by string, names []string) bool {
	info, ok := h.agentInfo(id)
	if !ok {
		return h.aptFail(run, id, by, apt.OpUpgrade, "the server is not connected", AptCodeNotThere)
	}
	if aptCountOf(info, scope, map[string][]string{id: names}) == 0 {
		h.setApt(run, id, AptDone, "nothing to upgrade on this server", AptCodeNothing)
		return true
	}
	op := apt.OpUpgrade
	up := &agentv1.AptUpgrade{SecurityOnly: scope == AptScopeSecurity}
	switch scope {
	case AptScopeSecurity:
		op = apt.OpUpgradeSecurity
	case AptScopeSelected:
		op, up.Packages = apt.OpUpgradeSelected, names
		if !info.Apt.GetSelectable() {
			// Checked when the run started; the agent may have been replaced
			// by an older one since. An older agent would read the command as
			// "upgrade everything", so it is not sent.
			return h.aptFail(run, id, by, op, "this agent is too old to upgrade chosen packages: update it", "apt_agent_too_old")
		}
	}
	h.setApt(run, id, AptRunning, "", "")
	since := time.Now()
	cmd := &agentv1.Command{Kind: &agentv1.Command_AptUpgrade{AptUpgrade: up}}
	text, code := h.aptCommand(ctx, id, cmd, h.apt.upgradeTimeout)
	h.keepProgress(ctx, run, id, since)
	if text != "" {
		return h.aptFail(run, id, by, op, text, code)
	}
	after := h.waitApt(ctx, id, since)
	h.setApt(run, id, AptDone, "", "", "upgradable", strconv.Itoa(int(after.Apt.GetUpgradable())), "reboot", strconv.FormatBool(after.Apt.GetRebootRequired()))
	h.audit(auth.WithCode(context.Background(), auth.CodeAptUpgraded, "upgradable", strconv.Itoa(int(after.Apt.GetUpgradable())), "security", strconv.Itoa(int(after.Apt.GetSecurity()))), by, EventAptServerDone, id, fmt.Sprintf("%s: %d upgradable, %d security left", op, after.Apt.GetUpgradable(), after.Apt.GetSecurity()))
	return true
}

// keepProgress keeps the last progress of a server's operation with the run
// (#871), once the command has ended. The final report and the command's result
// travel separately, so it waits a moment for the final one when the agent has
// been reporting during this run; an agent that reports none costs no wait.
func (h *Hub) keepProgress(ctx context.Context, run *aptRunState, id string, since time.Time) {
	var began time.Time
	h.apt.mu.Lock()
	for _, s := range run.status.Servers {
		if s.ID == id {
			began = s.began
		}
	}
	h.apt.mu.Unlock()
	deadline := time.NewTimer(h.apt.progressWait)
	defer deadline.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		info, ok := h.agentInfo(id)
		if !ok || info.AptProgress == nil || !info.AptProgressAt.After(began) {
			return
		}
		if info.AptProgress.GetFinished() {
			h.apt.mu.Lock()
			for i := range run.status.Servers {
				if run.status.Servers[i].ID == id {
					run.status.Servers[i].Progress = toAptProgress(info.AptProgress)
				}
			}
			h.apt.mu.Unlock()
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-deadline.C:
			// Not final: keep what there is.
			h.apt.mu.Lock()
			for i := range run.status.Servers {
				if run.status.Servers[i].ID == id {
					run.status.Servers[i].Progress = toAptProgress(info.AptProgress)
				}
			}
			h.apt.mu.Unlock()
			return
		case <-tick.C:
		}
	}
}

// stop ends a run in progress and waits for it.
func (s *aptState) stop() {
	s.mu.Lock()
	run := s.run
	if run != nil && run.status.State == RolloutRunning {
		run.status.State = RolloutStopped
		run.cancel()
	}
	s.mu.Unlock()
	if run != nil {
		<-run.done
	}
}

// applyStartedCode is the audit code of the start of an apply, by scope.
func applyStartedCode(scope string) string {
	switch scope {
	case AptScopeSecurity:
		return auth.CodeAptApplySecurity
	case AptScopeSelected:
		return auth.CodeAptApplySelected
	}
	return auth.CodeAptApplyAll
}

// aptFinishedCode is the audit code of the end of a run, by its state.
func aptFinishedCode(state string) string {
	switch state {
	case RolloutDone:
		return auth.CodeAptFinishedDone
	case RolloutStopped:
		return auth.CodeAptFinishedStop
	}
	return auth.CodeAptFinishedFailed
}
