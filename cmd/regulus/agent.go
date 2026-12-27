package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/CodexCircle/Regulus/internal/agent"
	"github.com/CodexCircle/Regulus/internal/apps"
	"github.com/CodexCircle/Regulus/internal/apt"
	"github.com/CodexCircle/Regulus/internal/config"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/hostsync"
	"github.com/CodexCircle/Regulus/internal/logging"
	"github.com/CodexCircle/Regulus/internal/pki"
	"github.com/CodexCircle/Regulus/internal/power"
	"github.com/CodexCircle/Regulus/internal/smart"
	"github.com/CodexCircle/Regulus/internal/store"
	"github.com/CodexCircle/Regulus/internal/update"
	"github.com/CodexCircle/Regulus/packaging"
)

// exitRejected is the exit status of an agent the hub does not accept (revoked
// or removed). The service unit does not restart on it: retrying cannot help.
const exitRejected = 3

// runAgent implements `regulus agent`: a remote agent that connects out to a
// hub. The first run enrolls it with the token; later runs only need the hub
// address and the saved credentials.
func runAgent(args []string) int {
	if len(args) > 0 {
		switch args[0] {
		case "set-hub":
			return runAgentSetHub(args[1:])
		case "reset":
			return runAgentReset(args[1:])
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return agentMain(ctx, args, os.Getenv, os.Stderr)
}

func agentMain(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer) int {
	cfg, err := config.LoadAgent(args, getenv, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus: %v\n", err)
		return 2
	}
	log, err := logging.New(cfg.Log, stderr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus: %v\n", err)
		return 2
	}

	creds, err := agent.LoadCredentials(cfg.DataDir)
	switch {
	case err == nil:
		if cfg.Token != "" {
			log.Info("already enrolled: the token is ignored", "agent", creds.AgentID)
		}
	case errors.Is(err, agent.ErrNotEnrolled):
		if cfg.Token == "" || cfg.CAFingerprint == "" {
			log.Error("this agent is not enrolled: give the token and the CA fingerprint shown by the dashboard (--token, --ca-fingerprint)")
			return 2
		}
		creds, err = agent.Enroll(ctx, cfg.Hub, cfg.CAFingerprint, cfg.Token, version, cfg.DataDir)
		if err != nil {
			log.Error("enrollment failed", "err", err)
			return 1
		}
		log.Info("enrolled", "agent", creds.AgentID, "hub", cfg.Hub)
	default:
		log.Error("cannot load the agent credentials", "dir", cfg.DataDir, "err", err)
		return 1
	}

	if cfg.EnrollOnly {
		return 0
	}

	conn, err := creds.Dial(cfg.Hub)
	if err != nil {
		log.Error("cannot connect", "err", err)
		return 1
	}
	defer func() { _ = conn.Close() }()

	log.Info("starting agent", "version", version, "agent", creds.AgentID, "hub", cfg.Hub)
	opts := agent.Options{
		Version:                     version,
		AcceptPromotionAutonomously: cfg.AcceptPromotionAutonomously,
		ID:                          creds.AgentID,
		Log:                         log,
		SSHHandoffDir:               cfg.DataDir,
		StateDir:                    cfg.DataDir,
		PinnedCAFingerprint:         pki.Fingerprint(creds.CADER),
	}
	// A renewed certificate and its new key become the ones on disk once the
	// hub has accepted the agent with them (#653).
	opts.Connected = func() {
		if err := creds.Confirm(cfg.DataDir); err != nil {
			log.Warn("the renewed certificate could not be made the saved one yet; it is kept in agent.next.pem and works", "err", err)
		}
	}
	if cfg.Updates {
		opts.UpdateDir = cfg.DataDir
		opts.Verifier = &update.SigstoreVerifier{Trust: update.RelayedTrust{
			CacheDir: filepath.Join(cfg.DataDir, "tuf"),
			Fetch: func(ctx context.Context) ([]update.TufFile, error) {
				conn, err := creds.Dial(cfg.Hub)
				if err != nil {
					return nil, err
				}
				defer func() { _ = conn.Close() }()
				resp, err := agentv1.NewAgentServiceClient(conn).FetchTufMetadata(ctx, &agentv1.FetchTufMetadataRequest{})
				if err != nil {
					return nil, err
				}
				out := make([]update.TufFile, 0, len(resp.GetFiles()))
				for _, f := range resp.GetFiles() {
					out = append(out, update.TufFile{Path: f.GetPath(), Data: f.GetData()})
				}
				if len(out) > 0 {
					if werr := update.WriteRelayedTuf(update.ApplyDir(cfg.DataDir), out); werr != nil {
						log.Warn("cannot save relayed TUF metadata for the root helper", "err", werr)
					}
				}
				return out, nil
			},
			Report: func(st update.TrustState) {
				if st.Embedded {
					log.Warn("the Sigstore trusted root could not be fetched: releases are verified with the root compiled into this binary, which does not know about keys revoked since", "reason", st.Reason)
				}
			},
			Refused: func(err error) {
				log.Warn("the Sigstore TUF metadata of the hub was not used", "err", err)
			},
		}.Source()}
	}
	// Plugins are installed on the hubs only (#496, #566): an agent runs none.
	// A plugins_dir left in an old configuration is ignored, and says so.
	if cfg.PluginsDir != "" {
		log.Warn("plugins_dir is ignored: plugins are installed on the hubs only, and this agent runs none", "dir", cfg.PluginsDir)
	}
	// The state of the operating system's packages is always read (without
	// privileges); the commands that change it go through the root helper, which
	// the installer sets up together with the agent's own updates (#451).
	opts.Apt = agent.AptOptions{Enabled: true}
	// The inventory of the machine (#62) is read without privileges, and only
	// sent to the hub; it needs nothing outside the executable.
	opts.Inventory = agent.InventoryOptions{Enabled: true}
	// The check for a newer release of the distribution (#911) runs the
	// distribution's own read-only tool as the agent's user; it needs nothing
	// outside the executable, so an update from the dashboard brings it.
	opts.OsRelease = agent.OsReleaseOptions{Enabled: true, Home: cfg.DataDir}
	if cfg.Updates {
		opts.Apt.Dir = apt.Dir(cfg.DataDir)
	}
	// Restart and shut down from the hub (#705): through the root helper of the
	// power commands, which the installer sets up with the agent's own updates
	// and host-sync brings to an installation updated from the dashboard.
	opts.Power = agent.PowerOptions{Enabled: true, Unit: "regulus-agent-power.path"}
	if cfg.Updates {
		opts.Power.Dir = power.Dir(cfg.DataDir)
	}
	// Disk health (#149, docs/disk-health.md): read through the root helper
	// regulus-agent-smart.path, which the package installs off; the agent
	// reports "not_granted" until an administrator turns it on.
	opts.Smart = agent.SmartOptions{Unit: "regulus-agent-smart.path", Dir: smart.Dir(cfg.DataDir)}
	opts.DiskUsage = agent.DiskUsageOptions{Enabled: true}
	// Apps (docs/apps.md): the agent reads the state of the container runtime and
	// of the apps and carries the hub's requests to the root helper of the apps
	// (regulus-agent-apps.path), which does the work.
	opts.Apps = agent.AppsOptions{Service: &apps.Service{DataDir: cfg.DataDir, Unit: "regulus-agent-apps.path", StageApp: store.StageApp}}
	// Protection managers (#762) are detected only where this machine's own
	// configuration turns it on (SEC-1); reading needs nothing outside the
	// executable but the unified root helper, which host-sync brings.
	opts.Protection = agent.ProtectionOptions{Enabled: cfg.Protection}
	// The agent checks its own Regulus units (the same list host-sync uses) and
	// reports what is missing, inactive or different to the hub; a repair the
	// hub asks for goes to the agent's update helper (#643, #707, #791). It only
	// reads, and a machine that does not install its updates through systemd
	// reports that it has nothing to check.
	opts.Units = agent.UnitsOptions{Check: func(ctx context.Context) ([]hostsync.Item, bool) {
		return hostsync.CheckAgent(ctx, hostsync.Defaults(packaging.Units))
	}}
	// The certificate lasts five years; in the last one the agent renews it over
	// this connection (#128).
	go creds.RunRenewal(ctx, conn, cfg.DataDir, log)
	err = agent.Run(ctx, conn, opts)
	var rejected *agent.RejectedError
	if errors.As(err, &rejected) {
		log.Error("the hub does not accept this agent: it was revoked or removed. To use this server again, remove the agent data directory and enroll with a new token", "dir", cfg.DataDir, "err", err)
		return exitRejected
	}
	if err != nil {
		log.Error("agent stopped", "err", err)
		return 1
	}
	return 0
}
