package apt

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

// HelperArgs are the fixed arguments for the apt operations on roothelper.Server (#1007).
type HelperArgs struct {
	Role        string   `json:"role,omitempty"` // "" or "hub" | "agent"
	Packages    []string `json:"packages,omitempty"`
	RequestedBy string   `json:"requested_by,omitempty"`
}

// HelperConfig configures the apt operations registered on roothelper.Server.
// All directories come from the root-owned helper config (ARCH-4).
type HelperConfig struct {
	HubDataDir        string
	AgentDataDir      string
	Run               Runner
	PrivilegedAllowed func(role string) bool
	SyncApply         bool
	wg                *sync.WaitGroup
}

func (c *HelperConfig) defaults() {
	if c.HubDataDir == "" {
		c.HubDataDir = "/var/lib/regulus"
	}
	if c.AgentDataDir == "" {
		c.AgentDataDir = "/var/lib/regulus-agent"
	}
	if c.wg == nil {
		c.wg = &sync.WaitGroup{}
	}
}

func (c *HelperConfig) dataDir(role string) string {
	if role == "agent" {
		return c.AgentDataDir
	}
	return c.HubDataDir
}

// RegisterHelperOps registers apt.update, apt.upgrade, apt.upgrade_security,
// and apt.upgrade_selected on srv (#1007).
func RegisterHelperOps(srv *roothelper.Server, cfg HelperConfig) {
	cfg.defaults()
	var mu sync.Mutex
	busy := map[string]bool{}
	for _, op := range []string{OpUpdate, OpUpgrade, OpUpgradeSecurity, OpUpgradeSelected} {
		opName := op
		srv.Register(roothelper.OpSpec{
			Name:  opName,
			Level: roothelper.LevelAdmin,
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
				var pkgs []string
				if opName == OpUpgradeSelected {
					if len(args.Packages) == 0 || len(args.Packages) > MaxSelected {
						return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, fmt.Sprintf("choose between 1 and %d packages", MaxSelected))
					}
					for _, p := range args.Packages {
						if !ValidName(p) || Protected(p) {
							return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, fmt.Sprintf("package %q is not allowed", p))
						}
					}
					pkgs = append([]string(nil), args.Packages...)
				}
				id := req.ID
				if id == "" {
					id = NewID()
				}
				dir := Dir(cfg.dataDir(args.Role))
				if err := os.MkdirAll(dir, 0o700); err != nil {
					return roothelper.ErrorResponse(roothelper.CodeOperationFailed, fmt.Sprintf("apt dir: %v", err))
				}

				mu.Lock()
				if busy[dir] {
					mu.Unlock()
					return roothelper.ErrorResponse(roothelper.CodeBusy, "an apt operation is already running on this node")
				}
				// The helper is not restarted while apt runs (an update
				// restarts it at its end).
				release, ok := srv.Hold()
				if !ok {
					mu.Unlock()
					return roothelper.ErrorResponse(roothelper.CodeBusy, "the root helper is about to restart after an update")
				}
				busy[dir] = true
				mu.Unlock()

				h := Helper{Dir: dir, Run: cfg.Run}
				aptReq := Request{
					ID:          id,
					Op:          opName,
					RequestedBy: args.RequestedBy,
					RequestedAt: time.Now().UTC(),
					Packages:    pkgs,
				}
				run := func(runCtx context.Context) (Result, error) {
					defer func() {
						mu.Lock()
						delete(busy, dir)
						mu.Unlock()
						release()
					}()
					return h.RunRequest(runCtx, aptReq)
				}

				if cfg.SyncApply {
					res, err := run(ctx)
					if err != nil {
						return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
					}
					return roothelper.OKResponse(res)
				}

				cfg.wg.Add(1)
				go func() {
					defer cfg.wg.Done()
					bgCtx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
					defer cancel()
					_, _ = run(bgCtx)
				}()
				return roothelper.OKResponse(map[string]string{
					"id":      id,
					"op":      opName,
					"outcome": OutcomeRunning,
				})
			},
		})
	}
}
