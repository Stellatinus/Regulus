package agent

import (
	"bufio"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// diskUsageVersion is the version of DiskUsageReport (#151, docs/disk-usage.md).
const diskUsageVersion = 1

const (
	defaultBootIDPath        = "/proc/sys/kernel/random/boot_id"
	defaultDiskUsageInterval = 1 * time.Minute
	defaultDiskSpaceInterval = 1 * time.Hour

	maxUsageDisks        = 256
	maxIOServices        = 128
	maxDisksPerService   = 32
	maxSpaceServices     = 128
	maxDirsPerService    = 16
	maxWalkEntriesPerDir = 50000
	maxWalkDuration      = 5 * time.Second
)

// DiskUsageOptions configures per-disk kernel I/O counters, per-service cgroup
// v2 I/O accounting, and approximate service directory space (#151).
// Disabled only when ExplicitlyOff is true; enabled by default for agents.
type DiskUsageOptions struct {
	Enabled       bool
	Interval      time.Duration
	SpaceInterval time.Duration
	SysBlock      string
	UdevData      string
	BootIDPath    string
	CgroupRoot    string
	UnitDirs      []string
	MountinfoPath string
	// RootPrefix is prepended to /var/lib, /var/log, /var/cache, /etc in tests.
	RootPrefix string
}

func (o DiskUsageOptions) on() bool { return o.Enabled }

func (a *agent) diskUsageSnapshot() *agentv1.DiskUsageReport {
	a.diskUsageMu.Lock()
	defer a.diskUsageMu.Unlock()
	return a.diskUsageCur
}

func (a *agent) sendDiskUsage(stream agentv1.AgentService_ConnectClient) error {
	rep := a.diskUsageSnapshot()
	if rep == nil {
		return nil
	}
	return stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_DiskUsage{DiskUsage: rep}})
}

// watchDiskUsage periodically collects disk I/O counters and cgroup v2 service
// I/O, and less frequently walks declared service directories for space usage.
func (a *agent) watchDiskUsage(ctx context.Context) {
	o := a.opts.DiskUsage
	every := durOr(o.Interval, defaultDiskUsageInterval)
	spaceEvery := durOr(o.SpaceInterval, defaultDiskSpaceInterval)

	var lastSpace []*agentv1.ServiceDiskSpace
	var lastSpaceAt time.Time
	var lastSpaceTruncated bool

	for {
		now := time.Now().UTC()
		needSpace := lastSpaceAt.IsZero() || now.Sub(lastSpaceAt) >= spaceEvery
		rep := a.collectDiskUsage(ctx, now, needSpace, &lastSpace, &lastSpaceAt, &lastSpaceTruncated)
		if ctx.Err() != nil {
			return
		}
		a.diskUsageMu.Lock()
		a.diskUsageCur = rep
		a.diskUsageMu.Unlock()
		select {
		case a.diskUsageChanged <- struct{}{}:
		default:
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

func (a *agent) collectDiskUsage(
	ctx context.Context,
	now time.Time,
	needSpace bool,
	lastSpace *[]*agentv1.ServiceDiskSpace,
	lastSpaceAt *time.Time,
	lastSpaceTruncated *bool,
) *agentv1.DiskUsageReport {
	o := a.opts.DiskUsage
	sysBlock := strOr(o.SysBlock, sysBlockDir)
	udevData := strOr(o.UdevData, udevDataDir)
	bootIDPath := strOr(o.BootIDPath, defaultBootIDPath)
	cgRoot := strOr(o.CgroupRoot, cgroupRoot)
	mountinfoPath := strOr(o.MountinfoPath, procMountinfoPath)
	unitDirs := o.UnitDirs
	if unitDirs == nil {
		unitDirs = defaultUnitDirs
	}

	physDisks := readPhysicalDisks(sysBlock, udevData)
	if len(physDisks) > maxUsageDisks {
		physDisks = physDisks[:maxUsageDisks]
	}
	diskByName := make(map[string]*agentv1.PhysicalDisk, len(physDisks))
	for _, d := range physDisks {
		diskByName[d.Device] = d
	}

	devMap := buildDevToDiskMap(sysBlock, physDisks)
	diskStats := readDiskIOStats(sysBlock, physDisks)
	cgState, svcIO, ioTruncated, activeUnits := readServiceIO(cgRoot, devMap)

	if needSpace {
		sp, spTrunc := readServiceSpace(ctx, unitDirs, activeUnits, o.RootPrefix, mountinfoPath, devMap, diskByName)
		*lastSpace = sp
		*lastSpaceAt = now
		*lastSpaceTruncated = spTrunc
	}

	rep := &agentv1.DiskUsageReport{
		UsageVersion:           diskUsageVersion,
		CollectedAt:            timestamppb.New(now),
		BootId:                 readTrim(bootIDPath),
		Disks:                  diskStats,
		CgroupIoState:          cgState,
		ServicesIo:             svcIO,
		ServicesIoTruncated:    ioTruncated,
		ServicesSpace:          *lastSpace,
		ServicesSpaceTruncated: *lastSpaceTruncated,
	}
	if !lastSpaceAt.IsZero() {
		rep.SpaceCollectedAt = timestamppb.New(*lastSpaceAt)
	}
	return rep
}

func strOr(s, fallback string) string {
	if s != "" {
		return s
	}
	return fallback
}

// readDiskIOStats reads monotonic-since-boot I/O counters from
// /sys/block/<dev>/stat for each physical disk.
func readDiskIOStats(sysBlock string, physDisks []*agentv1.PhysicalDisk) []*agentv1.DiskIOStat {
	var out []*agentv1.DiskIOStat
	for _, d := range physDisks {
		raw := readTrim(filepath.Join(sysBlock, d.Device, "stat"))
		if raw == "" {
			continue
		}
		fields := strings.Fields(raw)
		if len(fields) < 7 {
			continue
		}
		readIOs, err1 := strconv.ParseUint(fields[0], 10, 64)
		readSectors, err2 := strconv.ParseUint(fields[2], 10, 64)
		writeIOs, err3 := strconv.ParseUint(fields[4], 10, 64)
		writeSectors, err4 := strconv.ParseUint(fields[6], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
			continue
		}
		out = append(out, &agentv1.DiskIOStat{
			Disk:       d,
			ReadBytes:  readSectors * 512,
			WriteBytes: writeSectors * 512,
			ReadIos:    readIOs,
			WriteIos:   writeIOs,
		})
	}
	return out
}

// buildDevToDiskMap maps kernel major:minor numbers (e.g. "8:0", "8:1") to
// their physical disk. Partitions inherit their parent disk. Single-disk dm/md
// devices are mapped if all their slaves belong to one physical disk.
func buildDevToDiskMap(sysBlock string, physDisks []*agentv1.PhysicalDisk) map[string]*agentv1.PhysicalDisk {
	m := make(map[string]*agentv1.PhysicalDisk)
	diskByName := make(map[string]*agentv1.PhysicalDisk, len(physDisks))
	for _, d := range physDisks {
		diskByName[d.Device] = d
		devDir := filepath.Join(sysBlock, d.Device)
		if majMin := readTrim(filepath.Join(devDir, "dev")); majMin != "" {
			m[majMin] = d
		}
		entries, err := os.ReadDir(devDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || !strings.HasPrefix(e.Name(), d.Device) {
				continue
			}
			if majMin := readTrim(filepath.Join(devDir, e.Name(), "dev")); majMin != "" {
				m[majMin] = d
			}
		}
	}

	// Resolve single-disk dm-* or md* devices via slaves/.
	entries, err := os.ReadDir(sysBlock)
	if err != nil {
		return m
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "dm-") && !strings.HasPrefix(name, "md") {
			continue
		}
		majMin := readTrim(filepath.Join(sysBlock, name, "dev"))
		if majMin == "" {
			continue
		}
		slavesDir := filepath.Join(sysBlock, name, "slaves")
		slaves, err := os.ReadDir(slavesDir)
		if err != nil || len(slaves) == 0 {
			continue
		}
		var single *agentv1.PhysicalDisk
		ambiguous := false
		for _, sl := range slaves {
			slName := sl.Name()
			if d, ok := diskByName[slName]; ok {
				if single == nil {
					single = d
				} else if single.Device != d.Device {
					ambiguous = true
					break
				}
				continue
			}
			// Partition slave: look up its dev number in m.
			slMajMin := readTrim(filepath.Join(slavesDir, slName, "dev"))
			if d, ok := m[slMajMin]; ok {
				if single == nil {
					single = d
				} else if single.Device != d.Device {
					ambiguous = true
					break
				}
			} else {
				ambiguous = true
				break
			}
		}
		if !ambiguous && single != nil {
			m[majMin] = single
		}
	}
	return m
}

// readServiceIO reads cgroup v2 io.stat for systemd services under
// <cgroupRoot>/system.slice/*.service.
func readServiceIO(cgRoot string, devMap map[string]*agentv1.PhysicalDisk) (state string, services []*agentv1.ServiceDiskIO, truncated bool, activeUnits []string) {
	controllers := readTrim(filepath.Join(cgRoot, "cgroup.controllers"))
	if controllers == "" || !containsToken(controllers, "io") {
		return "unavailable", nil, false, nil
	}

	sliceDir := filepath.Join(cgRoot, "system.slice")
	entries, err := os.ReadDir(sliceDir)
	if err != nil {
		return "unavailable", nil, false, nil
	}

	subtree := readTrim(filepath.Join(sliceDir, "cgroup.subtree_control"))
	subtreeHasIO := containsToken(subtree, "io")

	var anyIO bool
	for _, e := range entries {
		if !e.IsDir() || !strings.HasSuffix(e.Name(), ".service") {
			continue
		}
		unit := e.Name()
		activeUnits = append(activeUnits, unit)

		ioRaw := readTrim(filepath.Join(sliceDir, unit, "io.stat"))
		if ioRaw == "" {
			continue
		}
		parsed := parseIOStat(ioRaw, devMap)
		if len(parsed) == 0 {
			continue
		}
		anyIO = true
		if len(parsed) > maxDisksPerService {
			parsed = parsed[:maxDisksPerService]
		}
		services = append(services, &agentv1.ServiceDiskIO{
			Unit:    unit,
			Entries: parsed,
		})
	}
	sort.Strings(activeUnits)

	if !anyIO && !subtreeHasIO {
		return "not_enabled", nil, false, activeUnits
	}

	sort.Slice(services, func(i, j int) bool {
		ti := totalServiceIOBytes(services[i])
		tj := totalServiceIOBytes(services[j])
		if ti != tj {
			return ti > tj
		}
		return services[i].Unit < services[j].Unit
	})
	if len(services) > maxIOServices {
		services = services[:maxIOServices]
		truncated = true
	}
	return "ok", services, truncated, activeUnits
}

func totalServiceIOBytes(s *agentv1.ServiceDiskIO) uint64 {
	var sum uint64
	for _, e := range s.Entries {
		sum += e.ReadBytes + e.WriteBytes
	}
	return sum
}

func containsToken(s, tok string) bool {
	for _, f := range strings.Fields(s) {
		if f == tok {
			return true
		}
	}
	return false
}

func parseIOStat(raw string, devMap map[string]*agentv1.PhysicalDisk) []*agentv1.ServiceDiskIOEntry {
	byDevice := make(map[string]*agentv1.ServiceDiskIOEntry)
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		majMin := fields[0]
		var rbytes, wbytes, rios, wios uint64
		for _, kv := range fields[1:] {
			k, v, ok := strings.Cut(kv, "=")
			if !ok {
				continue
			}
			n, err := strconv.ParseUint(v, 10, 64)
			if err != nil {
				continue
			}
			switch k {
			case "rbytes":
				rbytes = n
			case "wbytes":
				wbytes = n
			case "rios":
				rios = n
			case "wios":
				wios = n
			}
		}
		if rbytes == 0 && wbytes == 0 && rios == 0 && wios == 0 {
			continue
		}
		devName := majMin
		var phys *agentv1.PhysicalDisk
		if d, ok := devMap[majMin]; ok && d != nil {
			devName = d.Device
			phys = d
		}
		cur, ok := byDevice[devName]
		if !ok {
			cur = &agentv1.ServiceDiskIOEntry{Device: devName, Disk: phys}
			byDevice[devName] = cur
		}
		cur.ReadBytes += rbytes
		cur.WriteBytes += wbytes
		cur.ReadIos += rios
		cur.WriteIos += wios
	}
	out := make([]*agentv1.ServiceDiskIOEntry, 0, len(byDevice))
	for _, e := range byDevice {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].WriteBytes != out[j].WriteBytes {
			return out[i].WriteBytes > out[j].WriteBytes
		}
		return out[i].Device < out[j].Device
	})
	return out
}

// readServiceSpace discovers declared data directories in systemd unit files
// for active services and computes their approximate sizes at low priority.
func readServiceSpace(
	ctx context.Context,
	unitDirs []string,
	activeUnits []string,
	rootPrefix string,
	mountinfoPath string,
	devMap map[string]*agentv1.PhysicalDisk,
	diskByName map[string]*agentv1.PhysicalDisk,
) ([]*agentv1.ServiceDiskSpace, bool) {
	if len(activeUnits) == 0 {
		return nil, false
	}
	mounts := parseMountinfo(mountinfoPath, func(string) (statfsResult, bool) { return statfsResult{}, true })
	// Sort mounts by longest mountPoint first for prefix matching.
	sort.Slice(mounts, func(i, j int) bool {
		return len(mounts[i].mountPoint) > len(mounts[j].mountPoint)
	})

	deadline := time.Now().Add(maxWalkDuration)
	var out []*agentv1.ServiceDiskSpace
	truncated := false

	for _, unit := range activeUnits {
		if ctx.Err() != nil {
			break
		}
		dirs := findUnitDirectories(unitDirs, unit, rootPrefix)
		if len(dirs) == 0 {
			continue
		}
		if len(dirs) > maxDirsPerService {
			dirs = dirs[:maxDirsPerService]
		}
		var measured []*agentv1.ServiceDirectorySpace
		for _, d := range dirs {
			if ctx.Err() != nil {
				break
			}
			mp, fsType, devName := matchMount(d.path, mounts, devMap, diskByName)
			sz, status := dirSizeBounded(ctx, d.path, deadline)
			measured = append(measured, &agentv1.ServiceDirectorySpace{
				Path:       d.path,
				Kind:       d.kind,
				MountPoint: mp,
				FsType:     fsType,
				Device:     devName,
				Bytes:      sz,
				Status:     status,
			})
		}
		if len(measured) > 0 {
			out = append(out, &agentv1.ServiceDiskSpace{
				Unit:        unit,
				Directories: measured,
			})
		}
		if len(out) >= maxSpaceServices {
			truncated = true
			break
		}
	}

	sort.Slice(out, func(i, j int) bool {
		si := totalServiceSpaceBytes(out[i])
		sj := totalServiceSpaceBytes(out[j])
		if si != sj {
			return si > sj
		}
		return out[i].Unit < out[j].Unit
	})
	return out, truncated
}

func totalServiceSpaceBytes(s *agentv1.ServiceDiskSpace) uint64 {
	var sum uint64
	for _, d := range s.Directories {
		sum += d.Bytes
	}
	return sum
}

type declaredDir struct {
	kind string
	path string
}

func findUnitDirectories(unitDirs []string, unit, rootPrefix string) []declaredDir {
	seen := make(map[string]struct{})
	var out []declaredDir
	add := func(kind, p string) {
		p = filepath.Clean(p)
		if !filepath.IsAbs(p) {
			return
		}
		if rootPrefix != "" {
			p = filepath.Join(rootPrefix, p)
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		out = append(out, declaredDir{kind: kind, path: p})
	}

	parseFile := func(path string) {
		f, err := os.Open(path)
		if err != nil {
			return
		}
		defer func() { _ = f.Close() }()
		sc := bufio.NewScanner(f)
		inService := false
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
				continue
			}
			if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
				inService = strings.EqualFold(line, "[Service]")
				continue
			}
			if !inService {
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			k = strings.TrimSpace(k)
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			switch k {
			case "StateDirectory":
				for _, tok := range strings.Fields(v) {
					if rel := cleanSystemdRel(tok); rel != "" {
						add("state", filepath.Join("/var/lib", rel))
					}
				}
			case "LogsDirectory":
				for _, tok := range strings.Fields(v) {
					if rel := cleanSystemdRel(tok); rel != "" {
						add("logs", filepath.Join("/var/log", rel))
					}
				}
			case "CacheDirectory":
				for _, tok := range strings.Fields(v) {
					if rel := cleanSystemdRel(tok); rel != "" {
						add("cache", filepath.Join("/var/cache", rel))
					}
				}
			case "ConfigurationDirectory":
				for _, tok := range strings.Fields(v) {
					if rel := cleanSystemdRel(tok); rel != "" {
						add("configuration", filepath.Join("/etc", rel))
					}
				}
			case "WorkingDirectory":
				tok := strings.TrimPrefix(v, "-")
				if filepath.IsAbs(tok) {
					add("working", tok)
				}
			case "ReadWritePaths":
				for _, tok := range strings.Fields(v) {
					tok = strings.TrimPrefix(tok, "-")
					if filepath.IsAbs(tok) {
						add("read_write", tok)
					}
				}
			}
		}
	}

	// Read unit file from the first directory that has it (systemd precedence),
	// then any drop-ins across unitDirs.
	for _, dir := range unitDirs {
		p := filepath.Join(dir, unit)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			parseFile(p)
			break
		}
	}
	for _, dir := range unitDirs {
		dropDir := filepath.Join(dir, unit+".d")
		entries, err := os.ReadDir(dropDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".conf") {
				parseFile(filepath.Join(dropDir, e.Name()))
			}
		}
	}
	return out
}

func cleanSystemdRel(tok string) string {
	tok = strings.TrimPrefix(tok, "-")
	tok = strings.TrimSpace(tok)
	if tok == "" || strings.HasPrefix(tok, "/") || strings.Contains(tok, "..") {
		return ""
	}
	// Strip optional ":symlink" suffix.
	if base, _, ok := strings.Cut(tok, ":"); ok {
		tok = base
	}
	return tok
}

func matchMount(path string, mounts []mountEntry, devMap map[string]*agentv1.PhysicalDisk, diskByName map[string]*agentv1.PhysicalDisk) (mountPoint, fsType, device string) {
	for _, m := range mounts {
		mp := m.mountPoint
		if mp == "/" || path == mp || strings.HasPrefix(path, strings.TrimSuffix(mp, "/")+"/") {
			mountPoint = mp
			fsType = m.fsType
			if d, ok := devMap[m.devNum]; ok && d != nil {
				device = d.Device
			} else if strings.HasPrefix(m.source, "/dev/") {
				base := strings.TrimPrefix(m.source, "/dev/")
				if d, ok := diskByName[base]; ok && d != nil {
					device = d.Device
				}
			}
			return mountPoint, fsType, device
		}
	}
	return "", "", ""
}

func dirSizeBounded(ctx context.Context, root string, deadline time.Time) (uint64, string) {
	info, err := os.Lstat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, "not_found"
		}
		if os.IsPermission(err) {
			return 0, "permission_denied"
		}
		return 0, "partial"
	}
	if !info.IsDir() {
		return uint64(max(0, info.Size())), "ok"
	}
	var rootDev uint64
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		rootDev = uint64(st.Dev)
	}

	var total uint64
	var entries int
	partial := false

	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil || time.Now().After(deadline) {
			partial = true
			return filepath.SkipAll
		}
		if walkErr != nil {
			partial = true
			return nil
		}
		entries++
		if entries > maxWalkEntriesPerDir {
			partial = true
			return filepath.SkipAll
		}
		if entries%256 == 0 {
			runtime.Gosched()
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			partial = true
			return nil
		}
		if d.IsDir() && p != root && rootDev != 0 {
			if st, ok := fi.Sys().(*syscall.Stat_t); ok && uint64(st.Dev) != rootDev {
				return filepath.SkipDir
			}
		}
		if !d.IsDir() && fi.Size() > 0 {
			total += uint64(fi.Size())
		}
		return nil
	})

	if partial {
		return total, "partial"
	}
	return total, "ok"
}
