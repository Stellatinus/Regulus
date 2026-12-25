package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/managers"
	"github.com/CodexCircle/Regulus/internal/roothelper"
)

const (
	maxRevertEventQueue = 64
	maxRevertError      = 500
)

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
	})
	if err != nil {
		return fmt.Errorf("%w: %v", managers.ErrRevertUnreachable, err)
	}
	return refusal(resp)
}

// refusal turns an answer of the helper that is not OK into an error.
func refusal(resp roothelper.Response) error {
	if resp.OK {
		return nil
	}
	if resp.Code == roothelper.CodeRefused && slices.Contains(resp.Args, managers.ReasonNotPending) {
		return managers.ErrNotPending
	}
	return fmt.Errorf("%s: %s", resp.Code, resp.Message)
}

func (r *ManagerRevertRunner) onEvent(manager, id, outcome string, err error) {
	ev := &agentv1.ManagerRevertEvent{
		Manager:  manager,
		ChangeId: id,
		Outcome:  outcome,
	}
	if err != nil {
		ev.Outcome = "revert_failed"
		ev.Error = clipError(err.Error())
	}
	r.enqueue(ev)
}

func clipError(s string) string {
	if len(s) > maxRevertError {
		return strings.ToValidUTF8(s[:maxRevertError], "") + " [cut]"
	}
	return s
}

// enqueue keeps ev for the hub. The queue is bounded: when it is full the
// newcomer is dropped (ENG-6); the helper's journal still has it.
func (r *ManagerRevertRunner) enqueue(ev *agentv1.ManagerRevertEvent) {
	if r.Events == nil {
		return
	}
	select {
	case r.Events <- ev:
	default:
	}
}

// Recover reloads persisted pending reverts after an agent restart, reverting
// expired plans and re-arming the others, and takes over the changes the
// helper holds that the agent never heard of (it stopped before the answer of
// manager.apply).
func (r *ManagerRevertRunner) Recover(ctx context.Context) error {
	return errors.Join(r.Commits.Recover(ctx), r.adopt(ctx))
}

// adopt schedules the pending changes of the root helper that have no timer.
// No helper, or one without manager.pending, holds nothing for us.
func (r *ManagerRevertRunner) adopt(ctx context.Context) error {
	if r.CallHelper == nil && !roothelper.Available(r.SocketPath) {
		return nil
	}
	resp, err := r.call(ctx, managers.OpManagerPending, "", nil)
	if err != nil {
		return err
	}
	if resp.Code == roothelper.CodeUnknownOperation {
		return nil
	}
	if err := refusal(resp); err != nil {
		return err
	}
	var plans []managers.RevertPlan
	if len(resp.Data) > 0 {
		if err := json.Unmarshal(resp.Data, &plans); err != nil {
			return fmt.Errorf("decode manager.pending result: %w", err)
		}
	}
	var errs []error
	for _, plan := range plans {
		if r.Commits.HasPending(plan.Manager) {
			continue
		}
		errs = append(errs, r.Commits.SchedulePlan(plan))
	}
	return errors.Join(errs...)
}

// Apply invokes manager.apply on the root helper and, if the operation is
// LevelCommitConfirmed, persists the returned RevertPlan and starts the
// agent-side revert timer.
func (r *ManagerRevertRunner) Apply(ctx context.Context, managerID, changeID, op string, params json.RawMessage) error {
	if r.Commits.HasPending(managerID) {
		return managers.ErrManagerBusy
	}
	resp, err := r.call(ctx, managers.OpManagerApply, managerID, managers.ApplyArgs{
		ChangeID: changeID,
		Op:       op,
		Params:   params,
	})
	if err != nil {
		// The change may have been made all the same.
		return errors.Join(err, r.adopt(context.WithoutCancel(ctx)))
	}
	if err := refusal(resp); err != nil {
		return err
	}
	var result struct {
		PendingConfirm bool                 `json:"pending_confirm"`
		RevertPlan     *managers.RevertPlan `json:"revert_plan"`
	}
	if len(resp.Data) > 0 {
		if err := json.Unmarshal(resp.Data, &result); err != nil {
			return errors.Join(fmt.Errorf("decode manager.apply result: %w", err), r.adopt(context.WithoutCancel(ctx)))
		}
	}
	if result.PendingConfirm {
		if result.RevertPlan == nil {
			return errors.Join(errors.New("root helper did not return a replayable revert plan"), r.adopt(context.WithoutCancel(ctx)))
		}
		return r.Commits.SchedulePlan(*result.RevertPlan)
	}
	return nil
}

// Confirm confirms a pending commit-confirmed change on the root helper and
// then on the agent: until the helper has it, the revert stays scheduled.
func (r *ManagerRevertRunner) Confirm(ctx context.Context, managerID, changeID string) error {
	return r.Commits.ConfirmWith(changeID, func() error {
		resp, err := r.call(ctx, managers.OpManagerConfirm, managerID, managers.ConfirmChangeArgs{
			ChangeID: changeID,
		})
		if err != nil {
			return err
		}
		return refusal(resp)
	})
}

func (a *agent) revertEventsChan() <-chan *agentv1.ManagerRevertEvent {
	if a.managerReverts == nil {
		return nil
	}
	return a.managerReverts.Events
}
