package apps

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

type fakeHelperRunner struct{}

func (fakeHelperRunner) Run(_ context.Context, _ string, _ ...string) ([]byte, error) {
	return nil, nil
}

func startAppsHelperServer(t *testing.T, cfg HelperConfig) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "helper.sock")
	srv := roothelper.NewServer(roothelper.Options{
		SocketPath:  sock,
		AllowedUIDs: []uint32{uint32(os.Getuid())},
	})
	RegisterHelperOps(srv, cfg)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = srv.ListenAndServe(ctx) }()
	for !roothelper.Available(sock) {
		if ctx.Err() != nil {
			t.Fatal("server did not start")
		}
	}
	return sock
}

func TestAppsHelperOpsEnforcesWorkloadsOptInAndPureHub(t *testing.T) {
	dir := t.TempDir()
	appsDir := filepath.Join(dir, "apps")
	optedIn := false
	pureHub := false

	sock := startAppsHelperServer(t, HelperConfig{
		HubDataDir:       dir,
		AppsDir:          appsDir,
		StateDir:         filepath.Join(dir, "state"),
		WorkloadsAllowed: func(string) bool { return optedIn },
		PureHub:          func() bool { return pureHub },
		Run:              fakeHelperRunner{},
	})

	svc := &Service{
		DataDir:      dir,
		AppsDir:      appsDir,
		HelperSocket: sock,
		HelperRole:   "hub",
	}

	// 1. Without local workloads opt-in, mutating op is refused by helper (SEC-2).
	_, err := svc.Execute(context.Background(), "admin", Request{Op: OpRuntimeInstall})
	var ae *Error
	if !errors.As(err, &ae) || ae.Code != ErrWorkloadsOptInRequired {
		t.Fatalf("expected ErrWorkloadsOptInRequired, got %v", err)
	}

	// 2. Read-only apps.refresh still succeeds.
	if _, err := svc.Execute(context.Background(), "admin", Request{Op: OpRefresh}); err != nil {
		t.Fatalf("apps.refresh should succeed without workloads opt-in: %v", err)
	}

	// 3. On a pure hub, even with opt-in, workloads are refused (NODE-1).
	optedIn = true
	pureHub = true
	_, err = svc.Execute(context.Background(), "admin", Request{Op: OpRuntimeInstall})
	if !errors.As(err, &ae) || ae.Code != ErrPureHubRefused {
		t.Fatalf("expected ErrPureHubRefused, got %v", err)
	}

	// 4. Hub-side CheckWorkloads also refuses before dialing helper (SEC-10).
	svc.CheckWorkloads = func(op string) error {
		return errf(ErrWorkloadsOptInRequired, "blocked by hub policy for %s", op)
	}
	_, err = svc.Execute(context.Background(), "admin", Request{Op: OpStart, App: "ntfy"})
	if !errors.As(err, &ae) || ae.Code != ErrWorkloadsOptInRequired {
		t.Fatalf("expected hub-side ErrWorkloadsOptInRequired, got %v", err)
	}
}
