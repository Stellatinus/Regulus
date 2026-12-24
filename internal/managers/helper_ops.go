package managers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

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

// Applier executes a named operation for a manager and optionally provides a
// revert closure for LevelCommitConfirmed operations.
type Applier interface {
	Level(op string) (GuardLevel, bool)
	Apply(ctx context.Context, managerID, op string, params json.RawMessage) (revertFn func(context.Context) error, err error)
}

// HelperConfig wires manager detection, backend confirmation, operation
// execution, and commit-confirmed revert into roothelper.Server.
type HelperConfig struct {
	Registry *Registry
	Applier  Applier
	Commits  *CommitConfirmed
}

// RegisterHelperOps registers the closed manager.* operations on srv (#409).
func RegisterHelperOps(srv *roothelper.Server, cfg HelperConfig) {
	if cfg.Registry == nil {
		cfg.Registry = NewRegistry()
	}
	if cfg.Commits == nil {
		cfg.Commits = NewCommitConfirmed(DefaultRevertTimeout)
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
			if lvl == LevelCommitConfirmed {
				if args.ChangeID == "" {
					return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, "change_id is required for commit-confirmed operations")
				}
				var revertFn func(context.Context) error
				err := cfg.Commits.Begin(ctx, args.ChangeID, func(cctx context.Context) error {
					var aerr error
					revertFn, aerr = cfg.Applier.Apply(cctx, req.ID, args.Op, args.Params)
					return aerr
				}, func(rctx context.Context) error {
					if revertFn != nil {
						return revertFn(rctx)
					}
					return nil
				})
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
			var args ConfirmChangeArgs
			if err := json.Unmarshal(req.Args, &args); err != nil || args.ChangeID == "" {
				return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, "change_id is required")
			}
			if err := cfg.Commits.RevertNow(ctx, args.ChangeID); err != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
			}
			return roothelper.OKResponse(map[string]any{"reverted": args.ChangeID})
		},
	})
}
