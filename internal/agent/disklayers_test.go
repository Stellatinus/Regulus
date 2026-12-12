package agent

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFakeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadDiskLayersPartitionsRAIDDMAndMounts(t *testing.T) {
	root := t.TempDir()
	sys := filepath.Join(root, "sys", "block")

	// Physical disk sda with partition sda1 (mounted) and sda2 (in md0)
	writeFakeFile(t, filepath.Join(sys, "sda", "size"), "20971520\n") // 10 GiB
	writeFakeFile(t, filepath.Join(sys, "sda", "dev"), "8:0\n")
	writeFakeFile(t, filepath.Join(sys, "sda", "sda1", "partition"), "1\n")
	writeFakeFile(t, filepath.Join(sys, "sda", "sda1", "size"), "2097152\n") // 1 GiB
	writeFakeFile(t, filepath.Join(sys, "sda", "sda1", "dev"), "8:1\n")
	writeFakeFile(t, filepath.Join(sys, "sda", "sda2", "partition"), "2\n")
	writeFakeFile(t, filepath.Join(sys, "sda", "sda2", "size"), "16777216\n") // 8 GiB
	writeFakeFile(t, filepath.Join(sys, "sda", "sda2", "dev"), "8:2\n")
	writeFakeFile(t, filepath.Join(sys, "sda", "sda2", "holders", "md0"), "")

	// RAID array md0
	writeFakeFile(t, filepath.Join(sys, "md0", "size"), "16775168\n")
	writeFakeFile(t, filepath.Join(sys, "md0", "dev"), "9:0\n")
	writeFakeFile(t, filepath.Join(sys, "md0", "slaves", "sda2"), "")
	writeFakeFile(t, filepath.Join(sys, "md0", "holders", "dm-0"), "")
	writeFakeFile(t, filepath.Join(sys, "md0", "md", "level"), "raid1\n")
	writeFakeFile(t, filepath.Join(sys, "md0", "md", "array_state"), "active\n")
	writeFakeFile(t, filepath.Join(sys, "md0", "md", "degraded"), "1\n")
	writeFakeFile(t, filepath.Join(sys, "md0", "md", "sync_completed"), "50 / 100\n")

	// LVM / device-mapper dm-0
	writeFakeFile(t, filepath.Join(sys, "dm-0", "size"), "8388608\n")
	writeFakeFile(t, filepath.Join(sys, "dm-0", "dev"), "253:0\n")
	writeFakeFile(t, filepath.Join(sys, "dm-0", "dm", "name"), "vg0-root\n")
	writeFakeFile(t, filepath.Join(sys, "dm-0", "slaves", "md0"), "")

	mdstat := filepath.Join(root, "mdstat")
	writeFakeFile(t, mdstat, "Personalities : [raid1]\nmd0 : active raid1 sda2[0]\n      8387584 blocks [2/1] [U_]\n      [==>..................]  recovery = 50.0%\n")

	mountinfo := filepath.Join(root, "mountinfo")
	writeFakeFile(t, mountinfo, "22 1 8:1 / /boot rw,relatime - ext4 /dev/sda1 rw\n23 1 253:0 / / rw,relatime - ext4 /dev/mapper/vg0-root rw\n")

	statfs := func(mp string) (statfsResult, bool) {
		if mp == "/" {
			return statfsResult{sizeBytes: 4000, freeBytes: 1500, totalInodes: 100, freeInodes: 80}, true
		}
		if mp == "/boot" {
			return statfsResult{sizeBytes: 1000, freeBytes: 600, totalInodes: 50, freeInodes: 40}, true
		}
		return statfsResult{}, false
	}

	got := readDiskLayers(sys, mdstat, mountinfo, statfs)
	if len(got) != 5 {
		t.Fatalf("got %d devices, want 5: %+v", len(got), got)
	}
	byName := map[string]int{}
	for i, d := range got {
		byName[d.Name] = i
	}
	md := got[byName["md0"]]
	if md.Kind != "raid" || md.RaidLevel != "raid1" || !md.RaidDegraded || md.RaidRebuildPct != 50 {
		t.Fatalf("md0 = %+v", md)
	}
	dm := got[byName["dm-0"]]
	if dm.Kind != "dm" || dm.DmName != "vg0-root" || dm.MountPoint != "/" || dm.FsFreeBytes != 1500 {
		t.Fatalf("dm-0 = %+v", dm)
	}
	p1 := got[byName["sda1"]]
	if p1.Kind != "part" || p1.Parent != "sda" || p1.MountPoint != "/boot" || p1.FsFreeBytes != 600 {
		t.Fatalf("sda1 = %+v", p1)
	}
}
