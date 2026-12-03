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

	"github.com/CodexCircle/Regulus/internal/power"
)

// runPowerApply is the root-owned half of the power commands (#705): systemd
// starts it (regulus-power.service, regulus-agent-power.service) when the hub's
// or the agent's process leaves a request. The request names one of two fixed
// operations (system.reboot, system.poweroff); the helper checks the name and
// runs the one command that belongs to it.
func runPowerApply(args []string) int {
	fs := flag.NewFlagSet("power-apply", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "/var/lib/regulus", "the data directory of the hub or the agent, where the request is")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "regulus: power-apply restarts or powers off the machine; systemd runs it as root")
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	res, err := power.Helper{Dir: power.Dir(*dataDir)}.Apply(ctx)
	switch {
	case errors.Is(err, power.ErrNoRequest):
		fmt.Fprintln(os.Stderr, "regulus: there is no power request")
		return 0
	case err != nil:
		fmt.Fprintf(os.Stderr, "regulus: %s: %s: %v\n", res.Op, res.Outcome, err)
		return 1
	}
	fmt.Printf("regulus: %s: %s\n", res.Op, res.Outcome)
	return 0
}
