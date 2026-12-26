package hub

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/update"
)

func TestAppsAutoUpdateWarningAtomicInstallAndGuards(t *testing.T) {
	ctx := context.Background()
	installFail := true
	installCalls := 0

	var details []string
	mgr := NewAppsAutoUpdateManager(AppsAutoUpdateHooks{
		Audit: func(_ context.Context, _, event, _, detail string) {
			if event == EventAppsAutoUpdateConfigured {
				details = append(details, detail)
			}
		},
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

	// The audit names the fields that changed, never their values (SEC-12).
	if want := []string{"fields: apps, window", "fields: apps, window"}; !slices.Equal(details, want) {
		t.Fatalf("audit details = %q, want %q", details, want)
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

// The hub wires no hook yet: turning the feature on is refused, nothing is
// reported installed, kept or audited, and turning it off stays accepted.
func TestAppsAutoUpdateNotAvailableYet(t *testing.T) {
	h := startRemoteHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)

	for _, body := range []map[string]any{
		{"apps": []string{"ntfy"}, "window": "03:00", "confirm_install": true},
		{"apps": []string{}, "window": "04:00"},
	} {
		rec := admin.do(http.MethodPut, "/api/apps/auto-update", body)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), codeAutoUpdateUnavailable) {
			t.Fatalf("PUT %v = %d %s, want 503 %s", body, rec.Code, rec.Body, codeAutoUpdateUnavailable)
		}
	}
	if rec := admin.do(http.MethodPut, "/api/apps/auto-update", map[string]any{"apps": []string{}, "window": "03:00"}); rec.Code != http.StatusOK {
		t.Fatalf("turning off = %d %s", rec.Code, rec.Body)
	}
	if cfg := h.appsAutoUpdate.Get(); cfg.Available || cfg.AutomationInstalled || len(cfg.Apps) != 0 || cfg.Window != "03:00" {
		t.Fatalf("state after refusals: %+v", cfg)
	}
	entries, err := h.auth.Audit(context.Background(), 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Event == EventAppsAutoUpdateConfigured {
			t.Fatal("a change that did not happen was audited")
		}
	}
}
