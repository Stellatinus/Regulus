package hub

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/notify"
	"github.com/CodexCircle/Regulus/internal/update"
)

func TestAppsAutoUpdateWarningAtomicInstallAndGuards(t *testing.T) {
	t.Parallel()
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

	// Default min_channel is stable: an alpha app is not auto-updated to a newer alpha/beta until stable.
	if cfg.MinChannel != "stable" {
		t.Fatalf("default MinChannel = %q, want stable", cfg.MinChannel)
	}
	if ok, _ := mgr.CheckCandidate(ctx, "system", AppAutoUpdateCandidate{
		AppID: "ntfy", CurrentVersion: "0.1.0-alpha.1", NewVersion: "0.2.0-beta.1",
		CurrentChannel: update.Alpha, NewChannel: update.Beta,
	}); ok {
		t.Fatal("beta candidate must be refused when min_channel is stable")
	}

	// Invalid min_channel is rejected; setting beta allows beta updates but still blocks alpha.
	if _, err := mgr.Set(ctx, "admin", AppsAutoUpdateRequest{
		Apps: []string{"ntfy"}, Window: "04:30", MinChannel: "nightly",
	}); !errors.Is(err, ErrAutoUpdateBadMinChannel) {
		t.Fatalf("invalid min_channel err = %v, want ErrAutoUpdateBadMinChannel", err)
	}
	cfgBeta, err := mgr.Set(ctx, "admin", AppsAutoUpdateRequest{
		Apps: []string{"ntfy"}, Window: "04:30", MinChannel: "beta",
	})
	if err != nil || cfgBeta.MinChannel != "beta" {
		t.Fatalf("set min_channel=beta failed: %+v err=%v", cfgBeta, err)
	}
	if ok, reason := mgr.CheckCandidate(ctx, "system", AppAutoUpdateCandidate{
		AppID: "ntfy", CurrentVersion: "0.1.0-alpha.1", NewVersion: "0.2.0-beta.1",
		CurrentChannel: update.Alpha, NewChannel: update.Beta,
	}); !ok {
		t.Fatalf("beta candidate refused with min_channel=beta: %s", reason)
	}
	if ok, _ := mgr.CheckCandidate(ctx, "system", AppAutoUpdateCandidate{
		AppID: "ntfy", CurrentVersion: "0.1.0-alpha.1", NewVersion: "0.2.0-alpha.2",
		CurrentChannel: update.Alpha, NewChannel: update.Alpha,
	}); ok {
		t.Fatal("alpha candidate must be refused when min_channel is beta")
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

// The hub wires InstallAutomation to h.automations, while a manager without
// InstallAutomation still fails closed with ErrAutoUpdateUnavailable.
func TestAppsAutoUpdateNotAvailableYet(t *testing.T) {
	t.Parallel()
	unwired := NewAppsAutoUpdateManager(AppsAutoUpdateHooks{})
	if _, err := unwired.Set(context.Background(), "admin", AppsAutoUpdateRequest{
		Apps: []string{"ntfy"}, Window: "03:00", ConfirmInstall: true,
	}); !errors.Is(err, ErrAutoUpdateUnavailable) {
		t.Fatalf("unwired Set err = %v, want ErrAutoUpdateUnavailable", err)
	}
	if cfg := unwired.Get(); cfg.Available || cfg.AutomationInstalled || len(cfg.Apps) != 0 {
		t.Fatalf("unwired state = %+v", cfg)
	}

	h := startRemoteHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	rec := admin.do(http.MethodPut, "/api/apps/auto-update", map[string]any{
		"apps": []string{"ntfy"}, "window": "03:00", "confirm_install": true,
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("PUT without verified channel = %d %s, want 409", rec.Code, rec.Body)
	}

	ch, err := h.notifyStore.Create(context.Background(), notify.Channel{
		Name: "ops", Kind: notify.KindWebhook, Enabled: true, Events: []string{notify.EventAlerts}, Language: notify.LangEN,
		Webhook: &notify.WebhookConfig{URL: "https://hooks.example.com/1"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.notifyStore.MarkVerified(context.Background(), ch.ID); err != nil {
		t.Fatal(err)
	}

	rec = admin.do(http.MethodPut, "/api/apps/auto-update", map[string]any{
		"apps": []string{"ntfy"}, "window": "03:00", "confirm_install": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s, want 200", rec.Code, rec.Body)
	}
	cfg := h.appsAutoUpdate.Get()
	if !cfg.Available || !cfg.AutomationInstalled || len(cfg.Apps) != 1 || cfg.Apps[0] != "ntfy" {
		t.Fatalf("wired state = %+v", cfg)
	}
}
