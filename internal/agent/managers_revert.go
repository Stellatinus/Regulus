package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/managers"
	"github.com/CodexCircle/Regulus/internal/roothelper"
)

const maxRevertEventQueue = 64

// ManagerRevertRunner drives commit-confirmed reverts on the agent, persists
// pending RevertPlans on disk across agent and helper restarts, and emits
// ManagerRevertEvent notifications to the hub (#1299).
type ManagerRevertRunner struct {
	Store   *managers.PendingStore
	Commits *managers.CommitConfirmed
	// CallHelper invokes the unified root helper; nil uses SocketPath.
	CallHelper func(ctx context.Context, op, id string, args any) (roothelper.Response, error)
	SocketPath string
	// Events receives outcomes (including revert failures) to forward to the hub.
	Events chan *agentv1.ManagerRevertEvent
}

// NewManagerRevertRunner creates a ManagerRevertRunner backed by stateDir.
func NewManagerRevertRunner(stateDir, socketPath string, timeout time.Duration) *ManagerRevertRunner {
	if socketPath == "" {
		socketPath = roothelper.DefaultSocketPath
	}
	store := managers.NewPendingStore(stateDir)
	r := &ManagerRevertRunner{
		Store:      store,
		SocketPath: socketPath,
		Events:     make(chan *agentv1.ManagerRevertEvent, maxRevertEventQueue),
	}
	cc := managers.NewCommitConfirmed(timeout)
	cc.Store = store
	cc.Runner = r.runRevert
	cc.OnEvent = r.onEvent
	r.Commits = cc
	return r
}

func (r *ManagerRevertRunner) call(ctx context.Context, op, id string, args any) (roothelper.Response, error) {
	if r.CallHelper != nil {
		return r.CallHelper(ctx, op, id, args)
	}
	return roothelper.NewClient(r.SocketPath).Call(ctx, op, id, args)
}

func (r *ManagerRevertRunner) runRevert(ctx context.Context, plan managers.RevertPlan) error {
	resp, err := r.call(ctx, managers.OpManagerRevert, plan.Manager, managers.RevertArgs{
		ChangeID: plan.ChangeID,
		Op:       plan.Op,
		Params:   plan.Params,
	})
	if err != nil {
		return err
	}
	if !resp.OK {
		return fmt.Errorf("%s: %s", resp.Code, resp.Message)
	}
	return nil
}

func (r *ManagerRevertRunner) onEvent(manager, id, outcome string, err error) {
	ev := &agentv1.ManagerRevertEvent{
		Manager:  manager,
		ChangeId: id,
		Outcome:  outcome,
	}
	if err != nil {
		ev.Outcome = "revert_failed"
		ev.Error = err.Error()
	}
	if r.Events == nil {
		return
	}
	select {
	case r.Events <- ev:
	default:
		// Bounded queue (ENG-6): drop oldest or newest if full.
	}
}

// Recover reloads persisted pending reverts after an agent restart and reverts
// any expired plans or re-arms timers for remaining windows (#1299).
func (r *ManagerRevertRunner) Recover(ctx context.Context) error {
	return r.Commits.Recover(ctx)
}

// Apply invokes manager.apply on the root helper and, if the operation is
// LevelCommitConfirmed, persists the returned RevertPlan and starts the
// agent-side revert timer.
func (r *ManagerRevertRunner) Apply(ctx context.Context, managerID, changeID, op string, params json.RawMessage) error {
	resp, err := r.call(ctx, managers.OpManagerApply, managerID, managers.ApplyArgs{
		ChangeID: changeID,
		Op:       op,
		Params:   params,
	})
	if err != nil {
		return err
	}
	if !resp.OK {
		return fmt.Errorf("%s: %s", resp.Code, resp.Message)
	}
	var result struct {
		PendingConfirm bool                 `json:"pending_confirm"`
		RevertPlan     *managers.RevertPlan `json:"revert_plan"`
	}
	if len(resp.Data) > 0 {
		if err := json.Unmarshal(resp.Data, &result); err != nil {
			return fmt.Errorf("decode manager.apply result: %w", err)
		}
	}
	if result.PendingConfirm {
		if result.RevertPlan == nil {
			return errors.New("root helper did not return a replayable revert plan")
		}
		return r.Commits.SchedulePlan(*result.RevertPlan)
	}
	return nil
}

// Confirm confirms a pending commit-confirmed change on both the agent and the
// root helper.
func (r *ManagerRevertRunner) Confirm(ctx context.Context, managerID, changeID string) error {
	if err := r.Commits.Confirm(changeID); err != nil {
		return err
	}
	resp, err := r.call(ctx, managers.OpManagerConfirm, managerID, managers.ConfirmChangeArgs{
		ChangeID: changeID,
	})
	if err != nil {
		return err
	}
	if !resp.OK {
		return fmt.Errorf("%s: %s", resp.Code, resp.Message)
	}
	return nil
}

func (a *agent) revertEventsChan() <-chan *agentv1.ManagerRevertEvent {
	if a.managerReverts == nil {
		return nil
	}
	return a.managerReverts.Events
}
