package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/CodexCircle/Regulus/internal/apps"
	"github.com/CodexCircle/Regulus/internal/apt"
	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/gpu"
	"github.com/CodexCircle/Regulus/internal/inventory"
	"github.com/CodexCircle/Regulus/internal/managers"
	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/plugin"
	"github.com/CodexCircle/Regulus/internal/power"
	"github.com/CodexCircle/Regulus/internal/protection"
	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/smart"
	"github.com/CodexCircle/Regulus/internal/store"
	"github.com/CodexCircle/Regulus/internal/update"
)

// runRootHelper runs the unified Go root helper (#60), listening on a local
// Unix domain socket (systemd socket activation via LISTEN_FDS, or --socket)
// and verifying peer credentials with SO_PEERCRED before dispatching closed,
// levelled operations.
func runRootHelper(args []string) int {
	fs := flag.NewFlagSet("root-helper", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	sock := fs.String("socket", roothelper.DefaultSocketPath, "Unix domain socket path when not socket-activated by systemd")
	hubDataDir := fs.String("data-dir", "/var/lib/regulus", "the hub's data directory")
	agentDataDir := fs.String("agent-data-dir", "/var/lib/regulus-agent", "the agent's data directory")
	stateDir := fs.String("state-dir", "/var/lib/regulus-update", "root-owned state directory for update lock and rollback copy")
	pluginsDir := fs.String("plugins-dir", "/usr/local/lib/regulus/plugins", "root-owned plugins directory")
	appsDir := fs.String("apps-dir", apps.DefaultAppsDir, "root-owned apps directory")
	binary := fs.String("binary", "", "the executable to replace on update (default: this executable)")
	policyFile := fs.String("policy", update.PolicyFile, "local update policy file")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "regulus: root-helper runs as root (via regulus-helper.service)")
		return 1
	}
	bin := *binary
	if bin == "" {
		exe, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "regulus: %v\n", err)
			return 1
		}
		if bin, err = filepath.EvalSymlinks(exe); err != nil {
			fmt.Fprintf(os.Stderr, "regulus: %v\n", err)
			return 1
		}
	}

	srv := roothelper.NewServer(roothelper.Options{
		SocketPath: *sock,
	})
	update.RegisterHelperOps(srv, update.HelperConfig{
		HubDataDir:   *hubDataDir,
		AgentDataDir: *agentDataDir,
		StateDir:     *stateDir,
		Binary:       bin,
		PolicyFile:   *policyFile,
		RepairHost:   repairHost,
		PrivilegedAllowed: func(role string) bool {
			if role == "agent" {
				cfg, err := config.LoadAgent([]string{"-config", "/etc/regulus/agent.yaml"}, os.Getenv, io.Discard)
				return err == nil && cfg.PrivilegedActions
			}
			cfg, err := config.Load([]string{"-config", "/etc/regulus/config.yaml"}, os.Getenv, io.Discard)
			return err == nil && cfg.PrivilegedActions
		},
	})
	apt.RegisterHelperOps(srv, apt.HelperConfig{
		HubDataDir:   *hubDataDir,
		AgentDataDir: *agentDataDir,
		PrivilegedAllowed: func(role string) bool {
			if role == "agent" {
				cfg, err := config.LoadAgent([]string{"-config", "/etc/regulus/agent.yaml"}, os.Getenv, io.Discard)
				return err == nil && cfg.PrivilegedActions
			}
			cfg, err := config.Load([]string{"-config", "/etc/regulus/config.yaml"}, os.Getenv, io.Discard)
			return err == nil && cfg.PrivilegedActions
		},
	})
	power.RegisterHelperOps(srv, power.HelperConfig{
		HubDataDir:   *hubDataDir,
		AgentDataDir: *agentDataDir,
		PrivilegedAllowed: func(role string) bool {
			if role == "agent" {
				cfg, err := config.LoadAgent([]string{"-config", "/etc/regulus/agent.yaml"}, os.Getenv, io.Discard)
				return err == nil && cfg.PrivilegedActions
			}
			cfg, err := config.Load([]string{"-config", "/etc/regulus/config.yaml"}, os.Getenv, io.Discard)
			return err == nil && cfg.PrivilegedActions
		},
	})
	smart.RegisterHelperOps(srv, smart.HelperConfig{
		HubDataDir:   *hubDataDir,
		AgentDataDir: *agentDataDir,
		Allowed: func(role string) bool {
			if role == "agent" {
				cfg, err := config.LoadAgent([]string{"-config", "/etc/regulus/agent.yaml"}, os.Getenv, io.Discard)
				return err == nil && cfg.Smart
			}
			cfg, err := config.Load([]string{"-config", "/etc/regulus/config.yaml"}, os.Getenv, io.Discard)
			return err == nil && cfg.Smart
		},
	})
	gpu.RegisterHelperOps(srv)
	plugin.RegisterPureHubOps(srv, plugin.PureHubHelperConfig{
		PluginsDir: *pluginsDir,
	})
	plugin.RegisterHelperOps(srv, plugin.HelperConfig{
		PluginsDir:  *pluginsDir,
		RunDir:      filepath.Join(*hubDataDir, "plugins-run"),
		CoreVersion: version,
	})
	store.RegisterHelperOps(srv, pluginHelper{
		configFile: "/etc/regulus/config.yaml",
		envFile:    "/etc/regulus/regulus.env",
		dataDir:    *hubDataDir,
		pluginsDir: *pluginsDir,
		stateDir:   *stateDir,
	}.config())
	avHub := &store.AppVerifier{
		DataDir:  *hubDataDir,
		StateDir: *stateDir,
		Verifier: store.SigstoreVerifier{Trust: update.PublicTrust(filepath.Join(*stateDir, "tuf"))},
		Version:  version,
	}
	avAgent := &store.AppVerifier{
		DataDir:  *agentDataDir,
		StateDir: *stateDir,
		Verifier: store.SigstoreVerifier{Trust: update.PublicTrust(filepath.Join(*stateDir, "tuf"))},
		Version:  version,
	}
	apps.RegisterHelperOps(srv, apps.HelperConfig{
		HubDataDir:   *hubDataDir,
		AgentDataDir: *agentDataDir,
		AppsDir:      *appsDir,
		StateDir:     *stateDir,
		VerifyStore: func(ctx context.Context, source, id, ver string) (string, string, error) {
			if _, err := os.Stat(filepath.Join(*agentDataDir, "apps-apply")); err == nil {
				return avAgent.VerifyStagedApp(ctx, source, id, ver)
			}
			return avHub.VerifyStagedApp(ctx, source, id, ver)
		},
		WorkloadsAllowed: func(role string) bool {
			if role == "agent" {
				cfg, err := config.LoadAgent([]string{"-config", "/etc/regulus/agent.yaml"}, os.Getenv, io.Discard)
				return err == nil && cfg.Workloads
			}
			cfg, err := config.Load([]string{"-config", "/etc/regulus/config.yaml"}, os.Getenv, io.Discard)
			return err == nil && cfg.Workloads
		},
		PureHub: func() bool {
			st, ok, err := noderole.NewStore(*hubDataDir).Load()
			return err == nil && ok && noderole.IsHubRole(st.Role) && st.PureHub
		},
	})
	inventory.RegisterHelperOps(srv, inventory.HelperConfig{
		Allowed: func() bool {
			return os.Getenv("REGULUS_INVENTORY_PRIVILEGED") == "1"
		},
	})
	managers.RegisterHelperOps(srv, managers.HelperConfig{
		Store:          managers.NewPendingStore(filepath.Join(*stateDir, "managers")),
		ConfirmedStore: managers.NewConfirmedStore(filepath.Join(*stateDir, "managers")),
		AgentDriven:    true,
		Log:            slog.New(slog.NewTextHandler(os.Stderr, nil)),
		// The protection data only root can read (#762), and only where the
		// node's own configuration turns detection on; read at every call.
		Registry: protection.NewPrivilegedRegistry(nil, func() bool {
			if cfg, err := config.LoadAgent([]string{"-config", "/etc/regulus/agent.yaml"}, os.Getenv, io.Discard); err == nil && cfg.Protection {
				return true
			}
			cfg, err := config.Load([]string{"-config", "/etc/regulus/config.yaml"}, os.Getenv, io.Discard)
			return err == nil && cfg.Protection
		}),
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := srv.ListenAndServe(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "regulus: root-helper: %v\n", err)
		return 1
	}
	return 0
}
