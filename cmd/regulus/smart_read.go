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

	"github.com/CodexCircle/Regulus/internal/smart"
)

// runSmartRead is the root-owned half of disk health (#149): systemd starts it
// (regulus-smart.service, regulus-agent-smart.service) when the hub's built-in
// agent or the agent leaves a request, on a machine where the administrator
// turned the helper's path unit on. The request names the one operation,
// smart.read; the helper lists the disks itself and runs one fixed, read-only
// smartctl command for each.
func runSmartRead(args []string) int {
	fs := flag.NewFlagSet("smart-read", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "/var/lib/regulus", "the data directory of the hub or the agent, where the request is")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "regulus: smart-read reads the disks as root; systemd runs it once an administrator turned it on (docs/disk-health.md)")
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	res, err := smart.Helper{Dir: smart.Dir(*dataDir)}.Apply(ctx)
	switch {
	case errors.Is(err, smart.ErrNoRequest):
		fmt.Fprintln(os.Stderr, "regulus: there is no disk health request")
		return 0
	case err != nil:
		fmt.Fprintf(os.Stderr, "regulus: smart-read: %s: %v\n", res.Outcome, err)
		return 1
	}
	fmt.Printf("regulus: smart-read: %d disks read\n", len(res.Devices))
	return 0
}
