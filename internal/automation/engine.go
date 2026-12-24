package automation

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
)

// NodeSnapshot is the hub's view of one node at evaluation time.
type NodeSnapshot struct {
	ID        string
	Name      string
	Role      string // "hub", "hub-redundant", "agent"
	Connected bool
}

// NodeReader lists the nodes known to the hub.
type NodeReader interface {
	Nodes(ctx context.Context) ([]NodeSnapshot, error)
}

// PermChecker checks whether an automation's owner currently holds a
// permission (SEC-5).
type PermChecker interface {
	// UserActive reports whether the account exists and is enabled.
	UserActive(ctx context.Context, username string) bool
	UserAllows(ctx context.Context, username, permission string) bool
}

// ActionRunner executes the closed core operations of version 1 (ARCH-4).
type ActionRunner interface {
	Notify(ctx context.Context, automationName, detail string) error
	// RunNodeUpdates starts one package upgrade of all of nodeIDs. all says
	// that they are "every node": those that cannot be upgraded are left out.
	// The code is the step's result code (updates_started, ...).
	RunNodeUpdates(ctx context.Context, nodeIDs []string, all bool) (code string, err error)
	AppStart(ctx context.Context, nodeID, appID string) error
	AppStop(ctx context.Context, nodeID, appID string) error
}

// Auditor records security-relevant automation events without content (SEC-12).
type Auditor interface {
	Audit(ctx context.Context, actor, event, target, detail string)
}

// EngineDeps groups the collaborators of Engine.
type EngineDeps struct {
	Store   *Store
	Nodes   NodeReader
	Perms   PermChecker
	Actions ActionRunner
	Audit   Auditor
	// Queued makes Tick and Fire claim and queue runs, which Work then
	// executes, so that a slow action holds up neither the scheduler nor the
	// source of an event.
	Queued bool
}

// Engine evaluates automation triggers, conditions, permissions and actions on
// the active hub (#1168).
type Engine struct {
	deps  EngineDeps
	mu    sync.Mutex // serializes runs so concurrent triggers do not interleave
	queue chan queuedRun
}

// NewEngine constructs an automation runtime Engine.
func NewEngine(deps EngineDeps) *Engine {
	return &Engine{deps: deps, queue: make(chan queuedRun, MaxQueuedRuns)}
}

// MaxQueuedRuns bounds the runs waiting to be executed (ENG-6): a firing over
// it is refused and recorded as such.
const MaxQueuedRuns = 64

// queuedRun is one claimed firing that waits for Work.
type queuedRun struct {
	id, kind, ref string
	seen          time.Time // the record's UpdatedAt when it fired
	at            time.Time
}

// Work executes queued runs, one at a time, until ctx ends.
func (e *Engine) Work(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case q := <-e.queue:
			e.runQueued(ctx, q)
		}
	}
}

// dispatch executes the firing, or queues it when the engine is Queued. It
// returns the run when there is one to return already.
func (e *Engine) dispatch(ctx context.Context, rec Record, kind, ref string, now time.Time) (Run, bool) {
	if !e.deps.Queued {
		return e.execute(ctx, rec, kind, ref, now), true
	}
	select {
	case e.queue <- queuedRun{id: rec.Definition.ID, kind: kind, ref: ref, seen: rec.UpdatedAt, at: now}:
		return Run{}, false
	default:
		return e.notRun(ctx, rec, kind, ref, now, OutcomeRefused, "queue_full"), true
	}
}

// runQueued executes a queued firing, unless the automation was disabled or
// changed while it waited: what runs is what was enabled when it fired.
func (e *Engine) runQueued(ctx context.Context, q queuedRun) {
	rec, err := e.deps.Store.Get(ctx, q.id)
	if err != nil {
		return // deleted, or the database is not there
	}
	if !rec.Definition.Enabled || !rec.UpdatedAt.Equal(q.seen) {
		e.notRun(ctx, rec, q.kind, q.ref, q.at, OutcomeSkipped, "automation_changed")
		return
	}
	e.execute(ctx, rec, q.kind, q.ref, q.at)
}

// notRun records a firing that executed nothing.
func (e *Engine) notRun(ctx context.Context, rec Record, kind, ref string, now time.Time, outcome Outcome, code string) Run {
	run := newRun(rec, kind, ref, now)
	run.Outcome = outcome
	run.Steps = []RunStep{{Kind: "run", Result: string(outcome), Code: code}}
	run.EndedAt = now.UTC()
	e.finishRun(ctx, run)
	return run
}

func newRun(rec Record, kind, ref string, now time.Time) Run {
	return Run{
		ID:           newRunID(),
		AutomationID: rec.Definition.ID,
		Version:      rec.Definition.Version,
		Owner:        rec.Owner,
		TriggerKind:  kind,
		TriggerRef:   ref,
		StartedAt:    now.UTC(),
	}
}

// OwnerActive reports whether username can own a run: an existing, enabled
// account (SEC-5). With no permission checker nobody can (SEC-1).
func (e *Engine) OwnerActive(ctx context.Context, username string) bool {
	return e.deps.Perms != nil && e.deps.Perms.UserActive(ctx, username)
}

// TriggerAvailable reports whether the hub has a source for the trigger. A
// trigger without one is a valid draft, and cannot be enabled (UX-2).
func TriggerAvailable(t Trigger) bool {
	return t.Kind != "event.app_update_available"
}

// RequiredPermission returns the core permission required by an action kind,
// or "" when no extra permission beyond enabling is needed.
func RequiredPermission(actionKind string) string {
	switch actionKind {
	case "node.updates":
		return auth.PermCoreUpdate
	case "app.start", "app.stop":
		return auth.PermAppsManage
	default:
		return ""
	}
}

// RequiredPermissions returns the deduplicated list of permissions required by
// all actions in def (for display before enabling, ECO-4).
func RequiredPermissions(def Definition) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range def.Actions {
		p := RequiredPermission(a.Kind)
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// TickSchedule evaluates all enabled schedule.cron and schedule.daily
// automations at now (evaluated in now's location, i.e. the hub's local time).
func (e *Engine) TickSchedule(ctx context.Context, now time.Time) ([]Run, error) {
	if e.deps.Store == nil {
		return nil, nil
	}
	recs, err := e.deps.Store.List(ctx)
	if err != nil {
		return nil, err
	}
	var runs []Run
	for _, rec := range recs {
		if !rec.Definition.Enabled {
			continue
		}
		slot, match := ScheduleSlot(rec.Definition.Trigger, now)
		if !match {
			continue
		}
		claimed, err := e.deps.Store.ClaimScheduleSlot(ctx, rec.Definition.ID, slot)
		if err != nil || !claimed {
			continue
		}
		if run, ok := e.dispatch(ctx, rec, rec.Definition.Trigger.Kind, slot, now); ok {
			runs = append(runs, run)
		}
	}
	return runs, nil
}

// FireAlert runs all enabled automations matching alert.opened or
// alert.resolved for condition.
func (e *Engine) FireAlert(ctx context.Context, kind, condition, ref string, now time.Time) ([]Run, error) {
	if e.deps.Store == nil {
		return nil, nil
	}
	if kind != "alert.opened" && kind != "alert.resolved" {
		return nil, nil
	}
	recs, err := e.deps.Store.List(ctx)
	if err != nil {
		return nil, err
	}
	var runs []Run
	for _, rec := range recs {
		if !rec.Definition.Enabled {
			continue
		}
		t := rec.Definition.Trigger
		if t.Kind != kind {
			continue
		}
		if t.Param != "any" && t.Param != condition {
			continue
		}
		if run, ok := e.dispatch(ctx, rec, kind, ref, now); ok {
			runs = append(runs, run)
		}
	}
	return runs, nil
}

// FireEvent runs all enabled automations matching event.app_update_available or
// event.job_finished.
func (e *Engine) FireEvent(ctx context.Context, kind, param, ref string, now time.Time) ([]Run, error) {
	if e.deps.Store == nil {
		return nil, nil
	}
	recs, err := e.deps.Store.List(ctx)
	if err != nil {
		return nil, err
	}
	var runs []Run
	for _, rec := range recs {
		if !rec.Definition.Enabled {
			continue
		}
		t := rec.Definition.Trigger
		if t.Kind != kind {
			continue
		}
		if kind == "event.job_finished" && t.Param != "any" && t.Param != param {
			continue
		}
		if run, ok := e.dispatch(ctx, rec, kind, ref, now); ok {
			runs = append(runs, run)
		}
	}
	return runs, nil
}

func (e *Engine) execute(ctx context.Context, rec Record, triggerKind, triggerRef string, now time.Time) Run {
	e.mu.Lock()
	defer e.mu.Unlock()

	def := rec.Definition
	run := newRun(rec, triggerKind, triggerRef, now)
	if !e.OwnerActive(ctx, rec.Owner) {
		run.Outcome = OutcomeRefused
		run.Steps = []RunStep{{Kind: "owner", Result: "refused", Code: "owner_unavailable"}}
		run.EndedAt = now.UTC()
		e.finishRun(ctx, run)
		return run
	}

	nodes, nodesErr := e.readNodes(ctx)
	condOK, condCode := e.checkCondition(def, nodes, nodesErr, now)
	if !condOK {
		run.Outcome = OutcomeSkipped
		run.Steps = []RunStep{{Kind: "condition:" + def.Condition.Kind, Result: "skipped", Code: condCode}}
		run.EndedAt = now.UTC()
		e.finishRun(ctx, run)
		return run
	}

	run.Outcome = OutcomeOK
	for _, act := range def.Actions {
		target := act.Node
		if target == "" {
			target = def.Node
		}
		if perm := RequiredPermission(act.Kind); perm != "" {
			if e.deps.Perms == nil || !e.deps.Perms.UserAllows(ctx, rec.Owner, perm) {
				run.Outcome = OutcomeRefused
				run.Steps = append(run.Steps, RunStep{
					Kind:   act.Kind,
					Target: target,
					Result: "refused",
					Code:   "permission_denied",
				})
				break
			}
		}
		code, err := e.runAction(ctx, def, act, target, nodes)
		if err != nil {
			run.Outcome = OutcomeFailed
			run.Steps = append(run.Steps, RunStep{
				Kind:   act.Kind,
				Target: target,
				Result: "failed",
				Code:   cmp.Or(code, "action_failed"),
			})
			break
		}
		run.Steps = append(run.Steps, RunStep{
			Kind:   act.Kind,
			Target: target,
			Result: "ok",
			Code:   code,
		})
	}
	run.EndedAt = now.UTC()
	e.finishRun(ctx, run)
	return run
}

func (e *Engine) finishRun(ctx context.Context, run Run) {
	if e.deps.Store != nil {
		// An automation deleted while it ran leaves no history behind.
		if _, err := e.deps.Store.Get(ctx, run.AutomationID); !errors.Is(err, ErrNotFound) {
			_, _ = e.deps.Store.RecordRun(ctx, run)
		}
	}
	if e.deps.Audit != nil {
		// SEC-12: record trigger, outcome and action count, never message content.
		detail := fmt.Sprintf("trigger=%s outcome=%s steps=%d", run.TriggerKind, run.Outcome, len(run.Steps))
		e.deps.Audit.Audit(ctx, run.Owner, "automation_run", run.AutomationID, detail)
	}
}

func (e *Engine) readNodes(ctx context.Context) ([]NodeSnapshot, error) {
	if e.deps.Nodes == nil {
		return nil, nil
	}
	return e.deps.Nodes.Nodes(ctx)
}

func (e *Engine) checkCondition(def Definition, nodes []NodeSnapshot, nodesErr error, now time.Time) (bool, string) {
	switch def.Condition.Kind {
	case "", "always":
		return true, ""
	case "time_window":
		if InsideTimeWindow(def.Condition.From, def.Condition.To, now) {
			return true, ""
		}
		return false, "outside_time_window"
	case "node_online":
		if nodesErr != nil {
			return false, "nodes_unavailable"
		}
		scope := scopeNodes(def.Node, nodes)
		if len(scope) == 0 {
			return false, "node_not_found"
		}
		for _, n := range scope {
			if !n.Connected {
				return false, "node_offline"
			}
		}
		return true, ""
	case "hubs_only":
		if nodesErr != nil {
			return false, "nodes_unavailable"
		}
		scope := scopeNodes(def.Node, nodes)
		for _, n := range scope {
			if n.Role == "hub" || n.Role == "hub-redundant" {
				return true, ""
			}
		}
		return false, "not_a_hub"
	default:
		return false, "unsupported_condition"
	}
}

func scopeNodes(target string, nodes []NodeSnapshot) []NodeSnapshot {
	if target == "all" {
		return nodes
	}
	var out []NodeSnapshot
	for _, n := range nodes {
		if n.ID == target {
			out = append(out, n)
		}
	}
	return out
}

func (e *Engine) runAction(ctx context.Context, def Definition, act Action, target string, nodes []NodeSnapshot) (string, error) {
	if e.deps.Actions == nil {
		return "", fmt.Errorf("action runner not configured")
	}
	switch act.Kind {
	case "notify":
		return "", e.deps.Actions.Notify(ctx, def.Name, act.Detail)
	case "node.updates":
		targets := resolveActionNodes(target, nodes)
		if len(targets) == 0 {
			return "", fmt.Errorf("target node %q not found", target)
		}
		return e.deps.Actions.RunNodeUpdates(ctx, targets, target == "all")
	case "app.start":
		targets := resolveActionNodes(target, nodes)
		if len(targets) == 0 {
			return "", fmt.Errorf("target node %q not found", target)
		}
		for _, id := range targets {
			if err := e.deps.Actions.AppStart(ctx, id, act.Name); err != nil {
				return "", err
			}
		}
		return "", nil
	case "app.stop":
		targets := resolveActionNodes(target, nodes)
		if len(targets) == 0 {
			return "", fmt.Errorf("target node %q not found", target)
		}
		for _, id := range targets {
			if err := e.deps.Actions.AppStop(ctx, id, act.Name); err != nil {
				return "", err
			}
		}
		return "", nil
	default:
		return "", fmt.Errorf("unsupported action kind %q", act.Kind)
	}
}

func resolveActionNodes(target string, nodes []NodeSnapshot) []string {
	if target != "all" {
		if target == "" {
			return nil
		}
		return []string{target}
	}
	var ids []string
	for _, n := range nodes {
		if n.Connected {
			ids = append(ids, n.ID)
		}
	}
	return ids
}

// DryLine is one check or plan line returned by DryRun. Keys match the
// dashboard's i18n catalog (dashboard/src/automations/model.ts).
type DryLine struct {
	Status string         `json:"status"` // ok, warn, fail, unknown
	Key    string         `json:"key"`
	Args   map[string]any `json:"args,omitempty"`
}

// DryRunReport is the hub's dry-run simulation result (#1168, #476).
type DryRunReport struct {
	Checks   []DryLine `json:"checks"`
	Plan     []DryLine `json:"plan"`
	Runnable bool      `json:"runnable"`
}

// DryRun simulates trigger, condition and requirements and builds the ordered
// action plan without executing anything or writing an audit entry.
func (e *Engine) DryRun(ctx context.Context, def Definition, now time.Time) DryRunReport {
	var checks []DryLine
	nodes, nodesErr := e.readNodes(ctx)
	nodeName := func(id string) string {
		if id == "all" {
			return "all"
		}
		for _, n := range nodes {
			if n.ID == id && n.Name != "" {
				return n.Name
			}
		}
		return id
	}
	findNode := func(id string) (NodeSnapshot, bool) {
		for _, n := range nodes {
			if n.ID == id {
				return n, true
			}
		}
		return NodeSnapshot{}, false
	}

	// 1. Trigger
	if !TriggerAvailable(def.Trigger) {
		checks = append(checks, DryLine{Status: "fail", Key: "automations.dry.triggerUnavailable", Args: map[string]any{"kind": def.Trigger.Kind}})
	}
	switch def.Trigger.Kind {
	case "schedule.cron":
		if validCron5(def.Trigger.Param) {
			checks = append(checks, DryLine{Status: "ok", Key: "automations.dry.cron", Args: map[string]any{"expr": def.Trigger.Param}})
		} else {
			checks = append(checks, DryLine{Status: "fail", Key: "automations.dry.cronBad", Args: map[string]any{"expr": def.Trigger.Param}})
		}
	case "schedule.daily":
		if validHHMM(def.Trigger.Param) {
			checks = append(checks, DryLine{Status: "ok", Key: "automations.dry.daily", Args: map[string]any{"time": def.Trigger.Param}})
		} else {
			checks = append(checks, DryLine{Status: "fail", Key: "automations.dry.dailyBad", Args: map[string]any{"time": def.Trigger.Param}})
		}
	case "alert.opened":
		checks = append(checks, DryLine{Status: "ok", Key: "automations.dry.alertOpened", Args: map[string]any{"condition": def.Trigger.Param}})
	case "alert.resolved":
		checks = append(checks, DryLine{Status: "ok", Key: "automations.dry.alertResolved", Args: map[string]any{"condition": def.Trigger.Param}})
	case "event.job_finished":
		checks = append(checks, DryLine{Status: "ok", Key: "automations.dry.jobFinished", Args: map[string]any{"job": def.Trigger.Param}})
	}

	// 2. Condition
	switch def.Condition.Kind {
	case "", "always":
		checks = append(checks, DryLine{Status: "ok", Key: "automations.dry.condAlways"})
	case "time_window":
		if !validHHMM(def.Condition.From) || !validHHMM(def.Condition.To) {
			checks = append(checks, DryLine{Status: "fail", Key: "automations.dry.windowBad"})
		} else if InsideTimeWindow(def.Condition.From, def.Condition.To, now) {
			checks = append(checks, DryLine{Status: "ok", Key: "automations.dry.windowInside", Args: map[string]any{"from": def.Condition.From, "to": def.Condition.To}})
		} else {
			checks = append(checks, DryLine{Status: "warn", Key: "automations.dry.windowOutside", Args: map[string]any{"from": def.Condition.From, "to": def.Condition.To}})
		}
	default:
		if nodesErr != nil || e.deps.Nodes == nil {
			checks = append(checks, DryLine{Status: "unknown", Key: "automations.dry.nodesUnknown"})
		} else {
			scope := scopeNodes(def.Node, nodes)
			if len(scope) == 0 {
				checks = append(checks, DryLine{Status: "fail", Key: "automations.dry.nodeMissing", Args: map[string]any{"node": nodeName(def.Node)}})
			} else if def.Condition.Kind == "node_online" {
				var off []string
				for _, n := range scope {
					if !n.Connected {
						off = append(off, nodeName(n.ID))
					}
				}
				if len(off) == 0 {
					checks = append(checks, DryLine{Status: "ok", Key: "automations.dry.condOnline"})
				} else {
					checks = append(checks, DryLine{Status: "warn", Key: "automations.dry.condOffline", Args: map[string]any{"nodes": strings.Join(off, ", ")}})
				}
			} else if def.Condition.Kind == "hubs_only" {
				hasHub := false
				for _, n := range scope {
					if n.Role == "hub" || n.Role == "hub-redundant" {
						hasHub = true
						break
					}
				}
				if hasHub {
					checks = append(checks, DryLine{Status: "ok", Key: "automations.dry.condHubs", Args: map[string]any{"count": 1}})
				} else {
					checks = append(checks, DryLine{Status: "warn", Key: "automations.dry.condNoHub"})
				}
			}
		}
	}

	// 3. Requirements
	for _, q := range def.Requires {
		args := map[string]any{"kind": q.Kind, "name": q.Name, "node": nodeName(q.Node)}
		if nodesErr != nil || e.deps.Nodes == nil {
			checks = append(checks, DryLine{Status: "unknown", Key: "automations.dry.nodesUnknown"})
		} else if n, ok := findNode(q.Node); !ok {
			checks = append(checks, DryLine{Status: "fail", Key: "automations.dry.reqNodeMissing", Args: args})
		} else if !n.Connected {
			checks = append(checks, DryLine{Status: "fail", Key: "automations.dry.reqNodeOffline", Args: args})
		} else if q.WhenOff == "fail" {
			checks = append(checks, DryLine{Status: "unknown", Key: "automations.dry.reqUnknownFail", Args: args})
		} else {
			checks = append(checks, DryLine{Status: "unknown", Key: "automations.dry.reqUnknown", Args: args})
		}
	}

	// 4. Ordered plan
	var plan []DryLine
	for _, q := range def.Requires {
		args := map[string]any{"kind": q.Kind, "name": q.Name, "node": nodeName(q.Node)}
		key := "automations.plan.reqStart"
		switch q.WhenOff {
		case "keep":
			key = "automations.plan.reqKeep"
		case "fail":
			key = "automations.plan.reqFail"
		}
		plan = append(plan, DryLine{Status: "ok", Key: key, Args: args})
	}
	for _, act := range def.Actions {
		target := act.Node
		if target == "" {
			target = def.Node
		}
		key := "automations.plan.notify"
		switch act.Kind {
		case "node.updates":
			key = "automations.plan.updates"
		case "app.start":
			key = "automations.plan.appStart"
		case "app.stop":
			key = "automations.plan.appStop"
		}
		plan = append(plan, DryLine{
			Status: "ok",
			Key:    key,
			Args: map[string]any{
				"node":       nodeName(target),
				"name":       act.Name,
				"detail":     act.Detail,
				"permission": RequiredPermission(act.Kind),
			},
		})
	}
	for _, q := range def.Requires {
		if q.WhenOff == "keep" {
			plan = append(plan, DryLine{
				Status: "ok",
				Key:    "automations.plan.restore",
				Args:   map[string]any{"kind": q.Kind, "name": q.Name, "node": nodeName(q.Node)},
			})
		}
	}

	runnable := true
	for _, c := range checks {
		if c.Status == "fail" {
			runnable = false
			break
		}
	}
	return DryRunReport{Checks: checks, Plan: plan, Runnable: runnable}
}
