package hub

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/update"
)

func TestAppsAutoUpdateWarningAtomicInstallAndGuards(t *testing.T) {
	ctx := context.Background()
	installFail := true
	installCalls := 0

	mgr := NewAppsAutoUpdateManager(AppsAutoUpdateHooks{
		InstallAutomation: func(_ context.Context, actor, id, version string) error {
			installCalls++
			if installFail {
				return errors.New("source unreachable")
			}
			return nil
		},
	})

	// First enable without ConfirmInstall is refused.
	if _, err := mgr.Set(ctx, "admin", AppsAutoUpdateRequest{
		Apps:   []string{"ntfy"},
		Window: "03:00",
	}); !errors.Is(err, ErrAutoUpdateConfirmInstall) {
		t.Fatalf("without confirm err = %v, want ErrAutoUpdateConfirmInstall", err)
	}

	// If automation install fails, switch stays off and nothing is half-installed.
	if _, err := mgr.Set(ctx, "admin", AppsAutoUpdateRequest{
		Apps:           []string{"ntfy"},
		Window:         "03:00",
		ConfirmInstall: true,
	}); err == nil {
		t.Fatal("expected install failure")
	}
	if cfg := mgr.Get(); cfg.AutomationInstalled || len(cfg.Apps) != 0 {
		t.Fatalf("half-installed state after failure: %+v", cfg)
	}

	// Succeeds when confirmed and install succeeds; second app does not warn/install again.
	installFail = false
	cfg, err := mgr.Set(ctx, "admin", AppsAutoUpdateRequest{
		Apps:           []string{"ntfy"},
		Window:         "04:00",
		ConfirmInstall: true,
	})
	if err != nil || !cfg.AutomationInstalled || len(cfg.Apps) != 1 {
		t.Fatalf("first enable failed: %+v err=%v", cfg, err)
	}
	cfg2, err := mgr.Set(ctx, "admin", AppsAutoUpdateRequest{
		Apps:   []string{"ntfy", "caddy"},
		Window: "04:30",
	})
	if err != nil || len(cfg2.Apps) != 2 || installCalls != 2 {
		t.Fatalf("second enable failed: %+v calls=%d err=%v", cfg2, installCalls, err)
	}

	// Guards: unchanged version refused, less stable channel refused, new permission refused.
	if ok, _ := mgr.CheckCandidate(ctx, "system", AppAutoUpdateCandidate{
		AppID: "ntfy", CurrentVersion: "1.2.0", NewVersion: "1.2.0",
		CurrentChannel: update.Stable, NewChannel: update.Stable,
	}); ok {
		t.Fatal("unchanged version must not auto-update")
	}
	if ok, _ := mgr.CheckCandidate(ctx, "system", AppAutoUpdateCandidate{
		AppID: "ntfy", CurrentVersion: "1.2.0", NewVersion: "1.3.0",
		CurrentChannel: update.Stable, NewChannel: update.Beta,
	}); ok {
		t.Fatal("less stable channel must not auto-update")
	}
	if ok, _ := mgr.CheckCandidate(ctx, "system", AppAutoUpdateCandidate{
		AppID: "ntfy", CurrentVersion: "1.2.0", NewVersion: "1.3.0",
		CurrentChannel: update.Stable, NewChannel: update.Stable,
		OldPermissions: []string{"net"}, NewPermissions: []string{"net", "storage"},
	}); ok {
		t.Fatal("new permission must not auto-update")
	}
	if ok, reason := mgr.CheckCandidate(ctx, "system", AppAutoUpdateCandidate{
		AppID: "ntfy", CurrentVersion: "1.2.0", NewVersion: "1.3.0",
		CurrentChannel: update.Stable, NewChannel: update.Stable,
		OldPermissions: []string{"net"}, NewPermissions: []string{"net"},
	}); !ok {
		t.Fatalf("valid update refused: %s", reason)
	}

	// HTTP endpoint works with auth.
	h := startRemoteHub(t)
	h.appsAutoUpdate = mgr
	admin := newAPI(t, h, auth.RoleAdmin)
	rec := admin.do(http.MethodGet, "/api/apps/auto-update", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/apps/auto-update = %d %s", rec.Code, rec.Body)
	}
}
