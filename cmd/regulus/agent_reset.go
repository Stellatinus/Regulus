package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/CodexCircle/Regulus/internal/agent"
	"github.com/CodexCircle/Regulus/internal/config"
)

// agentResetEnv is what `regulus agent reset` needs from the machine; tests
// replace it.
type agentResetEnv struct {
	getenv func(string) string
	stdout io.Writer
	stderr io.Writer
	isRoot func() bool
	stop   func(ctx context.Context) error
}

func realAgentResetEnv() agentResetEnv {
	return agentResetEnv{
		getenv: os.Getenv,
		stdout: os.Stdout,
		stderr: os.Stderr,
		isRoot: func() bool { return os.Geteuid() == 0 },
		stop: func(ctx context.Context) error {
			out, err := exec.CommandContext(ctx, "systemctl", "stop", agentUnit).CombinedOutput()
			if err != nil {
				return fmt.Errorf("%w: %s", err, out)
			}
			return nil
		},
	}
}

// runAgentReset implements `regulus agent reset`: the CLI fallback for a
// standard node reset (#974). It stops regulus-agent.service, deletes the
// agent's credentials and enrollment state in data_dir, and clears hub: in
// agent.yaml, leaving the regulus package installed so the node can be
// enrolled again with a new token.
func runAgentReset(args []string) int {
	return agentReset(context.Background(), args, realAgentResetEnv())
}

func agentReset(ctx context.Context, args []string, env agentResetEnv) int {
	fs := flag.NewFlagSet("agent reset", flag.ContinueOnError)
	fs.SetOutput(env.stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(env.stderr, `Usage: regulus agent reset --yes [flags]

Performs a standard node reset: stops regulus-agent.service, removes the
agent's credentials and enrollment state in data_dir, and clears hub: in
agent.yaml. The regulus package stays installed so the server can be enrolled
again with a new token.

`)
		fs.PrintDefaults()
	}
	path := fs.String("config", "", "agent configuration file (env REGULUS_CONFIG; default "+defaultAgentConfig+")")
	dataDir := fs.String("data-dir", "", "the agent's data directory, when not the one in the configuration file")
	yes := fs.Bool("yes", false, "confirm the standard node reset (required)")
	noStop := fs.Bool("no-stop", false, "do not stop regulus-agent.service")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fs.Usage()
		return 2
	}
	if !*yes {
		_, _ = fmt.Fprintln(env.stderr, "regulus: standard node reset requires --yes (it stops regulus-agent, deletes credentials in data_dir, and clears hub: in agent.yaml)")
		return 2
	}
	if !env.isRoot() {
		_, _ = fmt.Fprintln(env.stderr, "regulus: standard node reset requires root privileges; run with sudo")
		return 1
	}

	file := *path
	if file == "" {
		file = env.getenv("REGULUS_CONFIG")
	}
	if file == "" {
		file = defaultAgentConfig
	}
	loadArgs := []string{}
	if _, err := os.Stat(file); err == nil {
		loadArgs = append(loadArgs, "--config", file)
	}
	if *dataDir != "" {
		loadArgs = append(loadArgs, "--data-dir", *dataDir)
	}
	cfg, err := config.LoadAgentRaw(loadArgs, env.getenv, env.stderr)
	if err != nil {
		_, _ = fmt.Fprintf(env.stderr, "regulus: %v\n", err)
		return 1
	}

	if !*noStop {
		sctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := env.stop(sctx)
		cancel()
		if err != nil {
			_, _ = fmt.Fprintf(env.stderr, "regulus: could not stop %s: %v\n", agentUnit, err)
			return 1
		}
	}
	if err := agent.ResetDataDir(cfg.DataDir); err != nil {
		_, _ = fmt.Fprintf(env.stderr, "regulus: could not clear %s: %v\n", cfg.DataDir, err)
		return 1
	}
	if err := config.ResetAgentHub(file); err != nil {
		_, _ = fmt.Fprintf(env.stderr, "regulus: could not clear hub in %s: %v\n", file, err)
		return 1
	}
	_, _ = fmt.Fprintf(env.stdout, "Standard node reset complete: credentials removed from %s and hub cleared in %s.\nThe regulus package remains installed; enroll this node again with a new token.\n", cfg.DataDir, file)
	return 0
}

// agentChangeHubHook is the TUI hook for changing the hub address (#974): it
// tests newAddr with Credentials.CheckHub (mTLS CA pin) before touching
// agent.yaml, and only saves + restarts regulus-agent.service on success.
func agentChangeHubHook(ctx context.Context, getenv func(string) string, file, newAddr string) error {
	if file == "" {
		file = defaultAgentConfig
	}
	cfg, err := config.LoadAgentRaw([]string{"--config", file}, getenv, io.Discard)
	if err != nil {
		return err
	}
	creds, err := agent.LoadCredentials(cfg.DataDir)
	if err != nil {
		return err
	}
	if err := creds.CheckHub(ctx, newAddr); err != nil {
		return err
	}
	if err := config.SetAgentHub(file, newAddr); err != nil {
		return err
	}
	return restartUnit(ctx, agentUnit)
}

// agentResetNodeHook is the TUI hook for a confirmed standard node reset
// (#974): stops regulus-agent.service, removes credentials/enrollment state in
// data_dir, and clears hub: in agent.yaml.
func agentResetNodeHook(ctx context.Context, getenv func(string) string, file string) error {
	if file == "" {
		file = defaultAgentConfig
	}
	var loadArgs []string
	if _, err := os.Stat(file); err == nil {
		loadArgs = []string{"--config", file}
	}
	cfg, err := config.LoadAgentRaw(loadArgs, getenv, io.Discard)
	if err != nil {
		return err
	}
	if err := stopUnit(ctx, agentUnit); err != nil {
		return err
	}
	if err := agent.ResetDataDir(cfg.DataDir); err != nil {
		return err
	}
	return config.ResetAgentHub(file)
}
