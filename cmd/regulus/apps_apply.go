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
	"time"

	"github.com/CodexCircle/Regulus/internal/apps"
	"github.com/CodexCircle/Regulus/internal/store"
	"github.com/CodexCircle/Regulus/internal/update"
)

// runAppsApply is the root-owned half of the apps (#737, #738, #739, #807):
// systemd starts it (regulus-apps.service) when the hub leaves a request. The
// request names one of eight fixed operations (runtime.install, apps.refresh,
// app.install, app.update, app.start, app.stop, app.restart, app.remove); the
// helper checks the name, re-verifies store packages against their signed
// index, validates the manifest again, runs what belongs to the operation and
// writes a result and the status the hub reads.
func runAppsApply(args []string) int {
	fs := flag.NewFlagSet("apps-apply", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "/var/lib/regulus", "the data directory of the hub, where the request is")
	stateDir := fs.String("state-dir", "/var/lib/regulus-update", "directory owned by root for the lock (shared with update-apply)")
	appsDir := fs.String("apps-dir", apps.DefaultAppsDir, "the apps directory: where each app's files and volumes are; it must be owned by root")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "regulus: apps-apply installs packages and runs containers; systemd runs it as root")
		return 1
	}
	if err := os.MkdirAll(*stateDir, 0o700); err != nil {
		fmt.Fprintf(os.Stderr, "regulus: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 25*time.Minute)
	defer cancel()
	// One helper at a time, with the update of Regulus itself and the package
	// helper: packages must not change while the executable is swapped.
	unlock, err := update.LockState(ctx, *stateDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "regulus: %v\n", err)
		return 1
	}
	defer unlock()

	av := &store.AppVerifier{
		DataDir:  *dataDir,
		StateDir: *stateDir,
		Verifier: store.SigstoreVerifier{Trust: update.PublicTrust(filepath.Join(*stateDir, "tuf"))},
		Version:  version,
	}
	res, err := apps.Helper{
		Dir:         apps.Dir(*dataDir),
		AppsDir:     *appsDir,
		VerifyStore: av.VerifyStagedApp,
	}.Apply(ctx)
	switch {
	case errors.Is(err, apps.ErrNoRequest):
		fmt.Fprintln(os.Stderr, "regulus: there is no apps request")
		return 0
	case err != nil:
		fmt.Fprintf(os.Stderr, "regulus: %s: %s: %v\n", res.Op, res.Outcome, err)
		return 1
	}
	fmt.Printf("regulus: %s: %s\n", res.Op, res.Outcome)
	return 0
}
