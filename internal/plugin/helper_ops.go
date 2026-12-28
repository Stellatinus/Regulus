package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

// Named root helper operations for plugin lifecycle (#1125, #1127, #1130).
const (
	OpPluginStart         = "plugin.start"
	OpPluginStop          = "plugin.stop"
	OpPluginRestart       = "plugin.restart"
	OpPluginApproveGrants = "plugin.grants.approve"
)

// HelperConfig configures the plugin lifecycle operations on roothelper.Server.
// All paths, manifests, and approved grants are read from root-owned storage,
// never from a caller's request (ARCH-4).
type HelperConfig struct {
	PluginsDir  string
	RunDir      string
	SystemdDir  string
	GrantsDir   string
	RecordsDir  string
	HubGroup    string
	CoreVersion string
	// Approved returns the administrator-approved grants for plugin id.
	// Nil defaults to strict isolation (no network, no extra folders, unit defaults).
	Approved func(id string) ApprovedGrants
	// Run executes systemctl; nil uses exec.CommandContext.
	Run func(ctx context.Context, name string, args ...string) error
}

func (c *HelperConfig) defaults() {
	if c.PluginsDir == "" {
		c.PluginsDir = "/usr/local/lib/regulus/plugins"
	}
	if c.RunDir == "" {
		c.RunDir = "/run/regulus/plugins"
	}
	if c.SystemdDir == "" {
		c.SystemdDir = "/etc/systemd/system"
	}
	if c.GrantsDir == "" {
		c.GrantsDir = "/var/lib/regulus/plugin-grants"
	}
	if c.RecordsDir == "" {
		c.RecordsDir = "/var/lib/regulus/plugin-records"
	}
	if c.HubGroup == "" {
		c.HubGroup = "regulus"
	}
	if c.Run == nil {
		c.Run = func(ctx context.Context, name string, args ...string) error {
			out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
			if err != nil {
				return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
			}
			return nil
		}
	}
}

func (c *HelperConfig) resolveInstalled(id string) (Found, *Program, error) {
	if !ValidID(id) {
		return Found{}, nil, fmt.Errorf("invalid plugin id %q", id)
	}
	found, problems, err := Discover(c.PluginsDir)
	if err != nil {
		return Found{}, nil, err
	}
	for _, p := range problems {
		if filepath.Base(p.Dir) == id {
			return Found{}, nil, fmt.Errorf("plugin %q is invalid: %v", id, p.Err)
		}
	}
	for _, f := range found {
		if f.Manifest.ID == id {
			prog := f.Manifest.Components.Hub
			if prog == nil {
				return Found{}, nil, fmt.Errorf("plugin %q has no hub program", id)
			}
			return f, prog, nil
		}
	}
	return Found{}, nil, fmt.Errorf("plugin %q is not installed", id)
}

type approveGrantsArgs struct {
	Actor  string   `json:"actor,omitempty"`
	Grants []string `json:"grants,omitempty"`
}

// RegisterHelperOps registers plugin.start, plugin.stop, plugin.restart, and
// plugin.grants.approve on srv.
func RegisterHelperOps(srv *roothelper.Server, cfg HelperConfig) {
	cfg.defaults()

	handle := func(action string) roothelper.HandlerFunc {
		return func(ctx context.Context, req roothelper.Request) roothelper.Response {
			id := req.ID
			if !ValidID(id) {
				return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, fmt.Sprintf("invalid plugin id %q", id))
			}
			unit := fmt.Sprintf("regulus-plugin@%s.service", id)
			sockUnit := fmt.Sprintf("regulus-plugin@%s.socket", id)

			if action == "start" || action == "restart" {
				f, prog, err := cfg.resolveInstalled(id)
				if err != nil {
					return roothelper.ErrorResponse(roothelper.CodeRefused, err.Error(), id)
				}
				exe, err := resolveCommand(f.Dir, prog.Command)
				if err != nil {
					return roothelper.ErrorResponse(roothelper.CodeRefused, err.Error(), id)
				}
				execStart := append([]string{exe}, prog.Args...)
				var grants ApprovedGrants
				if cfg.Approved != nil {
					grants = cfg.Approved(id)
				}
				if len(f.Manifest.FolderGrants) > 0 || f.Manifest.Limits != nil || f.Manifest.MemoryLimit != "" {
					var recPtr *ApprovedGrantsRecord
					if r, rerr := ReadApprovedGrants(cfg.GrantsDir, id); rerr == nil {
						recPtr = &r
					} else if !errors.Is(rerr, os.ErrNotExist) {
						return roothelper.ErrorResponse(roothelper.CodeOperationFailed, fmt.Sprintf("read approved grants: %v", rerr), id)
					}
					eff, gerr := EffectiveApprovedGrants(f.Manifest, recPtr, grants.Network)
					if gerr != nil {
						return roothelper.ErrorResponse(roothelper.CodeRefused, gerr.Error(), id)
					}
					// Preserve any explicit ReadOnlyPaths/ReadWritePaths from cfg.Approved when no folder_grants are in manifest.
					if len(f.Manifest.FolderGrants) == 0 {
						eff.ReadOnlyPaths = grants.ReadOnlyPaths
						eff.ReadWritePaths = grants.ReadWritePaths
					}
					grants = eff
				}
				sock := filepath.Join(cfg.RunDir, id+".sock")
				dropIn, err := BuildDropIn(id, execStart, sock, cfg.CoreVersion, grants)
				if err != nil {
					return roothelper.ErrorResponse(roothelper.CodeRefused, err.Error(), id)
				}
				if err := WriteDropIn(cfg.SystemdDir, id, dropIn); err != nil {
					return roothelper.ErrorResponse(roothelper.CodeOperationFailed, fmt.Sprintf("write drop-in: %v", err))
				}
				sockUnitContent, err := BuildSocketUnit(id, sock, cfg.HubGroup)
				if err != nil {
					return roothelper.ErrorResponse(roothelper.CodeRefused, err.Error(), id)
				}
				if err := WriteSocketUnit(cfg.SystemdDir, id, sockUnitContent); err != nil {
					return roothelper.ErrorResponse(roothelper.CodeOperationFailed, fmt.Sprintf("write socket unit: %v", err))
				}
				if cfg.RecordsDir != "" {
					if rec, rerr := ReadInstallRecord(cfg.RecordsDir, id); rerr == nil {
						rec.DropInFile = filepath.Join(cfg.SystemdDir, fmt.Sprintf("regulus-plugin@%s.service.d", id), "override.conf")
						rec.SocketUnit = filepath.Join(cfg.SystemdDir, sockUnit)
						_ = WriteInstallRecord(cfg.RecordsDir, rec)
					}
				}
				if err := cfg.Run(ctx, "systemctl", "daemon-reload"); err != nil {
					return roothelper.ErrorResponse(roothelper.CodeOperationFailed, fmt.Sprintf("daemon-reload: %v", err))
				}
				if err := cfg.Run(ctx, "systemctl", "start", sockUnit); err != nil {
					return roothelper.ErrorResponse(roothelper.CodeOperationFailed, fmt.Sprintf("start socket: %v", err), id)
				}
			}

			if err := cfg.Run(ctx, "systemctl", action, unit); err != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error(), id)
			}
			if action == "stop" {
				_ = cfg.Run(ctx, "systemctl", "stop", sockUnit)
			}
			return roothelper.OKResponse(map[string]string{
				"plugin": id,
				"unit":   unit,
				"action": action,
			})
		}
	}

	srv.Register(roothelper.OpSpec{
		Name:    OpPluginStart,
		Level:   roothelper.LevelOperate,
		Handler: handle("start"),
	})
	srv.Register(roothelper.OpSpec{
		Name:    OpPluginStop,
		Level:   roothelper.LevelOperate,
		Handler: handle("stop"),
	})
	srv.Register(roothelper.OpSpec{
		Name:    OpPluginRestart,
		Level:   roothelper.LevelOperate,
		Handler: handle("restart"),
	})
	srv.Register(roothelper.OpSpec{
		Name:  OpPluginApproveGrants,
		Level: roothelper.LevelAdmin,
		Handler: func(ctx context.Context, req roothelper.Request) roothelper.Response {
			id := req.ID
			if !ValidID(id) {
				return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, fmt.Sprintf("invalid plugin id %q", id))
			}
			var args approveGrantsArgs
			if len(req.Args) > 0 {
				if err := json.Unmarshal(req.Args, &args); err != nil {
					return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, fmt.Sprintf("invalid args: %v", err))
				}
			}
			f, _, err := cfg.resolveInstalled(id)
			if err != nil {
				return roothelper.ErrorResponse(roothelper.CodeRefused, err.Error(), id)
			}
			rec, err := ApproveGrantsFromManifest(cfg.GrantsDir, f.Manifest, args.Actor, args.Grants)
			if err != nil {
				return roothelper.ErrorResponse(roothelper.CodeRefused, err.Error(), id)
			}
			return roothelper.OKResponse(rec)
		},
	})
}
