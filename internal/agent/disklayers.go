package agent

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// diskLayersVersion is the version of MetricsReport.disk_layers (#672).
const diskLayersVersion = 1

const (
	procMdstatPath    = "/proc/mdstat"
	procMountinfoPath = "/proc/self/mountinfo"
)

type statfsResult struct {
	sizeBytes   uint64
	freeBytes   uint64
	totalInodes uint64
	freeInodes  uint64
}

type layerStatfsFunc func(mountPoint string) (statfsResult, bool)

func layerStatfs(mountPoint string) (statfsResult, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(mountPoint, &st); err != nil {
		return statfsResult{}, false
	}
	bsize := uint64(st.Bsize)
	return statfsResult{
		sizeBytes:   st.Blocks * bsize,
		freeBytes:   st.Bavail * bsize,
		totalInodes: st.Files,
		freeInodes:  st.Ffree,
	}, true
}

// readDiskLayers collects block topology (disks, partitions, md RAID, dm/LVM,
// filesystems, mounts, and free space) without root privileges.
func readDiskLayers(sysBlock, mdstatPath, mountinfoPath string, statfs layerStatfsFunc) []*agentv1.BlockDevice {
	entries, err := os.ReadDir(sysBlock)
	if err != nil {
		return nil
	}
	if statfs == nil {
		statfs = layerStatfs
	}
	mdInfo := parseMdstat(mdstatPath)
	mounts := parseMountinfo(mountinfoPath, statfs)

	var out []*agentv1.BlockDevice
	byDevNum := map[string]*agentv1.BlockDevice{}
	byName := map[string]*agentv1.BlockDevice{}
	byDM := map[string]*agentv1.BlockDevice{}

	addDev := func(b *agentv1.BlockDevice, devDir string) {
		out = append(out, b)
		byName[b.Name] = b
		if devNum := readTrimmed(filepath.Join(devDir, "dev")); devNum != "" {
			byDevNum[devNum] = b
		}
		if b.DmName != "" {
			byDM[b.DmName] = b
		}
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, "ram") || strings.HasPrefix(name, "zram") || strings.HasPrefix(name, "loop") {
			continue
		}
		devDir := filepath.Join(sysBlock, name)
		kind := "disk"
		switch {
		case strings.HasPrefix(name, "md"):
			kind = "raid"
		case strings.HasPrefix(name, "dm-"):
			kind = "dm"
		}
		sizeSectors, _ := strconv.ParseUint(readTrimmed(filepath.Join(devDir, "size")), 10, 64)
		bd := &agentv1.BlockDevice{
			Name:           name,
			Kind:           kind,
			SizeBytes:      sizeSectors * 512,
			Slaves:         readDirNames(filepath.Join(devDir, "slaves")),
			Holders:        readDirNames(filepath.Join(devDir, "holders")),
			RaidRebuildPct: -1,
		}
		if kind == "dm" {
			bd.DmName = readTrimmed(filepath.Join(devDir, "dm", "name"))
		}
		if kind == "raid" {
			bd.RaidLevel = readTrimmed(filepath.Join(devDir, "md", "level"))
			bd.RaidState = readTrimmed(filepath.Join(devDir, "md", "array_state"))
			if deg := readTrimmed(filepath.Join(devDir, "md", "degraded")); deg != "" && deg != "0" {
				bd.RaidDegraded = true
			}
			if pct := parseSyncCompleted(readTrimmed(filepath.Join(devDir, "md", "sync_completed"))); pct >= 0 {
				bd.RaidRebuildPct = pct
			}
			if mi, ok := mdInfo[name]; ok {
				if bd.RaidLevel == "" {
					bd.RaidLevel = mi.level
				}
				if bd.RaidState == "" {
					bd.RaidState = mi.state
				}
				if mi.degraded {
					bd.RaidDegraded = true
				}
				if bd.RaidRebuildPct < 0 && mi.rebuildPct >= 0 {
					bd.RaidRebuildPct = mi.rebuildPct
				}
			}
		}
		addDev(bd, devDir)

		// Partitions under /sys/block/<name>/<name>*
		subEntries, err := os.ReadDir(devDir)
		if err != nil {
			continue
		}
		sort.Slice(subEntries, func(i, j int) bool { return subEntries[i].Name() < subEntries[j].Name() })
		for _, se := range subEntries {
			pName := se.Name()
			if !strings.HasPrefix(pName, name) || pName == name {
				continue
			}
			pDir := filepath.Join(devDir, pName)
			if _, err := os.Stat(filepath.Join(pDir, "partition")); err != nil {
				continue
			}
			pSectors, _ := strconv.ParseUint(readTrimmed(filepath.Join(pDir, "size")), 10, 64)
			pbd := &agentv1.BlockDevice{
				Name:           pName,
				Kind:           "part",
				Parent:         name,
				SizeBytes:      pSectors * 512,
				Holders:        readDirNames(filepath.Join(pDir, "holders")),
				RaidRebuildPct: -1,
			}
			addDev(pbd, pDir)
		}
	}

	for _, m := range mounts {
		var target *agentv1.BlockDevice
		if m.devNum != "" {
			target = byDevNum[m.devNum]
		}
		if target == nil && strings.HasPrefix(m.source, "/dev/mapper/") {
			target = byDM[strings.TrimPrefix(m.source, "/dev/mapper/")]
		}
		if target == nil && strings.HasPrefix(m.source, "/dev/") {
			target = byName[strings.TrimPrefix(m.source, "/dev/")]
		}
		if target != nil && target.MountPoint == "" {
			target.FsType = m.fsType
			target.MountPoint = m.mountPoint
			target.FsSizeBytes = m.stat.sizeBytes
			target.FsFreeBytes = m.stat.freeBytes
			target.FsTotalInodes = m.stat.totalInodes
			target.FsFreeInodes = m.stat.freeInodes
		}
	}
	return out
}

func readTrimmed(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readDirNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

func parseSyncCompleted(s string) int32 {
	if s == "" || s == "none" {
		return -1
	}
	parts := strings.Split(s, "/")
	if len(parts) != 2 {
		return -1
	}
	done, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	total, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err1 != nil || err2 != nil || total <= 0 {
		return -1
	}
	pct := int32((done * 100) / total)
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return pct
}

type mdstatEntry struct {
	level      string
	state      string
	degraded   bool
	rebuildPct int32
}

func parseMdstat(path string) map[string]mdstatEntry {
	out := map[string]mdstatEntry{}
	if path == "" {
		return out
	}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer func() { _ = f.Close() }()

	var cur string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "Personalities") || strings.HasPrefix(line, "unused") {
			cur = ""
			continue
		}
		if strings.Contains(line, " : ") {
			fields := strings.Fields(line)
			if len(fields) >= 4 && strings.HasPrefix(fields[0], "md") {
				cur = fields[0]
				e := mdstatEntry{state: fields[2], rebuildPct: -1}
				if strings.HasPrefix(fields[3], "raid") || fields[3] == "linear" {
					e.level = fields[3]
				}
				out[cur] = e
			}
			continue
		}
		if cur == "" {
			continue
		}
		e := out[cur]
		if idx := strings.LastIndex(line, "["); idx >= 0 {
			if end := strings.Index(line[idx:], "]"); end > 1 {
				bitmap := line[idx+1 : idx+end]
				if strings.Contains(bitmap, "_") {
					e.degraded = true
				}
			}
		}
		if strings.Contains(line, "recovery =") || strings.Contains(line, "resync =") || strings.Contains(line, "check =") {
			for _, tok := range strings.Fields(line) {
				if strings.HasSuffix(tok, "%") {
					if v, err := strconv.ParseFloat(strings.TrimSuffix(tok, "%"), 64); err == nil {
						e.rebuildPct = int32(v)
					}
					break
				}
			}
		}
		out[cur] = e
	}
	return out
}

type mountEntry struct {
	devNum     string
	mountPoint string
	fsType     string
	source     string
	stat       statfsResult
}

func parseMountinfo(path string, statfs layerStatfsFunc) []mountEntry {
	if path == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()

	var out []mountEntry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		sep := strings.Index(line, " - ")
		if sep < 0 {
			continue
		}
		left := strings.Fields(line[:sep])
		right := strings.Fields(line[sep+3:])
		if len(left) < 5 || len(right) < 2 {
			continue
		}
		mp := unescapeMount(left[4])
		fsType := right[0]
		source := right[1]
		if !strings.HasPrefix(source, "/dev/") {
			continue
		}
		st, _ := statfs(mp)
		out = append(out, mountEntry{
			devNum:     left[2],
			mountPoint: mp,
			fsType:     fsType,
			source:     source,
			stat:       st,
		})
	}
	return out
}
