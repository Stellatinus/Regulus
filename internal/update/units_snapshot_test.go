package update

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CodexCircle/Regulus/internal/hostsync"
)

func TestSnapshotAndRestoreUnits(t *testing.T) {
	stateDir := t.TempDir()
	unitDir := t.TempDir()

	orig := []byte("[Unit]\nDescription=orig\n")
	if err := os.WriteFile(filepath.Join(unitDir, "regulus-apt.service"), orig, 0o644); err != nil {
		t.Fatal(err)
	}
	adminCustom := []byte("[Unit]\nDescription=admin\n")
	if err := os.WriteFile(filepath.Join(unitDir, "custom.service"), adminCustom, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := snapshotUnits(stateDir, unitDir); err != nil {
		t.Fatal(err)
	}

	// Simulate failed update modifying regulus-apt.service and adding a new
	// host-sync-managed unit.
	if err := os.WriteFile(filepath.Join(unitDir, "regulus-apt.service"), hostsync.MarkUnit([]byte("new\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unitDir, "regulus-new.service"), hostsync.MarkUnit([]byte("added\n")), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := restoreUnits(stateDir, unitDir); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(filepath.Join(unitDir, "regulus-apt.service"))
	if err != nil || string(got) != string(orig) {
		t.Fatalf("restored unit = %q (%v), want %q", got, err, orig)
	}
	if _, err := os.Stat(filepath.Join(unitDir, "regulus-new.service")); !os.IsNotExist(err) {
		t.Fatalf("newly added host-sync unit should be removed on rollback, err=%v", err)
	}
	gotCustom, err := os.ReadFile(filepath.Join(unitDir, "custom.service"))
	if err != nil || string(gotCustom) != string(adminCustom) {
		t.Fatalf("unrelated unit touched: %q (%v)", gotCustom, err)
	}

	clearUnitsSnapshot(stateDir)
	if _, err := os.Stat(filepath.Join(stateDir, unitsSnapshotDir)); !os.IsNotExist(err) {
		t.Fatalf("units-snapshot should be removed, err=%v", err)
	}
}
