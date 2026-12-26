package noderole

import (
	"context"
	"os"
	"path/filepath"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

// OpInstallHubComponents is the named root-helper operation that prepares
// hub directories and state on a promoted node (#105, ARCH-3, ARCH-4).
// It takes no package name or path from the caller.
const OpInstallHubComponents = "hub.install_components"

// HelperConfig configures the hub-component installation helper operation.
type HelperConfig struct {
	HubDataDir string
}

// RegisterHelperOps registers the closed hub-component operation on srv.
func RegisterHelperOps(srv *roothelper.Server, cfg HelperConfig) {
	if srv == nil {
		return
	}
	srv.Register(roothelper.OpSpec{
		Name:  OpInstallHubComponents,
		Level: roothelper.LevelAdmin,
		Handler: func(ctx context.Context, _ roothelper.Request) roothelper.Response {
			if cfg.HubDataDir == "" {
				return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, "hub data directory is not configured")
			}
			for _, dir := range []string{
				cfg.HubDataDir,
				filepath.Join(cfg.HubDataDir, "pki"),
				filepath.Join(cfg.HubDataDir, "backups"),
			} {
				if err := os.MkdirAll(dir, 0o750); err != nil {
					return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
				}
			}
			return roothelper.OKResponse(map[string]any{
				"installed": true,
				"data_dir":  cfg.HubDataDir,
			})
		},
	})
}
