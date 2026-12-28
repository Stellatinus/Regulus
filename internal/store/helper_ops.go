package store

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"time"

	"github.com/CodexCircle/Regulus/internal/plugin"
	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/update"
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
	// DeleteData is plugin.remove's choice: delete the plugin's data too.
	DeleteData bool `json:"delete_data,omitempty"`
}

// HelperSettings is what the hub of this machine is configured with, as far as
// a plugin operation needs it. It is read from root-owned files, never from a
// request (ARCH-4).
type HelperSettings struct {
	DataDir    string
	PluginsDir string
	// Sources are the custom plugin sources of the configuration.
	Sources []Source
}

// HelperConfig wires the plugin.* operations on the unified root helper.
type HelperConfig struct {
	// Settings reads the hub's configuration. It is called for every request, so
	// a change of the configuration needs no restart of the helper.
	Settings func() (HelperSettings, error)
	// StateDir belongs to root; it holds the lock shared with the other helpers.
	StateDir string
	// Version is this Regulus' release.
	Version  string
	Verifier Verifier
	Log      *slog.Logger
	// OwnerUID is the user that must own the plugins directory: 0, except in
	// tests.
	OwnerUID int
	// RecordsDir, GrantsDir, SysusersDir, PluginStateBaseDir and UserManager
	// give each plugin its own user and install record (#1126). Empty: none.
	RecordsDir         string
	GrantsDir          string
	SysusersDir        string
	PluginStateBaseDir string
	UserManager        plugin.UserManager
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// HelperTimeout is the maximum duration of a plugin lifecycle operation on
// the unified root helper (#1301). Both the helper and the hub's client use it.
const (
	helperLockWait = 90 * time.Second
	HelperTimeout  = 10 * time.Minute
	helperTimeout  = HelperTimeout
)

// refusals are the Result codes that mean the helper will not do it, as opposed
// to having failed.
var refusals = map[string]bool{
	CodeNotVerified: true, CodeChecksum: true, CodeUnknownSource: true, CodeIncompatible: true,
	CodeUnsafePackage: true, CodeBadManifest: true, CodeTestOnly: true, CodeSourceMismatch: true,
	CodeHandInstalled: true,
}

// RegisterHelperOps registers plugin.install, plugin.remove, plugin.repair,
// and plugin.rollback on the unified root helper srv (#466, ARCH-3).
func RegisterHelperOps(srv *roothelper.Server, cfg HelperConfig) {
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
			settings, err := cfg.Settings()
			if err != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, fmt.Sprintf("the hub's configuration cannot be read: %v", err), CodeInternal)
			}
			if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, fmt.Sprintf("state dir: %v", err), CodeInternal)
			}
			// The same lock as plugin-apply and the update of the core: one
			// change of this machine at a time, whoever asked.
			lctx, stopWaiting := context.WithTimeout(ctx, helperLockWait)
			defer stopWaiting()
			unlock, err := update.LockState(lctx, cfg.StateDir)
			if err != nil {
				return roothelper.ErrorResponse(roothelper.CodeBusy, err.Error(), CodeInternal)
			}
			defer unlock()

			// One Applier per request: it keeps the request it is handling.
			a := &Applier{
				DataDir:    settings.DataDir,
				StateDir:   cfg.StateDir,
				PluginsDir: settings.PluginsDir,
				Sources:    settings.Sources,
				Verifier:   cfg.Verifier,
				Version:    cfg.Version,
				Machine:    Machine{OS: runtime.GOOS, Arch: runtime.GOARCH},
				Log:        cfg.Log,
				OwnerUID:   cfg.OwnerUID,
				Now:        cfg.Now,

				RecordsDir:         cfg.RecordsDir,
				GrantsDir:          cfg.GrantsDir,
				SysusersDir:        cfg.SysusersDir,
				PluginStateBaseDir: cfg.PluginStateBaseDir,
				UserManager:        cfg.UserManager,
			}
			rctx, cancel := context.WithTimeout(ctx, helperTimeout)
			defer cancel()
			res, err := a.Execute(rctx, Request{
				ID:        args.RequestID,
				Action:    action,
				Plugin:    req.ID,
				Version:   args.Version,
				Source:    args.Source,
				Reinstall: args.Reinstall,

				DeleteData: args.DeleteData,
			})
			if err != nil {
				code := roothelper.CodeOperationFailed
				if refusals[res.Code] {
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
