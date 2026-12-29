package hub

import (
	"testing"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

func TestDiskLifecycleEventsAndReports(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	t0 := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)

	// First seen on server-a
	if err := h.recordDisks(t.Context(), "server-a", []*agentv1.PhysicalDisk{sata("sda", "S1"), sata("sdb", "S2")}, t0); err != nil {
		t.Fatal(err)
	}
	// Move sda to server-b; sdb disappears on server-a
	if err := h.recordDisks(t.Context(), "server-a", []*agentv1.PhysicalDisk{sata("sda", "S1")}, t0.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := h.recordDisks(t.Context(), "server-b", []*agentv1.PhysicalDisk{sata("sda", "S1")}, t0.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}

	all, err := h.AllDisks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Disks) != 2 || all.Reports.TotalDisks != 2 || all.Reports.ActiveDisks != 1 || all.Reports.NotSeenDisks != 1 {
		t.Fatalf("all = %+v", all.Reports)
	}

	// Update metadata and retire S2
	price := int64(15000)
	retired := DiskStatusRetired
	pdate := "2024-01-01"
	if err := h.UpdateDiskLifecycle(t.Context(), "model-serial:st4000vn008|s2", "admin", DiskLifecycleUpdate{
		Status:       &retired,
		PurchaseDate: &pdate,
		PriceCents:   &price,
		Note:         "replaced in bay 2",
	}); err != nil {
		t.Fatal(err)
	}

	evs, err := h.DiskEvents(t.Context(), "model-serial:st4000vn008|s2")
	if err != nil || len(evs) < 3 {
		t.Fatalf("events = %+v, err=%v", evs, err)
	}
	if evs[0].Event != DiskStatusRetired || evs[0].Actor != "admin" {
		t.Errorf("latest event = %+v", evs[0])
	}

	all2, err := h.AllDisks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if all2.Reports.RetiredDisks != 1 || all2.Reports.TotalSpentCents != 15000 || all2.Reports.AvgLifetimeDays <= 0 {
		t.Fatalf("reports = %+v", all2.Reports)
	}
}
