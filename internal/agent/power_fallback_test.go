package agent

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/power"
	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/update"
)

// refusingPowerHelper is a unified root helper that refuses a reboot, as one
// does without the node's opt-in; with register false it is an older one that
// does not know the operation.
func refusingPowerHelper(t *testing.T, register bool) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "h.sock")
	srv := roothelper.NewServer(roothelper.Options{SocketPath: sock, AllowedUIDs: []uint32{uint32(os.Getuid())}})
	if register {
		srv.Register(roothelper.OpSpec{Name: power.OpReboot, Level: roothelper.LevelDestructive,
			Handler: func(context.Context, roothelper.Request) roothelper.Response {
				return roothelper.ErrorResponse(roothelper.CodeRefused, "not enabled")
			}})
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = srv.Serve(ctx, ln) }()
	return sock
}

func TestPowerFallsBackToThePathUnit(t *testing.T) {
	for name, tc := range map[string]struct {
		known, taken bool
	}{
		"refused, unit enabled":        {known: true, taken: true},
		"older helper, unit enabled":   {known: false, taken: true},
		"refused, nothing takes it":    {known: true, taken: false},
		"older helper, nothing for it": {known: false, taken: false},
	} {
		t.Run(name, func(t *testing.T) {
			units := t.TempDir()
			if err := os.WriteFile(filepath.Join(units, "regulus-agent-power.path"), []byte("[Path]\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(t.TempDir(), "power-apply")
			a := &agent{opts: Options{Power: PowerOptions{
				Enabled: true, Unit: "regulus-agent-power.path", Dir: dir, UnitDirs: []string{units},
				HelperSocket: refusingPowerHelper(t, tc.known), PickupTimeout: 500 * time.Millisecond, Poll: 10 * time.Millisecond,
			}}}
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			defer func() { cancel(); <-done }()
			go func() {
				defer close(done)
				for tc.taken && ctx.Err() == nil {
					var req power.Request
					if present, _ := update.TakeControl(filepath.Join(dir, "request.json"), &req); present {
						_ = update.WriteControl(filepath.Join(dir, "result.json"), power.Result{ID: req.ID, Op: req.Op, Outcome: power.OutcomeAccepted}, 0o644)
					}
					time.Sleep(5 * time.Millisecond)
				}
			}()
			err := a.doPower(ctx, power.OpReboot)
			if tc.taken && err != nil {
				t.Fatalf("doPower: %v", err)
			}
			if !tc.taken && (err == nil || !strings.Contains(err.Error(), "privileged_actions")) {
				t.Fatalf("doPower = %v, want an error that names the opt-in", err)
			}
		})
	}
}
