package agent

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/apt"
	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/update"
)

func testAptHelper(t *testing.T, handler func(roothelper.Request) roothelper.Response) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "h.sock")
	srv := roothelper.NewServer(roothelper.Options{SocketPath: sock, AllowedUIDs: []uint32{uint32(os.Getuid())}})
	if handler != nil {
		srv.Register(roothelper.OpSpec{
			Name:  apt.OpUpdate,
			Level: roothelper.LevelAdmin,
			Handler: func(_ context.Context, req roothelper.Request) roothelper.Response {
				return handler(req)
			},
		})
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

func TestAptFallsBackToThePathUnit(t *testing.T) {
	for name, tc := range map[string]struct {
		handler func(roothelper.Request) roothelper.Response
		taken   bool
		wantErr string
	}{
		"refused, unit enabled": {
			handler: func(roothelper.Request) roothelper.Response {
				return roothelper.ErrorResponse(roothelper.CodeRefused, "privileged-actions is not enabled")
			},
			taken: true,
		},
		"older helper, unit enabled": {
			handler: nil,
			taken:   true,
		},
		"refused, nothing takes it": {
			handler: func(roothelper.Request) roothelper.Response {
				return roothelper.ErrorResponse(roothelper.CodeRefused, "privileged-actions is not enabled")
			},
			taken:   false,
			wantErr: "did not take the request",
		},
		"non-refusal error does not fall back": {
			handler: func(roothelper.Request) roothelper.Response {
				return roothelper.ErrorResponse(roothelper.CodeBusy, "busy")
			},
			taken:   false,
			wantErr: roothelper.CodeBusy,
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "apt-apply")
			a := &agent{opts: Options{Apt: AptOptions{
				Enabled: true, Dir: dir,
				HelperSocket:  testAptHelper(t, tc.handler),
				PickupTimeout: 300 * time.Millisecond,
				Poll:          10 * time.Millisecond,
			}}}
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			defer func() { cancel(); <-done }()
			go func() {
				defer close(done)
				for tc.taken && ctx.Err() == nil {
					var req apt.Request
					if present, _ := update.TakeControl(filepath.Join(dir, "request.json"), &req); present {
						_ = update.WriteControl(filepath.Join(dir, "result.json"), apt.Result{ID: req.ID, Op: req.Op, Outcome: apt.OutcomeDone}, 0o644)
					}
					time.Sleep(5 * time.Millisecond)
				}
			}()
			err := a.doApt(ctx, apt.OpUpdate, nil)
			if tc.wantErr == "" && err != nil {
				t.Fatalf("doApt: %v", err)
			}
			if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("doApt = %v, want error containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestAptSendsConfiguredRoleToRootHelper(t *testing.T) {
	for _, tc := range []struct {
		optRole  string
		wantRole string
	}{
		{optRole: "", wantRole: "agent"},
		{optRole: "hub", wantRole: "hub"},
	} {
		t.Run("role_"+tc.wantRole, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "apt-apply")
			gotRole := make(chan string, 1)
			sock := testAptHelper(t, func(req roothelper.Request) roothelper.Response {
				var args apt.HelperArgs
				if err := json.Unmarshal(req.Args, &args); err != nil {
					return roothelper.ErrorResponse(roothelper.CodeInvalidRequest, err.Error())
				}
				gotRole <- args.Role
				_ = update.WriteControl(filepath.Join(dir, "result.json"), apt.Result{ID: req.ID, Op: req.Op, Outcome: apt.OutcomeDone}, 0o644)
				return roothelper.OKResponse(map[string]string{"id": req.ID, "op": req.Op, "outcome": apt.OutcomeRunning})
			})
			a := &agent{opts: Options{Apt: AptOptions{
				Enabled: true, Dir: dir, Role: tc.optRole, HelperSocket: sock,
				PickupTimeout: 300 * time.Millisecond, Poll: 10 * time.Millisecond,
			}}}
			if err := a.doApt(context.Background(), apt.OpUpdate, nil); err != nil {
				t.Fatalf("doApt: %v", err)
			}
			if role := <-gotRole; role != tc.wantRole {
				t.Fatalf("helper received role %q, want %q", role, tc.wantRole)
			}
		})
	}
}
