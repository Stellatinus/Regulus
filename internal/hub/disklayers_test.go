package hub

import (
	"testing"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

func TestBuildDiskLayersJSONLinksKeysAndComputesHonestFreeSpace(t *testing.T) {
	t.Parallel()
	disks := []DiskRecord{
		{Key: "wwn:1111", Device: "sda", Identifiable: true, Present: true, SizeBytes: 1000},
		{Key: "wwn:2222", Device: "sdb", Identifiable: true, Present: true, SizeBytes: 2000},
	}
	raw := []*agentv1.BlockDevice{
		{Name: "sda", Kind: "disk", SizeBytes: 1000},
		{Name: "sda1", Kind: "part", Parent: "sda", SizeBytes: 600, MountPoint: "/", FsType: "ext4", FsFreeBytes: 200},
		{Name: "sdb", Kind: "disk", SizeBytes: 2000},
		{Name: "sdb1", Kind: "part", Parent: "sdb", SizeBytes: 2000, Holders: []string{"md0"}},
		{Name: "md0", Kind: "raid", SizeBytes: 2000, Slaves: []string{"sdb1"}, RaidLevel: "raid1", RaidDegraded: true, RaidRebuildPct: 40},
	}
	res := buildDiskLayersJSON("n1", raw, disks)
	if len(res.Layers) != 5 {
		t.Fatalf("layers = %d, want 5", len(res.Layers))
	}
	if res.Layers[1].DiskKey != "wwn:1111" {
		t.Errorf("sda1 disk_key = %q, want wwn:1111", res.Layers[1].DiskKey)
	}
	// sda has 400 unallocated + 200 fs free = 600; sdb is in md0 so omitted.
	if len(res.FreeSpace) != 1 || res.FreeSpace[0].Key != "wwn:1111" || res.FreeSpace[0].FreeBytes != 600 {
		t.Fatalf("free_space = %+v", res.FreeSpace)
	}
}
