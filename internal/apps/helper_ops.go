package apps

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/update"
)

// AppHelperArgs are the fixed arguments for the apps root helper operations (#1009).
type AppHelperArgs struct {
	Role        string `json:"role,omitempty"` // "" or "hub" | "agent"
	Custom      bool   `json:"custom,omitempty"`
	Source      string `json:"source,omitempty"`
	Version     string `json:"version,omitempty"`
	Manifest    string `json:"manifest,omitempty"`
	DeleteData  bool   `json:"delete_data,omitempty"`
	RequestedBy string `json:"requested_by,omitempty"`
}

// HelperConfig configures the apps operations registered on roothelper.Server.
// Directories and policy checks come from the root-owned helper config, never
// from a caller's request (ARCH-4).
type HelperConfig struct {
	HubDataDir       string
	AgentDataDir     string
	AppsDir          string
	StateDir         string
	Run              Runner
	VerifyStore      func(ctx context.Context, source, id, version string) (manifest, code string, err error)
	WorkloadsAllowed func(role string) bool
	PureHub          func() bool
}

func (c *HelperConfig) defaults() {
	if c.HubDataDir == "" {
		c.HubDataDir = "/var/lib/regulus"
	}
	if c.AgentDataDir == "" {
		c.AgentDataDir = "/var/lib/regulus-agent"
	}
	if c.AppsDir == "" {
		c.AppsDir = DefaultAppsDir
	}
	if c.StateDir == "" {
		c.StateDir = "/var/lib/regulus-update"
	}
}

func (c *HelperConfig) newHelper(role string) Helper {
	dataDir := c.HubDataDir
	if role == "agent" {
		dataDir = c.AgentDataDir
	}
	var allowed func() bool
	if c.WorkloadsAllowed != nil {
		allowed = func() bool { return c.WorkloadsAllowed(role) }
	}
	return Helper{
		Dir:              Dir(dataDir),
		AppsDir:          c.AppsDir,
		Run:              c.Run,
		VerifyStore:      c.VerifyStore,
		WorkloadsAllowed: allowed,
		PureHub:          c.PureHub,
	}
}

// RegisterHelperOps registers runtime.install, apps.refresh, and app.*
// operations on srv (#1009).
func RegisterHelperOps(srv *roothelper.Server, cfg HelperConfig) {
	cfg.defaults()

	ops := []struct {
		name  string
		level roothelper.Level
	}{
		{OpRuntimeInstall, roothelper.LevelAdmin},
		{OpRefresh, roothelper.LevelRead},
		{OpInstall, roothelper.LevelAdmin},
		{OpUpdate, roothelper.LevelAdmin},
		{OpStart, roothelper.LevelOperate},
		{OpStop, roothelper.LevelOperate},
		{OpRestart, roothelper.LevelOperate},
		{OpRollback, roothelper.LevelAdmin},
		{OpRemove, roothelper.LevelDestructive},
	}

	for _, op := range ops {
		opName := op.name
		srv.Register(roothelper.OpSpec{
			Name:  opName,
			Level: op.level,
			Handler: func(ctx context.Context, req roothelper.Request) roothelper.Response {
				var args AppHelperArgs
				if len(req.Args) > 0 {
					if err := json.Unmarshal(req.Args, &args); err != nil {
						return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, fmt.Sprintf("invalid args: %v", err))
					}
				}
				if args.Role != "" && args.Role != "hub" && args.Role != "agent" {
					return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, fmt.Sprintf("invalid role %q", args.Role))
				}
				if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
					return roothelper.ErrorResponse(roothelper.CodeOperationFailed, fmt.Sprintf("state dir: %v", err))
				}
				unlock, err := update.LockState(ctx, cfg.StateDir)
				if err != nil {
					return roothelper.ErrorResponse(roothelper.CodeBusy, err.Error())
				}
				defer unlock()

				h := cfg.newHelper(args.Role)
				_ = os.MkdirAll(h.Dir, 0o750)
				appReq := Request{
					ID:          NewID(),
					Op:          opName,
					App:         req.ID,
					Manifest:    args.Manifest,
					Custom:      args.Custom,
					Source:      args.Source,
					Version:     args.Version,
					DeleteData:  args.DeleteData,
					RequestedBy: args.RequestedBy,
				}
				res, rerr := h.ApplyRequest(ctx, appReq)
				if rerr != nil {
					code := roothelper.CodeOperationFailed
					if res.Code == CodePureHubRefused || res.Code == CodeWorkloadsOptInRequired {
						code = roothelper.CodeRefused
					}
					resp := roothelper.ErrorResponse(code, rerr.Error())
					if raw, merr := json.Marshal(res); merr == nil {
						resp.Data = raw
					}
					return resp
				}
				return roothelper.OKResponse(res)
			},
		})
	}
}
