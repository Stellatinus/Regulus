package smart

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

// HelperArgs are the fixed arguments for disk.smart_read (#1012).
type HelperArgs struct {
	Role string `json:"role,omitempty"` // "" or "hub" | "agent"
}

// HelperConfig configures the disk.smart_read operation on roothelper.Server.
type HelperConfig struct {
	HubDataDir   string
	AgentDataDir string
	SysBlock     string
	Smartctl     string
	Run          Runner
	Allowed      func(role string) bool
}

func (c *HelperConfig) defaults() {
	if c.HubDataDir == "" {
		c.HubDataDir = "/var/lib/regulus"
	}
	if c.AgentDataDir == "" {
		c.AgentDataDir = "/var/lib/regulus-agent"
	}
}

func (c *HelperConfig) dataDir(role string) string {
	if role == "agent" {
		return c.AgentDataDir
	}
	return c.HubDataDir
}

// RegisterHelperOps registers disk.smart_read (level 0, read-only) on srv (#1012).
func RegisterHelperOps(srv *roothelper.Server, cfg HelperConfig) {
	cfg.defaults()
	srv.Register(roothelper.OpSpec{
		Name:  OpDiskSmartRead,
		Level: roothelper.LevelRead,
		Handler: func(ctx context.Context, req roothelper.Request) roothelper.Response {
			var args HelperArgs
			if len(req.Args) > 0 {
				if err := json.Unmarshal(req.Args, &args); err != nil {
					return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, fmt.Sprintf("invalid args: %v", err))
				}
			}
			if args.Role != "" && args.Role != "hub" && args.Role != "agent" {
				return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, fmt.Sprintf("invalid role %q", args.Role))
			}
			if cfg.Allowed != nil && !cfg.Allowed(args.Role) {
				return roothelper.ErrorResponse(roothelper.CodeRefused, "disk health reading is not enabled on this node (SEC-2)")
			}
			id := req.ID
			if id == "" {
				id = NewID()
			}
			dir := Dir(cfg.dataDir(args.Role))
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, fmt.Sprintf("smart dir: %v", err))
			}
			res, err := (Helper{
				Dir:      dir,
				SysBlock: cfg.SysBlock,
				Smartctl: cfg.Smartctl,
				Run:      cfg.Run,
			}).RunRequest(ctx, Request{
				ID:          id,
				Op:          OpDiskSmartRead,
				RequestedAt: time.Now().UTC(),
			})
			// A result with a code (smartctl is missing) goes to the agent as it
			// is, as the result file does, so it reports the same state.
			if err != nil && res.Code == "" {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
			}
			return roothelper.OKResponse(res)
		},
	})
}
