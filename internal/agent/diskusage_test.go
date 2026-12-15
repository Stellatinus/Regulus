package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadDiskIOStatsAndDevMap(t *testing.T) {
	tmp := t.TempDir()
	sysBlock := filepath.Join(tmp, "sys", "block")

	// sda with partition sda1
	writeTestFile(t, filepath.Join(sysBlock, "sda", "size"), "204800\n")
	writeTestFile(t, filepath.Join(sysBlock, "sda", "dev"), "8:0\n")
	writeTestFile(t, filepath.Join(sysBlock, "sda", "device", "vendor"), "ATA\n")
	writeTestFile(t, filepath.Join(sysBlock, "sda", "device", "model"), "ST4000\n")
	writeTestFile(t, filepath.Join(sysBlock, "sda", "device", "serial"), "ZA1\n")
	writeTestFile(t, filepath.Join(sysBlock, "sda", "stat"), "10 0 100 0 20 0 400 0 0 0 0\n")
	writeTestFile(t, filepath.Join(sysBlock, "sda", "sda1", "dev"), "8:1\n")

	// sdb
	writeTestFile(t, filepath.Join(sysBlock, "sdb", "size"), "204800\n")
	writeTestFile(t, filepath.Join(sysBlock, "sdb", "dev"), "8:16\n")
	writeTestFile(t, filepath.Join(sysBlock, "sdb", "device", "model"), "ST4000\n")
	writeTestFile(t, filepath.Join(sysBlock, "sdb", "device", "serial"), "ZA2\n")
	writeTestFile(t, filepath.Join(sysBlock, "sdb", "stat"), "1 0 2 0 3 0 4 0 0 0 0\n")

	// dm-0 backed only by sda1 -> resolves to sda
	writeTestFile(t, filepath.Join(sysBlock, "dm-0", "dev"), "253:0\n")
	writeTestFile(t, filepath.Join(sysBlock, "dm-0", "slaves", "sda1", "dev"), "8:1\n")

	// md0 backed by sda1 and sdb -> ambiguous, must NOT resolve to a single disk
	writeTestFile(t, filepath.Join(sysBlock, "md0", "dev"), "9:0\n")
	writeTestFile(t, filepath.Join(sysBlock, "md0", "slaves", "sda1", "dev"), "8:1\n")
	writeTestFile(t, filepath.Join(sysBlock, "md0", "slaves", "sdb", "dev"), "8:16\n")

	phys := readPhysicalDisks(sysBlock, "")
	if len(phys) != 2 {
		t.Fatalf("got %d physical disks, want 2", len(phys))
	}
	stats := readDiskIOStats(sysBlock, phys)
	if len(stats) != 2 {
		t.Fatalf("got %d disk stats, want 2", len(stats))
	}
	if stats[0].GetDisk().GetDevice() != "sda" || stats[0].GetReadBytes() != 100*512 || stats[0].GetWriteBytes() != 400*512 || stats[0].GetReadIos() != 10 || stats[0].GetWriteIos() != 20 {
		t.Fatalf("unexpected sda stat: %+v", stats[0])
	}

	devMap := buildDevToDiskMap(sysBlock, phys)
	if devMap["8:0"].GetDevice() != "sda" || devMap["8:1"].GetDevice() != "sda" || devMap["253:0"].GetDevice() != "sda" {
		t.Fatalf("expected sda, sda1, dm-0 to map to sda: %+v", devMap)
	}
	if _, ok := devMap["9:0"]; ok {
		t.Fatalf("multi-disk md0 should not map to a single physical disk")
	}
}

func TestReadServiceIOStates(t *testing.T) {
	tmp := t.TempDir()
	cgRoot := filepath.Join(tmp, "cgroup")

	// 1. Unavailable when cgroup.controllers is missing or lacks io.
	writeTestFile(t, filepath.Join(cgRoot, "cgroup.controllers"), "cpu memory\n")
	state, svcs, _, _ := readServiceIO(cgRoot, nil)
	if state != "unavailable" || len(svcs) != 0 {
		t.Fatalf("got state=%q, want unavailable", state)
	}

	// 2. Not enabled when io controller exists but subtree_control lacks io and io.stat is empty.
	writeTestFile(t, filepath.Join(cgRoot, "cgroup.controllers"), "cpu io memory\n")
	writeTestFile(t, filepath.Join(cgRoot, "system.slice", "cgroup.subtree_control"), "cpu memory\n")
	writeTestFile(t, filepath.Join(cgRoot, "system.slice", "nginx.service", "io.stat"), "")
	state, _, _, units := readServiceIO(cgRoot, nil)
	if state != "not_enabled" || len(units) != 1 || units[0] != "nginx.service" {
		t.Fatalf("got state=%q units=%v, want not_enabled [nginx.service]", state, units)
	}

	// 3. Enabled and aggregates partitions onto physical disk.
	writeTestFile(t, filepath.Join(cgRoot, "system.slice", "cgroup.subtree_control"), "cpu io memory\n")
	writeTestFile(t, filepath.Join(cgRoot, "system.slice", "postgresql.service", "io.stat"),
		"8:0 rbytes=1000 wbytes=5000 rios=1 wios=5\n8:1 rbytes=500 wbytes=2500 rios=2 wios=3\n")
	devMap := map[string]*agentv1.PhysicalDisk{
		"8:0": {Device: "sda", Serial: "ZA1"},
		"8:1": {Device: "sda", Serial: "ZA1"},
	}
	state, svcs, trunc, _ := readServiceIO(cgRoot, devMap)
	if state != "ok" || trunc || len(svcs) != 1 {
		t.Fatalf("got state=%q trunc=%v len=%d, want ok false 1", state, trunc, len(svcs))
	}
	if svcs[0].GetUnit() != "postgresql.service" || len(svcs[0].GetEntries()) != 1 {
		t.Fatalf("unexpected service io: %+v", svcs[0])
	}
	e := svcs[0].GetEntries()[0]
	if e.GetDevice() != "sda" || e.GetReadBytes() != 1500 || e.GetWriteBytes() != 7500 {
		t.Fatalf("unexpected aggregated entry: %+v", e)
	}
}

func TestCollectDiskUsageSpace(t *testing.T) {
	tmp := t.TempDir()
	sysBlock := filepath.Join(tmp, "sys", "block")
	cgRoot := filepath.Join(tmp, "cgroup")
	unitDir := filepath.Join(tmp, "units")
	rootPrefix := filepath.Join(tmp, "rootfs")
	mountinfo := filepath.Join(tmp, "mountinfo")

	writeTestFile(t, filepath.Join(sysBlock, "sda", "size"), "204800\n")
	writeTestFile(t, filepath.Join(sysBlock, "sda", "dev"), "8:0\n")
	writeTestFile(t, filepath.Join(sysBlock, "sda", "stat"), "1 0 2 0 3 0 4 0 0 0 0\n")

	writeTestFile(t, filepath.Join(cgRoot, "cgroup.controllers"), "cpu io memory\n")
	writeTestFile(t, filepath.Join(cgRoot, "system.slice", "cgroup.subtree_control"), "io\n")
	writeTestFile(t, filepath.Join(cgRoot, "system.slice", "app.service", "io.stat"), "8:0 rbytes=10 wbytes=20 rios=1 wios=1\n")

	writeTestFile(t, filepath.Join(unitDir, "app.service"), "[Service]\nStateDirectory=myapp\nLogsDirectory=myapp\n")
	writeTestFile(t, filepath.Join(rootPrefix, "var", "lib", "myapp", "data.bin"), "1234567890")
	// /var/log/myapp intentionally missing -> not_found

	writeTestFile(t, mountinfo, "22 1 8:0 / / rw,relatime - ext4 /dev/sda rw\n")

	a := &agent{opts: Options{DiskUsage: DiskUsageOptions{
		Enabled:       true,
		SysBlock:      sysBlock,
		CgroupRoot:    cgRoot,
		UnitDirs:      []string{unitDir},
		MountinfoPath: mountinfo,
		RootPrefix:    rootPrefix,
	}}}

	var lastSpace []*agentv1.ServiceDiskSpace
	var lastSpaceAt time.Time
	var lastSpaceTrunc bool
	rep := a.collectDiskUsage(context.Background(), time.Now().UTC(), true, &lastSpace, &lastSpaceAt, &lastSpaceTrunc)
	if rep.GetUsageVersion() != diskUsageVersion || rep.GetCgroupIoState() != "ok" {
		t.Fatalf("unexpected report header: %+v", rep)
	}
	if len(rep.GetServicesSpace()) != 1 || len(rep.GetServicesSpace()[0].GetDirectories()) != 2 {
		t.Fatalf("expected 1 service with 2 dirs, got %+v", rep.GetServicesSpace())
	}
	dirs := rep.GetServicesSpace()[0].GetDirectories()
	var sawState, sawLogs bool
	for _, d := range dirs {
		if d.GetKind() == "state" {
			sawState = true
			if d.GetBytes() != 10 || d.GetStatus() != "ok" || d.GetFsType() != "ext4" || d.GetDevice() != "sda" {
				t.Fatalf("unexpected state dir: %+v", d)
			}
		}
		if d.GetKind() == "logs" {
			sawLogs = true
			if d.GetStatus() != "not_found" {
				t.Fatalf("expected not_found for missing log dir, got %+v", d)
			}
		}
	}
	if !sawState || !sawLogs {
		t.Fatalf("missing expected dirs: state=%v logs=%v", sawState, sawLogs)
	}
}
