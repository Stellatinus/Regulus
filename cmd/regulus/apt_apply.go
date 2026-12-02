package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/CodexCircle/Regulus/internal/apt"
	"github.com/CodexCircle/Regulus/internal/update"
)

// runAptApply is the root-owned half of the system package updates (#451):
// systemd starts it (regulus-apt.service, regulus-agent-apt.service) when the
// hub's or the agent's process leaves a request. The request names one of three
// fixed operations (apt.update, apt.upgrade, apt.upgrade_security); the helper
// checks the name, runs the command that belongs to it and writes a result.
func runAptApply(args []string) int {
	fs := flag.NewFlagSet("apt-apply", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "/var/lib/regulus", "the data directory of the hub or the agent, where the request is")
	stateDir := fs.String("state-dir", "/var/lib/regulus-update", "directory owned by root for the lock (shared with update-apply)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "regulus: apt-apply changes the system's packages; systemd runs it as root")
		return 1
	}
	if err := os.MkdirAll(*stateDir, 0o700); err != nil {
		fmt.Fprintf(os.Stderr, "regulus: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 40*time.Minute)
	defer cancel()
	// One helper at a time, with the update of Regulus itself: apt must not
	// replace libraries while the executable is being swapped.
	unlock, err := update.LockState(ctx, *stateDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "regulus: %v\n", err)
		return 1
	}
	defer unlock()

	res, err := apt.Helper{Dir: apt.Dir(*dataDir)}.Apply(ctx)
	switch {
	case errors.Is(err, apt.ErrNoRequest):
		fmt.Fprintln(os.Stderr, "regulus: there is no apt request")
		return 0
	case err != nil:
		fmt.Fprintf(os.Stderr, "regulus: %s: %s: %v\n", res.Op, res.Outcome, err)
		return 1
	}
	fmt.Printf("regulus: %s: %s\n", res.Op, res.Outcome)
	return 0
}
