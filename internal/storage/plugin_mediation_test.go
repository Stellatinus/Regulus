package storage

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestPluginMediationCountersRateLimitedAuditAndCap(t *testing.T) {
	ctx := context.Background()
	db := openTestSQLite(t, "mediation")
	t0 := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	// Allowed call increments calls and does not trigger audit.
	auditNeeded, denied, err := RecordPluginAPICall(ctx, db, "mira", "notify.publish", true, t0)
	if err != nil {
		t.Fatal(err)
	}
	if auditNeeded || denied != 0 {
		t.Fatalf("unexpected auditNeeded=%v denied=%d", auditNeeded, denied)
	}

	// First denied call triggers audit.
	auditNeeded, denied, err = RecordPluginAPICall(ctx, db, "mira", "notify.publish", false, t0.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if !auditNeeded || denied != 1 {
		t.Fatalf("expected auditNeeded=true denied=1, got %v %d", auditNeeded, denied)
	}

	// Second denied call within the same hour does NOT trigger audit (SEC-12).
	auditNeeded, denied, err = RecordPluginAPICall(ctx, db, "mira", "notify.publish", false, t0.Add(30*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if auditNeeded || denied != 2 {
		t.Fatalf("expected auditNeeded=false denied=2, got %v %d", auditNeeded, denied)
	}

	// Denied call after >= 1 hour triggers audit again with updated count.
	auditNeeded, denied, err = RecordPluginAPICall(ctx, db, "mira", "notify.publish", false, t0.Add(62*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if !auditNeeded || denied != 3 {
		t.Fatalf("expected auditNeeded=true denied=3, got %v %d", auditNeeded, denied)
	}

	// Effect records cap at MaxPluginEffectsPerPlugin without evicting incumbents (ENG-6).
	var firstID string
	for i := 0; i < MaxPluginEffectsPerPlugin; i++ {
		eff, err := RecordPluginEffect(ctx, db, "mira", "notify.channel.create", fmt.Sprintf("chan-%d", i), "notify.channel.delete", t0.Add(time.Duration(i)*time.Second))
		if err != nil {
			t.Fatalf("RecordPluginEffect %d: %v", i, err)
		}
		if i == 0 {
			firstID = eff.ID
		}
	}
	if _, err := RecordPluginEffect(ctx, db, "mira", "notify.channel.create", "overflow", "notify.channel.delete", t0.Add(time.Hour)); !errors.Is(err, ErrPluginEffectsCapReached) {
		t.Fatalf("expected ErrPluginEffectsCapReached, got %v", err)
	}

	counters, effects, err := ListPluginMediation(ctx, db, "mira")
	if err != nil {
		t.Fatal(err)
	}
	if len(counters) != 1 || counters[0].Calls != 1 || counters[0].Denied != 3 {
		t.Fatalf("unexpected counters: %+v", counters)
	}
	if len(effects) != MaxPluginEffectsPerPlugin {
		t.Fatalf("expected %d effects, got %d", MaxPluginEffectsPerPlugin, len(effects))
	}
	if _, err := GetPluginEffect(ctx, db, "mira", firstID); err != nil {
		t.Fatalf("incumbent effect %s should not have been evicted: %v", firstID, err)
	}
	if err := DeletePluginEffect(ctx, db, "mira", firstID); err != nil {
		t.Fatal(err)
	}
	// Now there is room for one more.
	if _, err := RecordPluginEffect(ctx, db, "mira", "notify.channel.create", "replacement", "", t0.Add(2*time.Hour)); err != nil {
		t.Fatalf("expected room after delete: %v", err)
	}
}
