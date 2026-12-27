package update

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

// Named root helper operations for updates and host repair (#1013).
const (
	OpUpdateApply      = "update.apply"
	OpUpdateRecover    = "update.recover"
	OpUpdateHostRepair = "update.host-repair"
)

// UpdateHelperArgs are the fixed arguments for update.apply.
type UpdateHelperArgs struct {
	Role        string `json:"role,omitempty"` // "" or "hub" | "agent"
	RequestedBy string `json:"requested_by,omitempty"`
}

// HostRepairHelperArgs are the fixed arguments for update.host-repair.
type HostRepairHelperArgs struct {
	Role        string   `json:"role,omitempty"`
	Items       []string `json:"items"`
	RequestedBy string   `json:"requested_by,omitempty"`
}

// HelperConfig configures the update operations registered on roothelper.Server.
// All paths and service unit names come from the root-owned helper config,
// never from a caller's request (ARCH-4).
type HelperConfig struct {
	HubDataDir    string
	AgentDataDir  string
	StateDir      string
	Binary        string
	PolicyFile    string
	Policy        *Policy
	HubUnit       string
	AgentUnit     string
	HelperUnit    string
	Verifier      Verifier
	Run           Runner
	Probe         func(ctx context.Context, deadline time.Time) (string, error)
	PostSync      func(ctx context.Context) error
	RestartHelper func(ctx context.Context) error
	RepairHost    func(ctx context.Context, items []string) ([]string, error)
	// PrivilegedAllowed is the node-local opt-in (privileged_actions, SEC-2).
	PrivilegedAllowed func(role string) bool
	// SyncApply runs update.apply synchronously when true (used in tests).
	SyncApply bool
	// wg tracks background apply goroutines for clean shutdown/tests.
	wg *sync.WaitGroup
}

func (c *HelperConfig) defaults() {
	if c.HubDataDir == "" {
		c.HubDataDir = "/var/lib/regulus"
	}
	if c.AgentDataDir == "" {
		c.AgentDataDir = "/var/lib/regulus-agent"
	}
	if c.StateDir == "" {
		c.StateDir = "/var/lib/regulus-update"
	}
	if c.HubUnit == "" {
		c.HubUnit = "regulus.service"
	}
	if c.AgentUnit == "" {
		c.AgentUnit = "regulus-agent.service"
	}
	if c.HelperUnit == "" {
		c.HelperUnit = "regulus-helper.service"
	}
	if c.PolicyFile == "" {
		c.PolicyFile = PolicyFile
	}
}

// runHostSync runs the new executable's host-sync. Its output and a failure go
// to the journal of the helper; a failure does not fail the update.
func (c *HelperConfig) runHostSync(ctx context.Context) {
	var err error
	switch {
	case c.PostSync != nil:
		err = c.PostSync(ctx)
	case c.Binary == "":
	case c.Run != nil:
		var out []byte
		out, err = c.Run(ctx, c.Binary, "host-sync")
		_, _ = os.Stdout.Write(out)
	default:
		cmd := exec.CommandContext(ctx, c.Binary, "host-sync")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		err = cmd.Run()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "regulus: host-sync after update: %v\n", err)
	}
}

// drainTimeout is longer than the longest operation the helper runs in the
// background (apt, 45 minutes).
const drainTimeout = 50 * time.Minute

// restartAfterDrain restarts the helper, so that it runs the new executable,
// once no operation is running in it: a restart would kill them.
func (c *HelperConfig) restartAfterDrain(srv *roothelper.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), drainTimeout)
	defer cancel()
	err := srv.Drain(ctx)
	if err == nil {
		err = c.restartHelper(ctx)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "regulus: the root helper was not restarted: %v\n", err)
	}
}

func (c *HelperConfig) restartHelper(ctx context.Context) error {
	if c.RestartHelper != nil {
		return c.RestartHelper(ctx)
	}
	if c.Run != nil {
		_, err := c.Run(ctx, "systemctl", "try-restart", "--no-block", c.HelperUnit)
		return err
	}
	return exec.CommandContext(ctx, "systemctl", "try-restart", "--no-block", c.HelperUnit).Run()
}

func (c *HelperConfig) newInstaller(role string) *Installer {
	isAgent := role == "agent"
	dataDir := c.HubDataDir
	unit := c.HubUnit
	if isAgent {
		dataDir = c.AgentDataDir
		unit = c.AgentUnit
	}
	var policy Policy
	var policyErr error
	if c.Policy != nil {
		policy = *c.Policy
	} else {
		policy, policyErr = LoadPolicy(c.PolicyFile, true)
	}
	verifier := c.Verifier
	if verifier == nil {
		verifier = &SigstoreVerifier{Trust: HelperTrust(c.StateDir, dataDir, nil)}
	}
	return &Installer{
		Policy:    policy,
		PolicyErr: policyErr,
		DataDir:   dataDir,
		StateDir:  c.StateDir,
		Binary:    c.Binary,
		Unit:      unit,
		Agent:     isAgent,
		Verifier:  verifier,
		Run:       c.Run,
		Probe:     c.Probe,
	}
}

// RegisterHelperOps registers update.apply, update.recover, and
// update.host-repair on srv.
func RegisterHelperOps(srv *roothelper.Server, cfg HelperConfig) {
	cfg.defaults()
	if cfg.wg == nil {
		cfg.wg = &sync.WaitGroup{}
	}

	srv.Register(roothelper.OpSpec{
		Name:  OpUpdateApply,
		Level: roothelper.LevelDestructive,
		Handler: func(ctx context.Context, req roothelper.Request) roothelper.Response {
			var args UpdateHelperArgs
			if len(req.Args) > 0 {
				if err := json.Unmarshal(req.Args, &args); err != nil {
					return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, fmt.Sprintf("invalid args: %v", err))
				}
			}
			if args.Role != "" && args.Role != "hub" && args.Role != "agent" {
				return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, fmt.Sprintf("invalid role %q", args.Role))
			}
			want, err := ParseVersion(req.ID)
			if err != nil {
				return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, fmt.Sprintf("invalid version %q: %v", req.ID, err))
			}
			if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, fmt.Sprintf("state dir: %v", err))
			}

			runApply := func(applyCtx context.Context) (ApplyResult, error) {
				unlock, err := LockState(applyCtx, cfg.StateDir)
				if err != nil {
					return ApplyResult{}, err
				}
				defer unlock()

				in := cfg.newInstaller(args.Role)
				_, _, _ = in.Recover(applyCtx)
				res, err := in.ApplyRequest(applyCtx, ApplyRequest{
					Version:     want.String(),
					RequestedBy: args.RequestedBy,
					RequestedAt: time.Now().UTC(),
				})
				if err == nil {
					cfg.runHostSync(applyCtx)
				}
				return res, err
			}
			release, ok := srv.Hold()
			if !ok {
				return roothelper.ErrorResponse(roothelper.CodeBusy, "the root helper is about to restart after an update")
			}
			// applied ends the hold and restarts the helper when the
			// executable was replaced.
			applied := func(res ApplyResult, err error) {
				release()
				if err == nil && res.Outcome == OutcomeApplied {
					cfg.restartAfterDrain(srv)
				}
			}

			if cfg.SyncApply {
				res, err := runApply(ctx)
				applied(res, err)
				if err != nil {
					return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
				}
				return roothelper.OKResponse(res)
			}

			cfg.wg.Add(1)
			go func() {
				defer cfg.wg.Done()
				bgCtx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
				defer cancel()
				applied(runApply(bgCtx))
			}()
			return roothelper.OKResponse(map[string]string{
				"outcome": OutcomeInstalling,
				"version": want.String(),
			})
		},
	})

	srv.Register(roothelper.OpSpec{
		Name:  OpUpdateRecover,
		Level: roothelper.LevelAdmin,
		Handler: func(ctx context.Context, req roothelper.Request) roothelper.Response {
			var args UpdateHelperArgs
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
			unlock, err := LockState(ctx, cfg.StateDir)
			if err != nil {
				return roothelper.ErrorResponse(roothelper.CodeBusy, err.Error())
			}
			defer unlock()

			in := cfg.newInstaller(args.Role)
			rres, did, rerr := in.Recover(ctx)
			if rerr != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, rerr.Error())
			}
			if cfg.RepairHost != nil {
				if _, didRepair := in.RunRepair(ctx, cfg.RepairHost); !didRepair {
					cfg.runHostSync(ctx)
				}
			} else {
				cfg.runHostSync(ctx)
			}
			if did {
				// Not waited for: the caller gets its answer first.
				go cfg.restartAfterDrain(srv)
			}
			return roothelper.OKResponse(map[string]any{
				"recovered": did,
				"result":    rres,
			})
		},
	})

	srv.Register(roothelper.OpSpec{
		Name:  OpUpdateHostRepair,
		Level: roothelper.LevelAdmin,
		Handler: func(ctx context.Context, req roothelper.Request) roothelper.Response {
			var args HostRepairHelperArgs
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
			if !validItems(args.Items) {
				return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, "the repair request names no items, or too many")
			}
			if cfg.RepairHost == nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, "host repair is not configured")
			}
			if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, fmt.Sprintf("state dir: %v", err))
			}
			unlock, err := LockState(ctx, cfg.StateDir)
			if err != nil {
				return roothelper.ErrorResponse(roothelper.CodeBusy, err.Error())
			}
			defer unlock()

			in := cfg.newInstaller(args.Role)
			dir := ApplyDir(in.DataDir)
			_ = os.MkdirAll(dir, 0o700)
			changes, rerr := cfg.RepairHost(ctx, args.Items)
			res := HostRepairResult{
				State:       RepairDone,
				Items:       args.Items,
				Changes:     changes,
				RequestedBy: args.RequestedBy,
				At:          time.Now().UTC(),
			}
			if rerr != nil {
				res.State = RepairFailed
				res.Error = rerr.Error()
				_ = writeJSON(filepath.Join(dir, hostRepairName), res, 0o644)
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, rerr.Error())
			}
			_ = writeJSON(filepath.Join(dir, hostRepairName), res, 0o644)
			return roothelper.OKResponse(res)
		},
	})
}
