// Command example-broken is the test plugin of #627 (plugins/example-broken): a
// fixture of the platform that fails in the way a file in its data directory
// says, so the Health warnings, the supervisor's restarts and the Repair action
// can be tried on demand. It is marked test_only in plugin.yaml and is never
// published in the store. See docs/plugins/test-plugin.md.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/plugin/sdk"
)

// These must match plugin.yaml (main_test.go checks).
const (
	id      = "example-broken"
	version = "0.1.0"
	api     = 1
)

// modeFile is where the mode is written, in the data directory; the program
// reads it at start and at every Health call, so a mode can be changed while it
// runs. EnvMode is the mode when there is no file.
const (
	modeFile = "mode"
	EnvMode  = "EXAMPLE_BROKEN_MODE"
)

// mode returns the current mode: the file, else the environment, else "ok".
func mode(dir string) string {
	if dir != "" {
		if data, err := os.ReadFile(filepath.Join(dir, modeFile)); err == nil {
			if m := strings.TrimSpace(string(data)); m != "" {
				return m
			}
		}
	}
	if m := strings.TrimSpace(os.Getenv(EnvMode)); m != "" {
		return m
	}
	return "ok"
}

// atStart is what the mode makes the program do before it serves: exit or hang.
// It returns how long to wait before crashing after start (0: do not), whether
// to exit now and whether to hang.
func atStart(m string) (crashAfter time.Duration, exitNow, hang bool) {
	switch {
	case m == "exit-now":
		return 0, true, false
	case m == "hang-start":
		return 0, false, true
	case m == "crash-loop":
		return 500 * time.Millisecond, false, false
	case strings.HasPrefix(m, "crash-after:"):
		if n, err := strconv.Atoi(strings.TrimPrefix(m, "crash-after:")); err == nil && n >= 0 {
			return time.Duration(n) * time.Second, false, false
		}
	}
	return 0, false, false
}

// health is what Health answers in the current mode.
func health(ctx context.Context, dir string) error {
	switch m := mode(dir); m {
	case "unhealthy":
		return errors.New("example-broken: unhealthy on purpose (mode unhealthy)")
	case "slow-health":
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Minute):
		}
	}
	return nil
}

func main() {
	dir := os.Getenv(sdk.EnvDataDir)
	m := mode(dir)
	fmt.Printf("example-broken %s started as the %s component in mode %q\n", version, os.Getenv(sdk.EnvRole), m)
	crashAfter, exitNow, hang := atStart(m)
	if exitNow {
		fmt.Fprintln(os.Stderr, "example-broken: exiting at once (mode exit-now)")
		os.Exit(3)
	}
	if hang {
		select {} // never serves the socket
	}
	if crashAfter > 0 {
		go func() {
			time.Sleep(crashAfter)
			fmt.Fprintln(os.Stderr, "example-broken: crashing on purpose (mode "+m+")")
			os.Exit(4)
		}()
	}
	p := sdk.Plugin{ID: id, Version: version, APIVersion: api, Health: func(ctx context.Context) error { return health(ctx, dir) }}
	if err := sdk.Serve(context.Background(), p, nil); err != nil {
		fmt.Fprintln(os.Stderr, "example-broken:", err)
		os.Exit(1)
	}
}
