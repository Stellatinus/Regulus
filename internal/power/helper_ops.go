package power

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

// HelperArgs are the fixed arguments for system.reboot and system.poweroff (#1008).
type HelperArgs struct {
	Role        string `json:"role,omitempty"` // "" or "hub" | "agent"
	RequestedBy string `json:"requested_by,omitempty"`
}

// HelperConfig configures the power operations registered on roothelper.Server.
type HelperConfig struct {
	HubDataDir        string
	AgentDataDir      string
	Run               Runner
	PrivilegedAllowed func(role string) bool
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

// RegisterHelperOps registers system.reboot and system.poweroff on srv (#1008).
func RegisterHelperOps(srv *roothelper.Server, cfg HelperConfig) {
	cfg.defaults()
	for _, op := range []string{OpReboot, OpPoweroff} {
		opName := op
		srv.Register(roothelper.OpSpec{
			Name:  opName,
			Level: roothelper.LevelDestructive,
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
				if cfg.PrivilegedAllowed != nil && !cfg.PrivilegedAllowed(args.Role) {
					return roothelper.ErrorResponse(roothelper.CodeRefused, "privileged-actions is not enabled on this node (SEC-2)")
				}
				id := req.ID
				if id == "" {
					id = NewID()
				}
				dir := Dir(cfg.dataDir(args.Role))
				if err := os.MkdirAll(dir, 0o700); err != nil {
					return roothelper.ErrorResponse(roothelper.CodeOperationFailed, fmt.Sprintf("power dir: %v", err))
				}
				res, err := (Helper{Dir: dir, Run: cfg.Run}).RunRequest(ctx, Request{
					ID:          id,
					Op:          opName,
					RequestedBy: args.RequestedBy,
					RequestedAt: time.Now().UTC(),
				})
				if err != nil {
					return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
				}
				return roothelper.OKResponse(res)
			},
		})
	}
}
