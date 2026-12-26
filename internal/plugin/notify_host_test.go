package plugin

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	pluginv1 "github.com/Stellatinus/Regulus/sdk/gen/regulus/plugin/v1"
)

func TestManifestNotificationsValidation(t *testing.T) {
	base := Manifest{
		ID:      "disk-alert",
		Version: "0.1.0",
		Name:    "Disk Alert",
		API:     1,
		Components: Components{
			Hub: &Program{Command: "bin/disk-alert"},
		},
	}

	valid := base
	valid.Notifications = &NotificationsSpec{
		Permission: "disks.notify",
		MaxPerHour: 10,
		Categories: []string{"disk.health", "disk.smart"},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid manifest failed: %v", err)
	}

	badCat := base
	badCat.Notifications = &NotificationsSpec{
		Categories: []string{"Bad Category!"},
	}
	if err := badCat.Validate(); err == nil {
		t.Fatal("expected error for invalid category")
	}

	overLimit := base
	overLimit.Notifications = &NotificationsSpec{
		MaxPerHour: MaxPluginNotifyPerHour + 1,
		Categories: []string{"disk.health"},
	}
	if err := overLimit.Validate(); err == nil {
		t.Fatal("expected error for max_per_hour over cap")
	}
}

func TestHostNotifyServerEnforcesCategoryAndRateLimit(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	var relayed []string
	var dropped []string

	srv := NewHostNotifyServer(
		"disk-alert",
		&NotificationsSpec{
			MaxPerHour: 2,
			Categories: []string{"disk.health"},
		},
		func(_ context.Context, pluginID, title, body, severity, category string) (bool, string, bool) {
			relayed = append(relayed, pluginID+":"+category+":"+title)
			return true, "", false
		},
		func(_ context.Context, pluginID, reason, category string) {
			dropped = append(dropped, pluginID+":"+reason+":"+category)
		},
	)
	srv.now = func() time.Time { return now }

	// Undeclared category is denied and audited.
	resp, err := srv.Notify(context.Background(), &pluginv1.HostNotifyRequest{
		Title: "hi", Category: "other",
	})
	if err != nil || resp.GetAccepted() || resp.GetReason() != "denied" {
		t.Fatalf("expected denied, got %+v err=%v", resp, err)
	}

	// First two allowed notifications pass.
	for i := 0; i < 2; i++ {
		r, err := srv.Notify(context.Background(), &pluginv1.HostNotifyRequest{
			Title: "warn", Severity: "warning", Category: "disk.health",
		})
		if err != nil || !r.GetAccepted() {
			t.Fatalf("notify %d failed: %+v err=%v", i, r, err)
		}
	}

	// Third within the hour is dropped by host rate limit and audited.
	r3, err := srv.Notify(context.Background(), &pluginv1.HostNotifyRequest{
		Title: "flood", Severity: "warning", Category: "disk.health",
	})
	if err != nil || r3.GetAccepted() || r3.GetReason() != "rate_limit" {
		t.Fatalf("expected rate_limit, got %+v err=%v", r3, err)
	}

	// Advance 61 minutes: rate limit resets.
	now = now.Add(61 * time.Minute)
	r4, err := srv.Notify(context.Background(), &pluginv1.HostNotifyRequest{
		Title: "after", Severity: "info", Category: "disk.health",
	})
	if err != nil || !r4.GetAccepted() {
		t.Fatalf("expected accepted after window, got %+v err=%v", r4, err)
	}

	if len(relayed) != 3 {
		t.Fatalf("relayed = %v, want 3", relayed)
	}
	if len(dropped) != 2 {
		t.Fatalf("dropped = %v, want 2 (denied + rate_limit)", dropped)
	}

	// Verify ServeUnix starts and stops cleanly.
	ctx, cancel := context.WithCancel(context.Background())
	sock := filepath.Join(t.TempDir(), "host.sock")
	done := make(chan error, 1)
	go func() {
		done <- srv.ServeUnix(ctx, sock)
	}()
	time.Sleep(30 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("ServeUnix: %v", err)
	}
}
