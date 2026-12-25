package managers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

// Closed set of unified root helper operations for system managers (#409, ARCH-4).
const (
	OpManagerDetect         = "manager.detect"
	OpManagerConfirmBackend = "manager.confirm_backend"
	OpManagerApply          = "manager.apply"
	OpManagerConfirm        = "manager.confirm"
	OpManagerRevert         = "manager.revert"
)

// ApplyArgs are the structured arguments for manager.apply. Requests name a
// manager ID (in Request.ID), operation ID, and structured parameters — never
// a shell command or raw path (ARCH-4).
type ApplyArgs struct {
	ChangeID string          `json:"change_id,omitempty"`
	Op       string          `json:"op"`
	Params   json.RawMessage `json:"params,omitempty"`
}

// ConfirmBackendArgs confirms a new detected backend after backend_changed.
type ConfirmBackendArgs struct {
	Backend string `json:"backend"`
}

// ConfirmChangeArgs identifies a pending commit-confirmed change.
type ConfirmChangeArgs struct {
	ChangeID string `json:"change_id"`
}

// RevertArgs identifies a pending commit-confirmed change to revert and
// optionally carries the replayable operation and parameters (#1299).
type RevertArgs struct {
	ChangeID string          `json:"change_id"`
	Op       string          `json:"op,omitempty"`
	Params   json.RawMessage `json:"params,omitempty"`
}

// Applier executes a named operation for a manager and optionally provides a
// revert closure for LevelCommitConfirmed operations.
type Applier interface {
	Level(op string) (GuardLevel, bool)
	Apply(ctx context.Context, managerID, op string, params json.RawMessage) (revertFn func(context.Context) error, err error)
}

// PlanApplier is an optional extension of Applier that returns a replayable
// RevertPlan for LevelCommitConfirmed operations so the revert can be
// persisted on disk and driven by the agent across restarts (#1299).
type PlanApplier interface {
	Applier
	ApplyWithPlan(ctx context.Context, managerID, op string, params json.RawMessage) (RevertPlan, error)
}

// HelperConfig wires manager detection, backend confirmation, operation
// execution, and commit-confirmed revert into roothelper.Server.
type HelperConfig struct {
	Registry *Registry
	Applier  Applier
	Commits  *CommitConfirmed
	// Store persists pending RevertPlan locks on disk so Level 1/2/3 ops stay
	// blocked across helper restarts (#1299).
	Store *PendingStore
	// AgentDriven, when true, returns the RevertPlan to the agent instead of
	// holding the revert timer in the root helper process (#1299).
	AgentDriven bool
	// Log receives the outcome of every commit-confirmed change and every
	// failed revert; nil means slog.Default(). It replaces Commits.OnEvent
	// when that is nil.
	Log *slog.Logger
}

// logEvents is the OnEvent of the root helper: a revert that fails leaves the
// change in place, so it must at least be in the journal.
func logEvents(log *slog.Logger) func(manager, id, outcome string, err error) {
	return func(manager, id, outcome string, err error) {
		if err != nil {
			log.Error("the revert of a change failed: the change is still in place", "manager", manager, "change_id", id, "outcome", outcome, "err", err)
			return
		}
		log.Info("commit-confirmed change ended", "manager", manager, "change_id", id, "outcome", outcome)
	}
}

// RegisterHelperOps registers the closed manager.* operations on srv (#409).
func RegisterHelperOps(srv *roothelper.Server, cfg HelperConfig) {
	if cfg.Registry == nil {
		cfg.Registry = NewRegistry()
	}
	if cfg.Commits == nil {
		cfg.Commits = NewCommitConfirmed(DefaultRevertTimeout)
	}
	if cfg.Store != nil && cfg.Commits.Store == nil {
		cfg.Commits.Store = cfg.Store
	}
	if cfg.Commits.Runner == nil && cfg.Applier != nil {
		cfg.Commits.Runner = func(ctx context.Context, plan RevertPlan) error {
			if _, ok := cfg.Applier.Level(plan.Op); !ok {
				return fmt.Errorf("unknown manager revert op %q", plan.Op)
			}
			_, err := cfg.Applier.Apply(ctx, plan.Manager, plan.Op, plan.Params)
			return err
		}
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.Commits.OnEvent == nil {
		cfg.Commits.OnEvent = logEvents(cfg.Log)
	}

	srv.Register(roothelper.OpSpec{
		Name:  OpManagerDetect,
		Level: roothelper.LevelRead,
		Handler: func(ctx context.Context, req roothelper.Request) roothelper.Response {
			if req.ID != "" {
				rep, err := cfg.Registry.CheckAllowed(ctx, req.ID)
				if errors.Is(err, ErrBackendChanged) {
					return roothelper.OKResponse(rep)
				}
				if err != nil {
					return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
				}
				return roothelper.OKResponse(rep)
			}
			reps, err := cfg.Registry.DetectAll(ctx)
			if err != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
			}
			return roothelper.OKResponse(reps)
		},
	})

	srv.Register(roothelper.OpSpec{
		Name:  OpManagerConfirmBackend,
		Level: roothelper.LevelAdmin,
		Handler: func(_ context.Context, req roothelper.Request) roothelper.Response {
			if req.ID == "" {
				return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, "manager id is required")
			}
			var args ConfirmBackendArgs
			if err := json.Unmarshal(req.Args, &args); err != nil || args.Backend == "" {
				return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, "backend is required")
			}
			cfg.Registry.SetConfirmed(req.ID, args.Backend)
			return roothelper.OKResponse(map[string]string{"manager": req.ID, "backend": args.Backend})
		},
	})

	srv.Register(roothelper.OpSpec{
		Name:  OpManagerApply,
		Level: roothelper.LevelAdmin,
		Handler: func(ctx context.Context, req roothelper.Request) roothelper.Response {
			if req.ID == "" {
				return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, "manager id is required")
			}
			var args ApplyArgs
			if err := json.Unmarshal(req.Args, &args); err != nil || args.Op == "" {
				return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, "op is required")
			}
			if _, err := cfg.Registry.CheckAllowed(ctx, req.ID); err != nil {
				if errors.Is(err, ErrBackendChanged) {
					return roothelper.ErrorResponse(roothelper.CodeRefused, err.Error(), "backend_changed")
				}
				return roothelper.ErrorResponse(roothelper.CodeRefused, err.Error())
			}
			if cfg.Applier == nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, "manager applier not configured")
			}
			lvl, ok := cfg.Applier.Level(args.Op)
			if !ok {
				return roothelper.ErrorResponse(roothelper.CodeUnknownOperation, fmt.Sprintf("unknown manager op %q", args.Op))
			}
			if lvl >= LevelNormal && cfg.Commits.HasPending(req.ID) {
				return roothelper.ErrorResponse(roothelper.CodeBusy, ErrManagerBusy.Error(), "change_pending")
			}
			if lvl == LevelCommitConfirmed {
				if args.ChangeID == "" {
					return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, "change_id is required for commit-confirmed operations")
				}
				if cfg.AgentDriven {
					pa, hasPlan := cfg.Applier.(PlanApplier)
					if !hasPlan {
						return roothelper.ErrorResponse(roothelper.CodeOperationFailed, "manager applier does not provide a replayable revert plan")
					}
					plan, err := pa.ApplyWithPlan(ctx, req.ID, args.Op, args.Params)
					if err != nil {
						return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
					}
					now := cfg.Commits.now()
					plan.Manager = req.ID
					plan.ChangeID = args.ChangeID
					if plan.CreatedAt.IsZero() {
						plan.CreatedAt = now
					}
					if plan.Deadline.IsZero() {
						plan.Deadline = now.Add(cfg.Commits.timeoutDuration())
					}
					if cfg.Store != nil {
						if err := cfg.Store.Save(plan); err != nil {
							return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
						}
					}
					return roothelper.OKResponse(map[string]any{
						"pending_confirm": true,
						"change_id":       args.ChangeID,
						"revert_plan":     plan,
					})
				}
				if pa, hasPlan := cfg.Applier.(PlanApplier); hasPlan {
					plan, err := cfg.Commits.BeginPlan(ctx, req.ID, args.ChangeID, func(cctx context.Context) (RevertPlan, error) {
						return pa.ApplyWithPlan(cctx, req.ID, args.Op, args.Params)
					})
					if errors.Is(err, ErrManagerBusy) {
						return roothelper.ErrorResponse(roothelper.CodeBusy, err.Error(), "change_pending")
					}
					if err != nil {
						return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
					}
					return roothelper.OKResponse(map[string]any{"pending_confirm": true, "change_id": args.ChangeID, "revert_plan": plan})
				}
				var revertFn func(context.Context) error
				revert := func(rctx context.Context) error {
					if revertFn == nil {
						return errors.New("the backend gave no way to revert this change")
					}
					return revertFn(rctx)
				}
				err := cfg.Commits.Begin(ctx, req.ID, args.ChangeID, func(cctx context.Context) error {
					var aerr error
					revertFn, aerr = cfg.Applier.Apply(cctx, req.ID, args.Op, args.Params)
					// A change that failed half way, with a way back, is undone
					// now: no timer is started for it.
					if aerr != nil && revertFn != nil {
						if rerr := revert(context.WithoutCancel(cctx)); rerr != nil {
							cfg.Log.Error("the revert of a failed change failed", "manager", req.ID, "change_id", args.ChangeID, "err", rerr)
							return errors.Join(aerr, fmt.Errorf("revert: %w", rerr))
						}
					}
					return aerr
				}, revert)
				if errors.Is(err, ErrManagerBusy) {
					return roothelper.ErrorResponse(roothelper.CodeBusy, err.Error(), "change_pending")
				}
				if err != nil {
					return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
				}
				return roothelper.OKResponse(map[string]any{"pending_confirm": true, "change_id": args.ChangeID})
			}
			if _, err := cfg.Applier.Apply(ctx, req.ID, args.Op, args.Params); err != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
			}
			return roothelper.OKResponse(map[string]any{"applied": true})
		},
	})

	srv.Register(roothelper.OpSpec{
		Name:  OpManagerConfirm,
		Level: roothelper.LevelOperate,
		Handler: func(_ context.Context, req roothelper.Request) roothelper.Response {
			var args ConfirmChangeArgs
			if err := json.Unmarshal(req.Args, &args); err != nil || args.ChangeID == "" {
				return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, "change_id is required")
			}
			if cfg.AgentDriven && cfg.Store != nil && req.ID != "" {
				if err := cfg.Store.Delete(req.ID, args.ChangeID); err != nil {
					return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
				}
				return roothelper.OKResponse(map[string]any{"confirmed": args.ChangeID})
			}
			if err := cfg.Commits.Confirm(args.ChangeID); err != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
			}
			return roothelper.OKResponse(map[string]any{"confirmed": args.ChangeID})
		},
	})

	srv.Register(roothelper.OpSpec{
		Name:  OpManagerRevert,
		Level: roothelper.LevelAdmin,
		Handler: func(ctx context.Context, req roothelper.Request) roothelper.Response {
			var args RevertArgs
			if err := json.Unmarshal(req.Args, &args); err != nil || args.ChangeID == "" {
				return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, "change_id is required")
			}
			if args.Op != "" {
				if req.ID == "" {
					return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, "manager id is required")
				}
				if cfg.Applier == nil {
					return roothelper.ErrorResponse(roothelper.CodeOperationFailed, "manager applier not configured")
				}
				if _, ok := cfg.Applier.Level(args.Op); !ok {
					return roothelper.ErrorResponse(roothelper.CodeUnknownOperation, fmt.Sprintf("unknown manager op %q", args.Op))
				}
				_, err := cfg.Applier.Apply(ctx, req.ID, args.Op, args.Params)
				if cfg.Store != nil {
					_ = cfg.Store.Delete(req.ID, args.ChangeID)
				}
				if err != nil {
					cfg.Log.Error("the revert of a change failed: the change is still in place", "manager", req.ID, "change_id", args.ChangeID, "err", err)
					return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
				}
				return roothelper.OKResponse(map[string]any{"reverted": args.ChangeID})
			}
			if err := cfg.Commits.RevertNow(ctx, args.ChangeID); err != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
			}
			return roothelper.OKResponse(map[string]any{"reverted": args.ChangeID})
		},
	})
}
