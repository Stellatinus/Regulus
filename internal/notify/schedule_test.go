package notify

import (
	"testing"
	"time"
)

func TestResolveLocationFallback(t *testing.T) {
	if got := ResolveLocation("Europe/Rome", "UTC").String(); got != "Europe/Rome" {
		t.Fatalf("expected Europe/Rome, got %s", got)
	}
	if got := ResolveLocation("", "America/New_York").String(); got != "America/New_York" {
		t.Fatalf("expected America/New_York, got %s", got)
	}
	if got := ResolveLocation("Invalid/Zone", "").String(); got != "UTC" {
		t.Fatalf("expected UTC fallback, got %s", got)
	}
}

func TestInDailyWindowAndDST(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Skip("tzdata unavailable:", err)
	}

	// Cross-midnight quiet hours: 22:00 to 06:00 in Europe/Rome.
	if !IsQuiet(time.Date(2026, 6, 15, 23, 30, 0, 0, rome), "Europe/Rome", "UTC", "22:00", "06:00") {
		t.Fatal("23:30 should be quiet in 22:00-06:00")
	}
	if !IsQuiet(time.Date(2026, 6, 16, 5, 59, 0, 0, rome), "Europe/Rome", "UTC", "22:00", "06:00") {
		t.Fatal("05:59 should be quiet in 22:00-06:00")
	}
	if IsQuiet(time.Date(2026, 6, 16, 6, 0, 0, 0, rome), "Europe/Rome", "UTC", "22:00", "06:00") {
		t.Fatal("06:00 should not be quiet in 22:00-06:00")
	}

	// Spring-forward in Europe/Rome: 2026-03-29 02:00 CET -> 03:00 CEST.
	// Window 02:30-04:00: 02:30 does not exist, so it jumps to 03:00 CEST.
	beforeJump := time.Date(2026, 3, 29, 1, 59, 0, 0, rome)
	atJump := time.Date(2026, 3, 29, 3, 0, 0, 0, rome)
	if InDailyWindow(beforeJump, rome, "02:30", "04:00") {
		t.Fatal("01:59 CET should be before 02:30-04:00 window")
	}
	if !InDailyWindow(atJump, rome, "02:30", "04:00") {
		t.Fatal("03:00 CEST (first valid instant after skipped 02:30) should be inside 02:30-04:00")
	}

	// Fall-back in Europe/Rome: 2026-10-25 03:00 CEST -> 02:00 CET.
	// Ambiguous 02:30 uses the first occurrence (+02:00 CEST).
	// Window 02:30-03:30 starts at 02:30+02:00 (00:30 UTC) and ends at 03:30+01:00 (02:30 UTC).
	firstOcc := time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC)  // 02:30 CEST
	beforeFirst := time.Date(2026, 10, 25, 0, 29, 0, 0, time.UTC)
	if InDailyWindow(beforeFirst, rome, "02:30", "03:30") {
		t.Fatal("02:29 CEST should be before 02:30-03:30")
	}
	if !InDailyWindow(firstOcc, rome, "02:30", "03:30") {
		t.Fatal("first occurrence 02:30 CEST should be inside 02:30-03:30")
	}
}
