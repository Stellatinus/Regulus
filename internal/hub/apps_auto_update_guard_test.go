package hub

import (
	"context"
	"errors"
	"testing"
)

func TestAppsAutoUpdateMandatoryNotificationGuard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	verified := false
	mgr := NewAppsAutoUpdateManager(AppsAutoUpdateHooks{
		HasVerifiedChannel: func(context.Context) (bool, error) {
			return verified, nil
		},
		InstallAutomation: func(context.Context, string, string, string) error {
			return nil
		},
	})

	if cfg := mgr.Get(); cfg.NotificationReady {
		t.Fatalf("expected NotificationReady=false before channel is verified")
	}

	_, err := mgr.Set(ctx, "admin", AppsAutoUpdateRequest{
		Apps:           []string{"immich"},
		Window:         "03:00",
		ConfirmInstall: true,
	})
	if !errors.Is(err, ErrAutoUpdateNotificationRequired) {
		t.Fatalf("expected ErrAutoUpdateNotificationRequired, got %v", err)
	}

	// Disabling (empty apps) is always allowed even without a channel.
	if _, err := mgr.Set(ctx, "admin", AppsAutoUpdateRequest{Apps: nil, Window: "03:00"}); err != nil {
		t.Fatalf("disabling should succeed without channel: %v", err)
	}

	// Once a verified channel exists, enabling succeeds.
	verified = true
	cfg, err := mgr.Set(ctx, "admin", AppsAutoUpdateRequest{
		Apps:           []string{"immich"},
		Window:         "03:00",
		ConfirmInstall: true,
	})
	if err != nil {
		t.Fatalf("expected Set to succeed with verified channel: %v", err)
	}
	if !cfg.NotificationReady || len(cfg.Apps) != 1 {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}
