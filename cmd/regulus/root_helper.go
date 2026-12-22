package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/CodexCircle/Regulus/internal/plugin"
	"github.com/CodexCircle/Regulus/internal/roothelper"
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
		PostSync:     syncHost,
		RepairHost:   repairHost,
	})
	plugin.RegisterHelperOps(srv, plugin.HelperConfig{
		PluginsDir:  *pluginsDir,
		RunDir:      filepath.Join(*hubDataDir, "plugins-run"),
		CoreVersion: version,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := srv.ListenAndServe(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "regulus: root-helper: %v\n", err)
		return 1
	}
	return 0
}
