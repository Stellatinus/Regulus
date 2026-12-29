package apps

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/roothelper/roothelpertest"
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
	roothelpertest.Serve(t, srv, sock)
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

	// 2. Read-only apps.refresh, OpStop, and OpRemove still succeed (or fail with not_installed, never workloads_opt_in_required).
	if _, err := svc.Execute(context.Background(), "admin", Request{Op: OpRefresh}); err != nil {
		t.Fatalf("apps.refresh should succeed without workloads opt-in: %v", err)
	}
	for _, op := range []string{OpStop, OpRemove} {
		_, err = svc.Execute(context.Background(), "admin", Request{Op: op, App: "ntfy"})
		if errors.As(err, &ae) && ae.Code == ErrWorkloadsOptInRequired {
			t.Fatalf("%s should not be refused with ErrWorkloadsOptInRequired when opt-in is false", op)
		}
	}

	// 3. On a pure hub, even with opt-in, workloads are refused (NODE-1),
	//    except stopping/removing an existing workload.
	optedIn = true
	pureHub = true
	_, err = svc.Execute(context.Background(), "admin", Request{Op: OpRuntimeInstall})
	if !errors.As(err, &ae) || ae.Code != ErrPureHubRefused {
		t.Fatalf("expected ErrPureHubRefused, got %v", err)
	}
	for _, op := range []string{OpStop, OpRemove} {
		_, err = svc.Execute(context.Background(), "admin", Request{Op: op, App: "ntfy"})
		if errors.As(err, &ae) && ae.Code == ErrPureHubRefused {
			t.Fatalf("%s should not be refused with ErrPureHubRefused on pure hub", op)
		}
	}

	// 4. Hub-side CheckWorkloads also refuses before dialing helper (SEC-10),
	//    while allowing OpStop and OpRemove.
	svc.CheckWorkloads = func(op string) error {
		return errf(ErrWorkloadsOptInRequired, "blocked by hub policy for %s", op)
	}
	_, err = svc.Execute(context.Background(), "admin", Request{Op: OpStart, App: "ntfy"})
	if !errors.As(err, &ae) || ae.Code != ErrWorkloadsOptInRequired {
		t.Fatalf("expected hub-side ErrWorkloadsOptInRequired, got %v", err)
	}
	for _, op := range []string{OpStop, OpRemove} {
		_, err = svc.Execute(context.Background(), "admin", Request{Op: op, App: "ntfy"})
		if errors.As(err, &ae) && ae.Code == ErrWorkloadsOptInRequired {
			t.Fatalf("hub-side CheckWorkloads should allow %s", op)
		}
	}
}
