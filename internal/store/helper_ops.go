package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/CodexCircle/Regulus/internal/plugin"
	"github.com/CodexCircle/Regulus/internal/roothelper"
)

// Named unified root helper operations for plugin package lifecycle (#466, ARCH-3, ARCH-4).
const (
	OpPluginInstall  = "plugin.install"
	OpPluginRemove   = "plugin.remove"
	OpPluginRepair   = "plugin.repair"
	OpPluginRollback = "plugin.rollback"
)

// HelperArgs are the structured arguments for plugin.* package operations.
// Requests name only a plugin id (in Request.ID), version, and source — never a
// path or command (ARCH-4).
type HelperArgs struct {
	RequestID string `json:"request_id,omitempty"`
	Version   string `json:"version,omitempty"`
	Source    string `json:"source,omitempty"`
	Reinstall bool   `json:"reinstall,omitempty"`
}

// RegisterHelperOps registers plugin.install, plugin.remove, plugin.repair,
// and plugin.rollback on the unified root helper srv (#466, ARCH-3).
func RegisterHelperOps(srv *roothelper.Server, a *Applier) {
	handle := func(action string) roothelper.HandlerFunc {
		return func(ctx context.Context, req roothelper.Request) roothelper.Response {
			if !plugin.ValidID(req.ID) {
				return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, fmt.Sprintf("invalid plugin id %q", req.ID))
			}
			var args HelperArgs
			if len(req.Args) > 0 {
				if err := json.Unmarshal(req.Args, &args); err != nil {
					return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, fmt.Sprintf("invalid args: %v", err))
				}
			}
			res, err := a.Execute(ctx, Request{
				ID:        args.RequestID,
				Action:    action,
				Plugin:    req.ID,
				Version:   args.Version,
				Source:    args.Source,
				Reinstall: args.Reinstall,
			})
			if err != nil {
				code := roothelper.CodeOperationFailed
				if res.Code == CodeNotVerified || res.Code == CodeChecksum || res.Code == CodeUnknownSource || res.Code == CodeIncompatible || res.Code == CodeUnsafePackage || res.Code == CodeBadManifest || res.Code == CodeTestOnly || res.Code == CodeSourceMismatch || res.Code == CodeHandInstalled {
					code = roothelper.CodeRefused
				}
				resp := roothelper.ErrorResponse(code, res.Message, res.Code)
				if raw, merr := json.Marshal(res); merr == nil {
					resp.Data = raw
				}
				return resp
			}
			return roothelper.OKResponse(res)
		}
	}

	srv.Register(roothelper.OpSpec{Name: OpPluginInstall, Level: roothelper.LevelAdmin, Handler: handle(ActionInstall)})
	srv.Register(roothelper.OpSpec{Name: OpPluginRemove, Level: roothelper.LevelDestructive, Handler: handle(ActionRemove)})
	srv.Register(roothelper.OpSpec{Name: OpPluginRepair, Level: roothelper.LevelAdmin, Handler: handle(ActionRepair)})
	srv.Register(roothelper.OpSpec{Name: OpPluginRollback, Level: roothelper.LevelAdmin, Handler: handle(ActionRollback)})
}
