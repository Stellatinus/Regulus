package automation

import (
	"context"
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
	UserAllows(ctx context.Context, username, permission string) bool
}

// ActionRunner executes the closed core operations of version 1 (ARCH-4).
type ActionRunner interface {
	Notify(ctx context.Context, automationName, detail string) error
	RunNodeUpdates(ctx context.Context, nodeID string) error
	AppStart(ctx context.Context, nodeID, appID string) error
	AppStop(ctx context.Context, nodeID, appID string) error
}

// Auditor records security-relevant automation events without content (SEC-12).
type Auditor interface {
	Audit(ctx context.Context, actor, event, target, detail string)
}

// RequirementController inspects, starts, and stops required resources on
// target nodes (#1169, #803).
type RequirementController interface {
	Check(ctx context.Context, req Requirement) (running bool, known bool, err error)
	Start(ctx context.Context, req Requirement) error
	Stop(ctx context.Context, req Requirement) error
}

// EngineDeps groups the collaborators of Engine.
type EngineDeps struct {
	Store        *Store
	Nodes        NodeReader
	Perms        PermChecker
	Actions      ActionRunner
	Requirements RequirementController
	Audit        Auditor
}

// Engine evaluates automation triggers, conditions, permissions and actions on
// the active hub (#1168).
type Engine struct {
	deps EngineDeps
	mu   sync.Mutex // serializes runs so concurrent triggers do not interleave
}

// NewEngine constructs an automation runtime Engine.
func NewEngine(deps EngineDeps) *Engine {
	return &Engine{deps: deps}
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
		runs = append(runs, e.execute(ctx, rec, rec.Definition.Trigger.Kind, slot, now))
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
		runs = append(runs, e.execute(ctx, rec, kind, ref, now))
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
		runs = append(runs, e.execute(ctx, rec, kind, ref, now))
	}
	return runs, nil
}

func (e *Engine) execute(ctx context.Context, rec Record, triggerKind, triggerRef string, now time.Time) Run {
	e.mu.Lock()
	defer e.mu.Unlock()

	def := rec.Definition
	run := Run{
		ID:           newRunID(),
		AutomationID: def.ID,
		Version:      def.Version,
		Owner:        rec.Owner,
		TriggerKind:  triggerKind,
		TriggerRef:   triggerRef,
		StartedAt:    now.UTC(),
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

	// Prepare cross-node requirements (#1169, #803).
	kept, reqSteps, reqOK := e.prepareRequirements(ctx, def, run.ID, nodes, nodesErr)
	run.Steps = append(run.Steps, reqSteps...)
	if !reqOK {
		run.Outcome = OutcomeFailed
		e.restoreKeepStates(ctx, kept, &run)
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
		if err := e.runAction(ctx, def, act, target, nodes); err != nil {
			run.Outcome = OutcomeFailed
			run.Steps = append(run.Steps, RunStep{
				Kind:   act.Kind,
				Target: target,
				Result: "failed",
				Code:   "action_failed",
			})
			break
		}
		run.Steps = append(run.Steps, RunStep{
			Kind:   act.Kind,
			Target: target,
			Result: "ok",
		})
	}
	e.restoreKeepStates(ctx, kept, &run)
	run.EndedAt = now.UTC()
	e.finishRun(ctx, run)
	return run
}

// CheckRequirements verifies that every node named in def.Requires exists and
// is connected (NODE-8), and checks each requirement when enabling (#1169).
func (e *Engine) CheckRequirements(ctx context.Context, def Definition) error {
	if len(def.Requires) == 0 {
		return nil
	}
	nodes, err := e.readNodes(ctx)
	if err != nil {
		return fmt.Errorf("read nodes: %w", err)
	}
	byID := map[string]NodeSnapshot{}
	for _, n := range nodes {
		byID[n.ID] = n
	}
	for _, req := range def.Requires {
		n, ok := byID[req.Node]
		if !ok {
			return fmt.Errorf("requirement node %q not found", req.Node)
		}
		if !n.Connected {
			return fmt.Errorf("requirement node %q is not connected", req.Node)
		}
		if e.deps.Requirements != nil && req.WhenOff == "fail" {
			running, known, err := e.deps.Requirements.Check(ctx, req)
			if err != nil || !known || !running {
				return fmt.Errorf("requirement %s %q on %q is not running (policy: fail)", req.Kind, req.Name, req.Node)
			}
		}
	}
	return nil
}

func (e *Engine) prepareRequirements(ctx context.Context, def Definition, runID string, nodes []NodeSnapshot, nodesErr error) ([]KeepState, []RunStep, bool) {
	if len(def.Requires) == 0 {
		return nil, nil, true
	}
	if nodesErr != nil {
		return nil, []RunStep{{Kind: "requires", Result: "failed", Code: "nodes_unavailable"}}, false
	}
	byID := map[string]NodeSnapshot{}
	for _, n := range nodes {
		byID[n.ID] = n
	}
	var kept []KeepState
	var steps []RunStep
	for _, req := range def.Requires {
		target := req.Node + "/" + req.Kind + ":" + req.Name
		n, ok := byID[req.Node]
		if !ok {
			steps = append(steps, RunStep{Kind: "require:" + req.Kind, Target: target, Result: "failed", Code: "node_not_found"})
			return kept, steps, false
		}
		if !n.Connected {
			steps = append(steps, RunStep{Kind: "require:" + req.Kind, Target: target, Result: "failed", Code: "node_offline"})
			return kept, steps, false
		}
		if e.deps.Requirements == nil {
			steps = append(steps, RunStep{Kind: "require:" + req.Kind, Target: target, Result: "failed", Code: "requirements_unavailable"})
			return kept, steps, false
		}
		running, known, err := e.deps.Requirements.Check(ctx, req)
		if err != nil || !known {
			steps = append(steps, RunStep{Kind: "require:" + req.Kind, Target: target, Result: "failed", Code: "requirement_unknown"})
			return kept, steps, false
		}
		if running {
			steps = append(steps, RunStep{Kind: "require:" + req.Kind, Target: target, Result: "ok", Code: "already_running"})
			continue
		}
		switch req.WhenOff {
		case "fail":
			steps = append(steps, RunStep{Kind: "require:" + req.Kind, Target: target, Result: "failed", Code: "requirement_off"})
			return kept, steps, false
		case "keep":
			ks := KeepState{
				ID:           newRunID(),
				RunID:        runID,
				AutomationID: def.ID,
				NodeID:       req.Node,
				Kind:         req.Kind,
				Name:         req.Name,
			}
			if e.deps.Store != nil {
				saved, err := e.deps.Store.SaveKeepState(ctx, ks)
				if err != nil {
					steps = append(steps, RunStep{Kind: "require:" + req.Kind, Target: target, Result: "failed", Code: "keep_state_failed"})
					return kept, steps, false
				}
				ks = saved
			}
			if err := e.deps.Requirements.Start(ctx, req); err != nil {
				if e.deps.Store != nil {
					_ = e.deps.Store.DeleteKeepState(ctx, ks.ID)
				}
				steps = append(steps, RunStep{Kind: "require:" + req.Kind, Target: target, Result: "failed", Code: "requirement_start_failed"})
				return kept, steps, false
			}
			kept = append(kept, ks)
			steps = append(steps, RunStep{Kind: "require:" + req.Kind, Target: target, Result: "ok", Code: "started_keep"})
		default: // "start"
			if err := e.deps.Requirements.Start(ctx, req); err != nil {
				steps = append(steps, RunStep{Kind: "require:" + req.Kind, Target: target, Result: "failed", Code: "requirement_start_failed"})
				return kept, steps, false
			}
			steps = append(steps, RunStep{Kind: "require:" + req.Kind, Target: target, Result: "ok", Code: "started"})
		}
	}
	return kept, steps, true
}

func (e *Engine) restoreKeepStates(ctx context.Context, kept []KeepState, run *Run) {
	for i := len(kept) - 1; i >= 0; i-- {
		ks := kept[i]
		req := Requirement{Node: ks.NodeID, Kind: ks.Kind, Name: ks.Name, WhenOff: "keep"}
		target := ks.NodeID + "/" + ks.Kind + ":" + ks.Name
		if e.deps.Requirements == nil {
			continue
		}
		if err := e.deps.Requirements.Stop(ctx, req); err != nil {
			run.Outcome = OutcomeFailed
			run.Steps = append(run.Steps, RunStep{Kind: "restore:" + ks.Kind, Target: target, Result: "failed", Code: "restore_failed"})
			if e.deps.Audit != nil {
				e.deps.Audit.Audit(ctx, run.Owner, "automation_keep_restore_failed", ks.AutomationID, target)
			}
			continue
		}
		if e.deps.Store != nil {
			_ = e.deps.Store.DeleteKeepState(ctx, ks.ID)
		}
		run.Steps = append(run.Steps, RunStep{Kind: "restore:" + ks.Kind, Target: target, Result: "ok", Code: "restored_stopped"})
	}
}

// RestorePendingKeepStates restores any keep-state entries left behind by a
// hub crash or failover mid-run (NODE-6, #1169).
func (e *Engine) RestorePendingKeepStates(ctx context.Context) error {
	if e.deps.Store == nil || e.deps.Requirements == nil {
		return nil
	}
	pending, err := e.deps.Store.ListKeepStates(ctx)
	if err != nil {
		return err
	}
	for _, ks := range pending {
		req := Requirement{Node: ks.NodeID, Kind: ks.Kind, Name: ks.Name, WhenOff: "keep"}
		if err := e.deps.Requirements.Stop(ctx, req); err != nil {
			if e.deps.Audit != nil {
				e.deps.Audit.Audit(ctx, "system", "automation_keep_restore_failed", ks.AutomationID, ks.NodeID+"/"+ks.Kind+":"+ks.Name)
			}
			continue
		}
		_ = e.deps.Store.DeleteKeepState(ctx, ks.ID)
	}
	return nil
}

func (e *Engine) finishRun(ctx context.Context, run Run) {
	if e.deps.Store != nil {
		if saved, err := e.deps.Store.RecordRun(ctx, run); err == nil {
			run = saved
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

func (e *Engine) runAction(ctx context.Context, def Definition, act Action, target string, nodes []NodeSnapshot) error {
	if e.deps.Actions == nil {
		return fmt.Errorf("action runner not configured")
	}
	switch act.Kind {
	case "notify":
		return e.deps.Actions.Notify(ctx, def.Name, act.Detail)
	case "node.updates":
		targets := resolveActionNodes(target, nodes)
		if len(targets) == 0 {
			return fmt.Errorf("target node %q not found", target)
		}
		for _, id := range targets {
			if err := e.deps.Actions.RunNodeUpdates(ctx, id); err != nil {
				return err
			}
		}
		return nil
	case "app.start":
		targets := resolveActionNodes(target, nodes)
		if len(targets) == 0 {
			return fmt.Errorf("target node %q not found", target)
		}
		for _, id := range targets {
			if err := e.deps.Actions.AppStart(ctx, id, act.Name); err != nil {
				return err
			}
		}
		return nil
	case "app.stop":
		targets := resolveActionNodes(target, nodes)
		if len(targets) == 0 {
			return fmt.Errorf("target node %q not found", target)
		}
		for _, id := range targets {
			if err := e.deps.Actions.AppStop(ctx, id, act.Name); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("unsupported action kind %q", act.Kind)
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
	case "event.app_update_available":
		checks = append(checks, DryLine{Status: "ok", Key: "automations.dry.appUpdate", Args: map[string]any{"job": def.Trigger.Param}})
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
		if q.WhenOff == "keep" {
			key = "automations.plan.reqKeep"
		} else if q.WhenOff == "fail" {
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
