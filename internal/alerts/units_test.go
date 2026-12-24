package alerts

import (
	"context"
	"errors"
	"testing"
	"time"
)

func hubUnitsCheck(units, command string) UnitsCheck {
	return UnitsCheck{Name: "hub", Units: units, Command: command, Version: "1.0.0"}
}

// Units an update left behind open an alert at once, with the names and the
// command; it resolves by itself once the units match, and says so.
func TestUnitsBehindOpenAtOnceAndResolveWhenTheUnitsMatch(t *testing.T) {
	h := newHarness(t)
	h.snap.Units = []UnitsCheck{hubUnitsCheck("regulus.service", "sh install.sh")}
	h.step(0)
	h.expect(Opened)
	a := h.alerts(StateOpen)
	if len(a) != 1 || a[0].Condition != UnitsBehind || a[0].Subject != "hub:units" || a[0].Severity != Warning ||
		a[0].Args["units"] != "regulus.service" || a[0].Args["command"] != "sh install.sh" {
		t.Fatalf("alerts = %+v", a)
	}
	h.snap.Units = []UnitsCheck{hubUnitsCheck("", "")}
	h.step(time.Second)
	h.step(2 * time.Minute)
	h.expect(Resolved)
	if got := h.alerts(StateResolved); len(got) != 1 || got[0].ResolveReason != ReasonRecovered || got[0].Args["command"] != "sh install.sh" {
		t.Fatalf("resolved = %+v", got)
	}
}

// A machine whose units are not known now (not connected, not reporting) keeps
// its alert.
func TestUnitsBehindStayWhileTheUnitsAreUnknown(t *testing.T) {
	h := newHarness(t)
	h.snap.Units = []UnitsCheck{hubUnitsCheck("regulus.service", "x")}
	h.step(0)
	h.expect(Opened)
	h.snap.Units = nil
	h.step(time.Hour)
	h.step(time.Hour)
	h.expect()
	if len(h.alerts(StateOpen)) != 1 {
		t.Fatal("the alert did not stay")
	}
}

// Other units, or another command, are another alert: the old one is closed as
// replaced, so its text and its dismissals stay with it.
func TestUnitsBehindThatChangeReplaceTheAlert(t *testing.T) {
	h := newHarness(t)
	h.snap.Units = []UnitsCheck{hubUnitsCheck("a.service", "one")}
	h.step(0)
	h.expect(Opened)
	h.snap.Units = []UnitsCheck{hubUnitsCheck("a.service, b.service", "one")}
	h.step(time.Second)
	h.expect(Resolved, Opened)
	old := h.alerts(StateResolved)
	now := h.alerts(StateOpen)
	if len(old) != 1 || old[0].ResolveReason != ReasonReplaced || len(now) != 1 || now[0].Args["units"] != "a.service, b.service" {
		t.Fatalf("old = %+v, now = %+v", old, now)
	}
}

// A dismissal is one administrator's: the alert stays open, and for the others
// nothing changes (the maintainer's decision of #690).
func TestDismissIsPerUser(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.snap.Units = []UnitsCheck{hubUnitsCheck("a.service", "one")}
	h.step(0)
	id := h.alerts(StateOpen)[0].ID
	a, err := h.e.Dismiss(ctx, id, "alice")
	if err != nil || a.State != StateOpen || a.DismissedAt == nil {
		t.Fatalf("dismiss = %+v, %v", a, err)
	}
	first := *a.DismissedAt
	h.now = h.now.Add(time.Hour)
	if a, err = h.e.Dismiss(ctx, id, "alice"); err != nil || !a.DismissedAt.Equal(first) {
		t.Fatalf("again = %+v, %v", a, err)
	}
	alice, _ := h.e.Dismissals(ctx, "alice")
	bob, _ := h.e.Dismissals(ctx, "bob")
	if len(alice) != 1 || len(bob) != 0 {
		t.Fatalf("alice = %v, bob = %v", alice, bob)
	}
	if _, err := h.e.Dismiss(ctx, 999, "alice"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown = %v", err)
	}
	h.snap.Units = []UnitsCheck{hubUnitsCheck("", "")}
	h.step(time.Second)
	h.step(2 * time.Minute)
	if _, err := h.e.Dismiss(ctx, id, "bob"); !errors.Is(err, ErrNotOpen) {
		t.Errorf("resolved = %v", err)
	}
}

// A stop an automation could not do opens an alert at once, and it resolves
// once the failure is no longer pending (#1169).
func TestRestoreFailureOpensAndResolves(t *testing.T) {
	h := newHarness(t)
	h.snap.RestoreFailures = []RestoreFailure{{ID: "k1", Automation: "a", Server: "local", Kind: "app", Name: "x"}}
	h.step(0)
	h.expect(Opened)
	h.snap.RestoreFailures = nil
	h.step(time.Second)
	h.step(2 * time.Minute)
	h.expect(Resolved)
}
