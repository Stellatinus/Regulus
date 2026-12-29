package hub

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/CodexCircle/Regulus/internal/auth"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

func TestDiskUsageOlderAgentIsNotReported(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	got, err := h.AgentDiskUsage(t.Context(), "old-agent")
	if err != nil || got.CgroupIOState != "not_reported" || len(got.Disks) != 0 || got.ReportedAt != nil {
		t.Fatalf("got %+v, err=%v", got, err)
	}
}

func TestDiskUsageHandlesRebootAndDiskMove(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	t0 := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)

	dA := sata("sda", "ZA1")
	rep1 := &agentv1.DiskUsageReport{
		UsageVersion:  1,
		BootId:        "boot-1",
		CgroupIoState: "ok",
		Disks: []*agentv1.DiskIOStat{
			{Disk: dA, ReadBytes: 100, WriteBytes: 1000, ReadIos: 1, WriteIos: 10},
		},
		ServicesIo: []*agentv1.ServiceDiskIO{
			{Unit: "postgres.service", Entries: []*agentv1.ServiceDiskIOEntry{{Device: "sda", Disk: dA, ReadBytes: 50, WriteBytes: 800}}},
		},
		SpaceCollectedAt: timestamppb.New(t0),
		ServicesSpace: []*agentv1.ServiceDiskSpace{
			{Unit: "postgres.service", Directories: []*agentv1.ServiceDirectorySpace{
				{Path: "/var/lib/postgresql", Kind: "state", MountPoint: "/", FsType: "ext4", Device: "sda", Bytes: 4096, Status: "ok"},
			}},
		},
	}
	if err := h.recordDiskUsage(t.Context(), "server-a", rep1, t0); err != nil {
		t.Fatal(err)
	}

	// Same boot, counters increase.
	rep2 := &agentv1.DiskUsageReport{
		UsageVersion:  1,
		BootId:        "boot-1",
		CgroupIoState: "ok",
		Disks: []*agentv1.DiskIOStat{
			{Disk: dA, ReadBytes: 300, WriteBytes: 2500, ReadIos: 3, WriteIos: 25},
		},
		ServicesIo: []*agentv1.ServiceDiskIO{
			{Unit: "postgres.service", Entries: []*agentv1.ServiceDiskIOEntry{{Device: "sda", Disk: dA, ReadBytes: 150, WriteBytes: 2000}}},
		},
	}
	if err := h.recordDiskUsage(t.Context(), "server-a", rep2, t0.Add(20*time.Minute)); err != nil {
		t.Fatal(err)
	}

	// Reboot: boot-2 resets counters to 300 write bytes.
	rep3 := &agentv1.DiskUsageReport{
		UsageVersion:  1,
		BootId:        "boot-2",
		CgroupIoState: "ok",
		Disks: []*agentv1.DiskIOStat{
			{Disk: dA, ReadBytes: 50, WriteBytes: 300, ReadIos: 1, WriteIos: 5},
		},
		ServicesIo: []*agentv1.ServiceDiskIO{
			{Unit: "postgres.service", Entries: []*agentv1.ServiceDiskIOEntry{{Device: "sda", Disk: dA, ReadBytes: 20, WriteBytes: 250}}},
		},
	}
	if err := h.recordDiskUsage(t.Context(), "server-a", rep3, t0.Add(40*time.Minute)); err != nil {
		t.Fatal(err)
	}

	got, err := h.AgentDiskUsage(t.Context(), "server-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Disks) != 1 || got.Disks[0].WriteBytes != 2800 || got.Disks[0].ReadBytes != 350 {
		t.Fatalf("expected cumulative 350 read / 2800 write after reboot, got %+v", got.Disks)
	}
	if len(got.ServicesIO) != 1 || got.ServicesIO[0].WriteBytes != 2250 {
		t.Fatalf("expected service cumulative 2250 write, got %+v", got.ServicesIO)
	}
	if len(got.ServicesSpace) != 1 || got.ServicesSpace[0].Bytes != 4096 {
		t.Fatalf("unexpected services_space: %+v", got.ServicesSpace)
	}

	// Disk moves to server-b as sdc: cumulative history follows identity key.
	dB := sata("sdc", "ZA1")
	rep4 := &agentv1.DiskUsageReport{
		UsageVersion:  1,
		BootId:        "boot-b1",
		CgroupIoState: "not_enabled",
		Disks: []*agentv1.DiskIOStat{
			{Disk: dB, ReadBytes: 100, WriteBytes: 200},
		},
	}
	if err := h.recordDiskUsage(t.Context(), "server-b", rep4, t0.Add(60*time.Minute)); err != nil {
		t.Fatal(err)
	}
	key := got.Disks[0].Key
	hist, found, err := h.DiskIOHistory(t.Context(), key, t0.Add(-time.Minute), time.Now().UTC(), 100)
	if err != nil || !found || hist.Source != "kernel" || len(hist.Points) != 4 {
		t.Fatalf("unexpected kernel history: found=%v source=%s len=%d err=%v", found, hist.Source, len(hist.Points), err)
	}
	if hist.Points[len(hist.Points)-1].WriteBytes != 3000 {
		t.Fatalf("expected 3000 cumulative write bytes after move, got %d", hist.Points[len(hist.Points)-1].WriteBytes)
	}
}

func TestDiskIOHistoryPrefersSmartWhenAvailable(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	t0 := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	d := sata("sda", "SMART1")

	if err := h.recordDiskUsage(t.Context(), "a", &agentv1.DiskUsageReport{
		UsageVersion: 1, BootId: "b1", CgroupIoState: "ok",
		Disks: []*agentv1.DiskIOStat{{Disk: d, WriteBytes: 999}},
	}, t0); err != nil {
		t.Fatal(err)
	}
	sd := smartDisk("sda", "SMART1", 100, 0)
	sd.Values = append(sd.Values, &agentv1.SmartValue{Metric: "lbas_written", Source: "ata:241", Raw: 1000})
	recordSmart(t, h, "a", t0, smartOK(sd))

	got, err := h.AgentDiskUsage(t.Context(), "a")
	if err != nil || len(got.Disks) != 1 {
		t.Fatalf("got %+v, err=%v", got, err)
	}
	hist, found, err := h.DiskIOHistory(t.Context(), got.Disks[0].Key, t0.Add(-time.Minute), time.Now().UTC(), 100)
	if err != nil || !found || hist.Source != "smart" || len(hist.Points) != 1 {
		t.Fatalf("expected smart source, got found=%v source=%s len=%d err=%v", found, hist.Source, len(hist.Points), err)
	}
	if hist.Points[0].WriteBytes != 1000*512 {
		t.Fatalf("expected 512000 bytes from lbas_written, got %d", hist.Points[0].WriteBytes)
	}
}

func TestDiskUsageHTTPPermissionsAndAudit(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	t0 := time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Second)
	d := sata("sda", "SECRET-IO")
	if err := h.recordDiskUsage(t.Context(), "a", &agentv1.DiskUsageReport{
		UsageVersion: 1, BootId: "b1", CgroupIoState: "ok",
		Disks:      []*agentv1.DiskIOStat{{Disk: d, WriteBytes: 500}},
		ServicesIo: []*agentv1.ServiceDiskIO{{Unit: "db.service", Entries: []*agentv1.ServiceDiskIOEntry{{Device: "sda", Disk: d, WriteBytes: 400}}}},
	}, t0); err != nil {
		t.Fatal(err)
	}

	got, _ := h.AgentDiskUsage(t.Context(), "a")
	q := url.Values{"key": {got.Disks[0].Key}}

	viewer := newAPI(t, h, auth.RoleViewer)
	for _, path := range []string{"/api/agents/a/disk-usage", "/api/disks/io/history?" + q.Encode(), "/api/disks/usage/ranking?period=24h"} {
		if rec := viewer.do("GET", path, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("viewer %s = %d, want 403", path, rec.Code)
		}
	}

	h2 := startHub(t)
	if err := h2.recordDiskUsage(t.Context(), "a", &agentv1.DiskUsageReport{
		UsageVersion: 1, BootId: "b1", CgroupIoState: "ok",
		Disks:      []*agentv1.DiskIOStat{{Disk: d, WriteBytes: 500}},
		ServicesIo: []*agentv1.ServiceDiskIO{{Unit: "db.service", Entries: []*agentv1.ServiceDiskIOEntry{{Device: "sda", Disk: d, WriteBytes: 400}}}},
	}, t0); err != nil {
		t.Fatal(err)
	}
	admin := newAPI(t, h2, auth.RoleAdmin)
	for _, path := range []string{"/api/agents/a/disk-usage", "/api/disks/io/history?" + q.Encode(), "/api/disks/usage/ranking?period=24h"} {
		if rec := admin.do("GET", path, nil); rec.Code != http.StatusOK {
			t.Fatalf("admin %s = %d: %s", path, rec.Code, rec.Body.String())
		}
	}

	events, err := h2.auth.Audit(t.Context(), 50)
	if err != nil {
		t.Fatal(err)
	}
	var reads int
	for _, e := range events {
		if e.Event == auth.EventDiskUsageRead {
			reads++
			if strings.Contains(e.Detail, "SECRET-IO") {
				t.Fatalf("audit detail leaked serial: %q", e.Detail)
			}
		}
	}
	if reads != 3 {
		t.Fatalf("got %d disk_usage_read audit events, want 3", reads)
	}
}
