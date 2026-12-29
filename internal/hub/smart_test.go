package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

func smartDisk(device, serial string, hours int64, realloc int64) *agentv1.SmartDisk {
	return &agentv1.SmartDisk{
		Disk:   sata(device, serial),
		Status: "ok", Protocol: "ATA", Verdict: "passed", LogicalBlockSize: 512,
		Values: []*agentv1.SmartValue{
			{Metric: "power_on_hours", Source: "smartctl:power_on_time.hours", Raw: hours},
			{Metric: "reallocated_sectors", Source: "ata:5", Raw: realloc, Normalized: 100},
		},
	}
}

func smartOK(disks ...*agentv1.SmartDisk) *agentv1.SmartReport {
	return &agentv1.SmartReport{SmartVersion: 1, State: "ok", Disks: disks}
}

func recordSmart(t *testing.T, h *Hub, agent string, at time.Time, rep *agentv1.SmartReport) {
	t.Helper()
	if err := h.recordSmart(t.Context(), agent, rep, at); err != nil {
		t.Fatal(err)
	}
}

func TestAServerThatNeverReportedIsNotReported(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	got, err := h.AgentSmart(t.Context(), "old-agent")
	if err != nil || got.State != "not_reported" || len(got.Disks) != 0 || got.ReportedAt != nil {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestAServerWithoutTheGrantSaysWhyAndHasNoValues(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	recordSmart(t, h, "a", time.Now(), &agentv1.SmartReport{SmartVersion: 1, State: "not_granted", Message: "turn it on"})
	got, err := h.AgentSmart(t.Context(), "a")
	if err != nil || got.State != "not_granted" || got.Message != "turn it on" || len(got.Disks) != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestTheHistoryKeepsOneSampleAnIntervalAndFollowsAMovedDisk(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	// Readings every 15 minutes for 3 hours; the interval is one hour.
	for i := 0; i < 12; i++ {
		recordSmart(t, h, "server-a", t0.Add(time.Duration(i)*15*time.Minute+time.Duration(i)*time.Second), smartOK(smartDisk("sda", "ZA1", 100+int64(i), 0)))
	}
	a, _ := h.AgentSmart(t.Context(), "server-a")
	if a.State != "ok" || len(a.Disks) != 1 || !a.Disks[0].Current || a.Disks[0].Verdict != "passed" {
		t.Fatalf("server-a = %+v", a)
	}
	key := a.Disks[0].Key
	if strings.Contains(key, "sda") {
		t.Fatalf("the key %q contains the device name", key)
	}
	hist, found, err := h.DiskSmartHistory(t.Context(), key, t0.Add(-time.Hour), t0.Add(24*time.Hour), 500)
	if err != nil || !found || hist.Total != 3 {
		t.Fatalf("history = %+v, %v, %v", hist, found, err)
	}
	if hist.Points[0].Values["power_on_hours"] != 100 || hist.Sources["reallocated_sectors"] != "ata:5" || hist.Points[0].Normalized["reallocated_sectors"] != 100 {
		t.Fatalf("points = %+v sources %v", hist.Points, hist.Sources)
	}
	// The disk is moved to server-b as sdc: its history goes on under the
	// same key.
	recordSmart(t, h, "server-b", t0.Add(5*time.Hour), smartOK(smartDisk("sdc", "ZA1", 200, 4)))
	hist, _, _ = h.DiskSmartHistory(t.Context(), key, t0.Add(-time.Hour), t0.Add(24*time.Hour), 500)
	if hist.Total != 4 || hist.Agent != "server-b" || hist.Device != "sdc" || hist.Points[3].Values["reallocated_sectors"] != 4 {
		t.Fatalf("after the move: %+v", hist)
	}
}

func TestADiskWithoutSmartIsStoredWithoutValuesOrSamples(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	virt := &agentv1.SmartDisk{Disk: &agentv1.PhysicalDisk{Device: "vda", Model: "QEMU HARDDISK", Virtual: true}, Status: "no_smart", Message: "SMART support is: Unavailable"}
	recordSmart(t, h, "vm", time.Now(), smartOK(virt))
	got, _ := h.AgentSmart(t.Context(), "vm")
	if len(got.Disks) != 1 || got.Disks[0].Status != "no_smart" || len(got.Disks[0].Values) != 0 || !strings.HasPrefix(got.Disks[0].Key, "slot:vm:") {
		t.Fatalf("got %+v", got)
	}
	hist, found, _ := h.DiskSmartHistory(t.Context(), got.Disks[0].Key, time.Unix(0, 0), time.Now().Add(time.Hour), 500)
	if !found || hist.Total != 0 {
		t.Fatalf("history of a disk without SMART: %+v", hist)
	}
}

func TestPruneThinsOldSamplesToOneADayAndDropsExpiredOnes(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	old := now.Add(-100 * 24 * time.Hour).Truncate(24 * time.Hour)
	for i := 0; i < 8; i++ { // eight hourly readings of one old day
		recordSmart(t, h, "a", old.Add(time.Duration(i)*time.Hour), smartOK(smartDisk("sda", "Z1", int64(i), 0)))
	}
	recordSmart(t, h, "a", now.Add(-time.Hour), smartOK(smartDisk("sda", "Z1", 50, 0)))
	recordSmart(t, h, "a", now.Add(-11*365*24*time.Hour), smartOK(smartDisk("sda", "Z1", 1, 0))) // past the retention
	if err := h.pruneSmart(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	a, _ := h.AgentSmart(t.Context(), "a")
	hist, _, _ := h.DiskSmartHistory(t.Context(), a.Disks[0].Key, time.Unix(0, 0), now, 500)
	if hist.Total != 2 {
		t.Fatalf("total = %d: %+v", hist.Total, hist.Points)
	}
	if hist.Points[0].Values["power_on_hours"] != 7 {
		t.Fatalf("the newest sample of the day is kept: %+v", hist.Points[0])
	}
	// Running again changes nothing.
	if err := h.pruneSmart(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	if hist, _, _ = h.DiskSmartHistory(t.Context(), a.Disks[0].Key, time.Unix(0, 0), now, 500); hist.Total != 2 {
		t.Fatalf("second run: %d", hist.Total)
	}
}

func TestPickEvenly(t *testing.T) {
	t.Parallel()
	if got := pickEvenly(3, 5); len(got) != 3 {
		t.Fatalf("%v", got)
	}
	got := pickEvenly(1000, 10)
	if len(got) != 10 || got[0] != 0 || got[9] != 999 {
		t.Fatalf("%v", got)
	}
}

func TestSanitizeSmartBoundsAHostileReport(t *testing.T) {
	t.Parallel()
	rep := &agentv1.SmartReport{State: "ok\x1b[31m" + strings.Repeat("x", 100)}
	for i := 0; i < maxSmartDisks+3; i++ {
		d := &agentv1.SmartDisk{Status: "ok", Verdict: "PASSED!!", LogicalBlockSize: 1 << 30}
		for j := 0; j < maxSmartValues+3; j++ {
			d.Values = append(d.Values, &agentv1.SmartValue{Metric: strings.Repeat("m", 100), Source: "ata:\x005", Normalized: 999})
		}
		rep.Disks = append(rep.Disks, d)
	}
	if !sanitizeSmart(rep) {
		t.Fatal("not reported as cut")
	}
	d := rep.Disks[0]
	if len(rep.Disks) != maxSmartDisks || len(d.Values) != maxSmartValues || d.Verdict != "" || d.LogicalBlockSize != 0 || d.Disk == nil {
		t.Fatalf("not bounded: %d disks, %+v", len(rep.Disks), d)
	}
	if len(rep.State) > 32 || strings.ContainsRune(rep.State, 0x1b) || len(d.Values[0].Metric) > 40 || strings.ContainsRune(d.Values[0].Source, 0) || d.Values[0].Normalized != 0 {
		t.Fatalf("not cleaned: %q %+v", rep.State, d.Values[0])
	}
}

func TestDiskHealthNeedsInventoryReadAndIsAudited(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	recordSmart(t, h, "a", time.Now().Add(-time.Minute), smartOK(smartDisk("sda", "SECRET-SERIAL", 10, 0)))
	admin := newAPI(t, h, auth.RoleAdmin)
	rec := admin.do("GET", "/api/agents/a/smart", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("admin: %d %s", rec.Code, rec.Body)
	}
	var body SmartAgentJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.State != "ok" || len(body.Disks) != 1 {
		t.Fatalf("body %s %v", rec.Body, err)
	}
	q := url.Values{"key": {body.Disks[0].Key}, "points": {"100"}}
	rec = admin.do("GET", "/api/disks/smart/history?"+q.Encode(), nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"power_on_hours":10`) {
		t.Fatalf("history: %d %s", rec.Code, rec.Body)
	}
	for path, want := range map[string]int{
		"/api/disks/smart/history":                                                         http.StatusBadRequest,
		"/api/disks/smart/history?key=x&points=1":                                          http.StatusBadRequest,
		"/api/disks/smart/history?key=x&from=yesterday":                                    http.StatusBadRequest,
		"/api/disks/smart/history?key=wwn:none":                                            http.StatusNotFound,
		"/api/agents/nobody/smart":                                                         http.StatusOK,
		"/api/disks/smart/history?key=x&from=2030-01-01T00:00:00Z&to=2020-01-01T00:00:00Z": http.StatusBadRequest,
	} {
		if rec := admin.do("GET", path, nil); rec.Code != want {
			t.Errorf("%s: %d, want %d (%s)", path, rec.Code, want, rec.Body)
		}
	}
	entries, _ := h.auth.Audit(context.Background(), 100)
	var server, disk bool
	for _, e := range entries {
		if e.Event != auth.EventDiskHealthRead {
			continue
		}
		if strings.Contains(e.Detail+e.Target+e.Args["device"], "SECRET-SERIAL") {
			t.Errorf("the audit holds a serial number: %+v", e)
		}
		if e.Target == "a" && e.Args["what"] == "server" {
			server = true
		}
		if e.Target == "a" && e.Args["what"] == "disk" && e.Args["device"] == "sda" && e.Code == auth.CodeDiskHealthRead {
			disk = true
		}
	}
	if !server || !disk {
		t.Fatalf("reads not audited: %+v", entries)
	}
}

func TestAViewerCannotReadDiskHealth(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	recordSmart(t, h, "a", time.Now().Add(-time.Minute), smartOK(smartDisk("sda", "SECRET-SERIAL", 10, 0)))
	a, _ := h.AgentSmart(t.Context(), "a")
	viewer := newAPI(t, h, auth.RoleViewer)
	q := url.Values{"key": {a.Disks[0].Key}}
	for _, path := range []string{"/api/agents/a/smart", "/api/disks/smart/history?" + q.Encode()} {
		if rec := viewer.do("GET", path, nil); rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "SECRET") {
			t.Errorf("viewer %s: %d", path, rec.Code)
		}
	}
}

func TestASmartReportOverTheStreamIsStoredAndRateLimited(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	stream, _ := register(t, h, "a")
	send := func(hours int64) {
		if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Smart{Smart: smartOK(smartDisk("sda", "STREAM1", hours, 0))}}); err != nil {
			t.Fatal(err)
		}
	}
	send(1)
	waitFor(t, "the report is stored", func() bool {
		got, err := h.AgentSmart(t.Context(), "a")
		return err == nil && got.State == "ok" && len(got.Disks) == 1
	})
	send(2) // within a minute: dropped
	time.Sleep(200 * time.Millisecond)
	got, _ := h.AgentSmart(t.Context(), "a")
	if got.Disks[0].Values[0].Raw != 1 {
		t.Fatalf("a second report within a minute was kept: %+v", got.Disks[0].Values)
	}
}
