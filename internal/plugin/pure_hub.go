package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

// OpPluginSetMemoryLimit is the closed root helper operation that enforces a
// cgroup memory ceiling on a plugin running on a pure hub (#1076, ARCH-3, ARCH-4).
const OpPluginSetMemoryLimit = "plugin.set-memory-limit"

var pureHubPluginIDRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,39}$`)

// SetMemoryLimitArgs are the fixed arguments for plugin.set-memory-limit.
type SetMemoryLimitArgs struct {
	MemoryLimit string `json:"memory_limit"`
}

// PureHubHelperConfig configures plugin.set-memory-limit on roothelper.Server.
type PureHubHelperConfig struct {
	PluginsDir string
	SystemdDir string
	Run        func(ctx context.Context, name string, args ...string) error
}

func (c *PureHubHelperConfig) defaults() {
	if c.PluginsDir == "" {
		c.PluginsDir = "/usr/local/lib/regulus/plugins"
	}
	if c.SystemdDir == "" {
		c.SystemdDir = "/etc/systemd/system"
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

// RegisterPureHubOps registers plugin.set-memory-limit on srv (#1076).
func RegisterPureHubOps(srv *roothelper.Server, cfg PureHubHelperConfig) {
	cfg.defaults()

	srv.Register(roothelper.OpSpec{
		Name:  OpPluginSetMemoryLimit,
		Level: roothelper.LevelAdmin,
		Handler: func(ctx context.Context, req roothelper.Request) roothelper.Response {
			id := req.ID
			if !pureHubPluginIDRE.MatchString(id) {
				return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, fmt.Sprintf("invalid plugin id %q", id))
			}
			var args SetMemoryLimitArgs
			if len(req.Args) > 0 {
				if err := json.Unmarshal(req.Args, &args); err != nil {
					return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, fmt.Sprintf("invalid args: %v", err))
				}
			}
			if !ValidMemoryLimit(args.MemoryLimit) {
				return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, fmt.Sprintf("invalid memory_limit %q", args.MemoryLimit))
			}

			// ARCH-4: re-check the installed plugin manifest in PluginsDir.
			found, _, err := Discover(cfg.PluginsDir)
			if err != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
			}
			var installed *Found
			for i := range found {
				if found[i].Manifest.ID == id {
					installed = &found[i]
					break
				}
			}
			if installed == nil {
				return roothelper.ErrorResponse(roothelper.CodeRefused, fmt.Sprintf("plugin %q is not installed", id), id)
			}
			if !installed.Manifest.PureHubAllowed {
				return roothelper.ErrorResponse(roothelper.CodeRefused, fmt.Sprintf("plugin %q does not declare pure_hub_allowed", id), id)
			}

			dropInDir := filepath.Join(cfg.SystemdDir, fmt.Sprintf("regulus-plugin@%s.service.d", id))
			if err := os.MkdirAll(dropInDir, 0o755); err != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, fmt.Sprintf("mkdir drop-in: %v", err))
			}
			content := fmt.Sprintf("[Service]\nMemoryMax=%s\n", args.MemoryLimit)
			if err := os.WriteFile(filepath.Join(dropInDir, "limits.conf"), []byte(content), 0o644); err != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, fmt.Sprintf("write limits drop-in: %v", err))
			}
			if err := cfg.Run(ctx, "systemctl", "daemon-reload"); err != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, fmt.Sprintf("daemon-reload: %v", err))
			}
			unit := fmt.Sprintf("regulus-plugin@%s.service", id)
			if err := cfg.Run(ctx, "systemctl", "set-property", unit, "MemoryMax="+args.MemoryLimit); err != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, fmt.Sprintf("set-property: %v", err))
			}
			return roothelper.OKResponse(map[string]string{
				"plugin":       id,
				"unit":         unit,
				"memory_limit": args.MemoryLimit,
			})
		},
	})
}
