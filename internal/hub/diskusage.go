package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/diskid"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// Disk usage by service, per-disk kernel I/O counters, per-service cgroup v2
// I/O accounting, and approximate service directory space (#151,
// docs/disk-usage.md).
//
// Everything is written off the agent stream by the writer of seen.go. Kernel
// counters and cgroup io.stat reset on reboot or service restart; the hub
// detects resets via boot_id and counter decreases and accumulates monotonic
// totals keyed by disk identity key (internal/diskid).

const (
	diskUsageMinGap          = 30 * time.Second
	diskUsageSampleInterval  = 15 * time.Minute
	diskUsageServiceRetain   = 90 * 24 * time.Hour
	diskUsageThinAfter       = 90 * 24 * time.Hour
	maxUsageDisksPerReport   = 256
	maxUsageIOServicesReport = 128
	maxUsageEntriesPerSvc    = 32
	maxUsageSpaceSvcsReport  = 128
	maxUsageDirsPerSvc       = 16
	defaultDiskIOPoints      = 500
	maxDiskIOPoints          = 5000
	maxRankingServices       = 100
)

// DiskIOTotalJSON is the cumulative kernel I/O counter of one disk.
type DiskIOTotalJSON struct {
	Key        string    `json:"key"`
	Agent      string    `json:"agent"`
	Device     string    `json:"device"`
	ReadBytes  uint64    `json:"read_bytes"`
	WriteBytes uint64    `json:"write_bytes"`
	ReadIOs    uint64    `json:"read_ios"`
	WriteIOs   uint64    `json:"write_ios"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// ServiceIOJSON is one service's I/O on one disk.
type ServiceIOJSON struct {
	Agent      string `json:"agent"`
	Unit       string `json:"unit"`
	DiskKey    string `json:"disk_key"`
	Device     string `json:"device"`
	ReadBytes  uint64 `json:"read_bytes"`
	WriteBytes uint64 `json:"write_bytes"`
}

// ServiceSpaceJSON is one declared directory of a service and its approximate size.
type ServiceSpaceJSON struct {
	Agent       string    `json:"agent"`
	Unit        string    `json:"unit"`
	Path        string    `json:"path"`
	Kind        string    `json:"kind"`
	MountPoint  string    `json:"mount_point"`
	FsType      string    `json:"fs_type"`
	Device      string    `json:"device"`
	DiskKey     string    `json:"disk_key,omitempty"`
	Bytes       uint64    `json:"bytes"`
	Status      string    `json:"status"`
	CollectedAt time.Time `json:"collected_at"`
}

// AgentDiskUsageJSON is the response of GET /api/agents/{id}/disk-usage.
type AgentDiskUsageJSON struct {
	Agent                  string             `json:"agent"`
	CgroupIOState          string             `json:"cgroup_io_state"`
	UsageVersion           uint32             `json:"usage_version,omitempty"`
	ReportedAt             *time.Time         `json:"reported_at,omitempty"`
	SpaceCollectedAt       *time.Time         `json:"space_collected_at,omitempty"`
	ServicesIOTruncated    bool               `json:"services_io_truncated,omitempty"`
	ServicesSpaceTruncated bool               `json:"services_space_truncated,omitempty"`
	Disks                  []DiskIOTotalJSON  `json:"disks"`
	ServicesIO             []ServiceIOJSON    `json:"services_io"`
	ServicesSpace          []ServiceSpaceJSON `json:"services_space"`
}

// DiskIOPointJSON is one point in GET /api/disks/io/history.
type DiskIOPointJSON struct {
	At         time.Time `json:"at"`
	ReadBytes  uint64    `json:"read_bytes"`
	WriteBytes uint64    `json:"write_bytes"`
	ReadIOs    uint64    `json:"read_ios,omitempty"`
	WriteIOs   uint64    `json:"write_ios,omitempty"`
}

// DiskIOHistoryJSON is the response of GET /api/disks/io/history.
type DiskIOHistoryJSON struct {
	Key    string            `json:"key"`
	Agent  string            `json:"agent"`
	Device string            `json:"device"`
	Source string            `json:"source"` // "smart" or "kernel"
	Points []DiskIOPointJSON `json:"points"`
}

// AgentCgroupStateJSON summarizes cgroup I/O accounting availability per server.
type AgentCgroupStateJSON struct {
	Agent            string     `json:"agent"`
	CgroupIOState    string     `json:"cgroup_io_state"`
	ReportedAt       *time.Time `json:"reported_at,omitempty"`
	SpaceCollectedAt *time.Time `json:"space_collected_at,omitempty"`
}

// DiskUsageRankingJSON is the response of GET /api/disks/usage/ranking.
type DiskUsageRankingJSON struct {
	Period        string                 `json:"period"`
	From          time.Time              `json:"from"`
	To            time.Time              `json:"to"`
	Agents        []AgentCgroupStateJSON `json:"agents"`
	Ranking       []ServiceIOJSON        `json:"ranking"`
	ServicesSpace []ServiceSpaceJSON     `json:"services_space"`
}

// DiskUsageSource serves disk usage data for the HTTP API. *Hub implements it.
type DiskUsageSource interface {
	AgentDiskUsage(ctx context.Context, agentID string) (AgentDiskUsageJSON, error)
	DiskIOHistory(ctx context.Context, key string, from, to time.Time, points int) (DiskIOHistoryJSON, bool, error)
	DiskUsageRanking(ctx context.Context, period time.Duration, agentFilter, diskFilter string) (DiskUsageRankingJSON, error)
}

// sanitizeDiskUsage caps report slices and cleans strings (ENG-6).
func sanitizeDiskUsage(rep *agentv1.DiskUsageReport) bool {
	if rep == nil {
		return false
	}
	cut := false
	rep.BootId = cleanUsageText(rep.BootId, 64)
	rep.CgroupIoState = cleanUsageText(rep.CgroupIoState, 32)
	if len(rep.Disks) > maxUsageDisksPerReport {
		rep.Disks = rep.Disks[:maxUsageDisksPerReport]
		cut = true
	}
	for _, d := range rep.Disks {
		cleanPhysicalDisk(d.GetDisk())
	}
	if len(rep.ServicesIo) > maxUsageIOServicesReport {
		rep.ServicesIo = rep.ServicesIo[:maxUsageIOServicesReport]
		rep.ServicesIoTruncated = true
		cut = true
	}
	for _, s := range rep.ServicesIo {
		s.Unit = cleanUsageText(s.Unit, 128)
		if len(s.Entries) > maxUsageEntriesPerSvc {
			s.Entries = s.Entries[:maxUsageEntriesPerSvc]
			cut = true
		}
		for _, e := range s.Entries {
			e.Device = cleanUsageText(e.Device, 64)
			cleanPhysicalDisk(e.GetDisk())
		}
	}
	if len(rep.ServicesSpace) > maxUsageSpaceSvcsReport {
		rep.ServicesSpace = rep.ServicesSpace[:maxUsageSpaceSvcsReport]
		rep.ServicesSpaceTruncated = true
		cut = true
	}
	for _, s := range rep.ServicesSpace {
		s.Unit = cleanUsageText(s.Unit, 128)
		if len(s.Directories) > maxUsageDirsPerSvc {
			s.Directories = s.Directories[:maxUsageDirsPerSvc]
			cut = true
		}
		for _, d := range s.Directories {
			d.Path = cleanUsageText(d.Path, 512)
			d.Kind = cleanUsageText(d.Kind, 32)
			d.MountPoint = cleanUsageText(d.MountPoint, 256)
			d.FsType = cleanUsageText(d.FsType, 64)
			d.Device = cleanUsageText(d.Device, 64)
			d.Status = cleanUsageText(d.Status, 32)
		}
	}
	return cut
}

func cleanPhysicalDisk(p *agentv1.PhysicalDisk) {
	if p == nil {
		return
	}
	p.Device = cleanUsageText(p.Device, 64)
	p.Vendor = cleanUsageText(p.Vendor, 64)
	p.Model = cleanUsageText(p.Model, 128)
	p.Serial = cleanUsageText(p.Serial, 128)
	p.Wwn = cleanUsageText(p.Wwn, 64)
	p.WwnKind = cleanUsageText(p.WwnKind, 32)
	p.Transport = cleanUsageText(p.Transport, 32)
}

func cleanUsageText(s string, maxLen int) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		if b.Len()+utf8.RuneLen(r) > maxLen {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

func physDiskKey(agentID string, p *agentv1.PhysicalDisk) string {
	if p == nil {
		return ""
	}
	ids := diskid.Identify([]diskid.Disk{{
		Device: p.GetDevice(), Vendor: p.GetVendor(), Model: p.GetModel(), Serial: p.GetSerial(),
		WWN: p.GetWwn(), WWNKind: p.GetWwnKind(), Transport: p.GetTransport(), Virtual: p.GetVirtual(),
	}})
	if len(ids) > 0 && ids[0].Key != "" {
		return ids[0].Key
	}
	return "slot:" + agentID + ":" + p.GetDevice()
}

func clampI64(v uint64) int64 {
	if v > 1<<62 {
		return 1 << 62
	}
	return int64(v)
}

func counterDelta(cur, prev uint64, sameBoot bool) uint64 {
	if sameBoot && cur >= prev {
		return cur - prev
	}
	return cur
}

func (h *Hub) recordDiskUsage(ctx context.Context, agentID string, rep *agentv1.DiskUsageReport, at time.Time) error {
	now := at.UTC().Unix()
	bootID := rep.GetBootId()
	var spaceAt int64
	if rep.GetSpaceCollectedAt() != nil {
		spaceAt = rep.GetSpaceCollectedAt().AsTime().UTC().Unix()
	}

	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after a successful commit

	var prevSpaceAt int64
	_ = tx.QueryRowContext(ctx, `SELECT space_collected_at FROM disk_usage_agents WHERE agent_id = ?`, agentID).Scan(&prevSpaceAt)

	ioTrunc := 0
	if rep.GetServicesIoTruncated() {
		ioTrunc = 1
	}
	spTrunc := 0
	if rep.GetServicesSpaceTruncated() {
		spTrunc = 1
	}
	cgState := rep.GetCgroupIoState()
	if cgState == "" {
		cgState = "unavailable"
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO disk_usage_agents (agent_id, usage_version, boot_id, cgroup_io_state, services_io_truncated, services_space_truncated, space_collected_at, reported_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (agent_id) DO UPDATE SET
			usage_version = excluded.usage_version,
			boot_id = excluded.boot_id,
			cgroup_io_state = excluded.cgroup_io_state,
			services_io_truncated = excluded.services_io_truncated,
			services_space_truncated = excluded.services_space_truncated,
			space_collected_at = excluded.space_collected_at,
			reported_at = excluded.reported_at`,
		agentID, int64(rep.GetUsageVersion()), bootID, cgState, ioTrunc, spTrunc, spaceAt, now); err != nil {
		return err
	}

	gap := int64((diskUsageSampleInterval - diskUsageSampleInterval/10) / time.Second)
	diskByDevice := make(map[string]string, len(rep.GetDisks()))

	for _, d := range rep.GetDisks() {
		p := d.GetDisk()
		if p == nil || p.GetDevice() == "" {
			continue
		}
		key := physDiskKey(agentID, p)
		diskByDevice[p.GetDevice()] = key

		var lastBoot string
		var lastRawR, lastRawW, lastRawRIO, lastRawWIO int64
		var cumR, cumW, cumRIO, cumWIO int64
		var lastSample int64
		err := tx.QueryRowContext(ctx, `
			SELECT last_boot_id, last_raw_read, last_raw_write, last_raw_read_ios, last_raw_write_ios,
			       cumulative_read, cumulative_write, cumulative_read_ios, cumulative_write_ios, last_sample
			FROM disk_io_totals WHERE identity_key = ?`, key).
			Scan(&lastBoot, &lastRawR, &lastRawW, &lastRawRIO, &lastRawWIO, &cumR, &cumW, &cumRIO, &cumWIO, &lastSample)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		exists := err == nil
		sameBoot := exists && lastBoot != "" && bootID != "" && lastBoot == bootID

		newCumR := uint64(max(0, cumR)) + counterDelta(d.GetReadBytes(), uint64(max(0, lastRawR)), sameBoot)
		newCumW := uint64(max(0, cumW)) + counterDelta(d.GetWriteBytes(), uint64(max(0, lastRawW)), sameBoot)
		newCumRIO := uint64(max(0, cumRIO)) + counterDelta(d.GetReadIos(), uint64(max(0, lastRawRIO)), sameBoot)
		newCumWIO := uint64(max(0, cumWIO)) + counterDelta(d.GetWriteIos(), uint64(max(0, lastRawWIO)), sameBoot)

		if lastSample == 0 || now-lastSample >= gap {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO disk_io_samples (identity_key, at, agent_id, read_bytes, write_bytes, read_ios, write_ios)
				VALUES (?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT (identity_key, at) DO NOTHING`,
				key, now, agentID, clampI64(newCumR), clampI64(newCumW), clampI64(newCumRIO), clampI64(newCumWIO)); err != nil {
				return err
			}
			lastSample = now
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO disk_io_totals (
				identity_key, agent_id, device, last_boot_id,
				last_raw_read, last_raw_write, last_raw_read_ios, last_raw_write_ios,
				cumulative_read, cumulative_write, cumulative_read_ios, cumulative_write_ios,
				updated_at, last_sample
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (identity_key) DO UPDATE SET
				agent_id = excluded.agent_id,
				device = excluded.device,
				last_boot_id = excluded.last_boot_id,
				last_raw_read = excluded.last_raw_read,
				last_raw_write = excluded.last_raw_write,
				last_raw_read_ios = excluded.last_raw_read_ios,
				last_raw_write_ios = excluded.last_raw_write_ios,
				cumulative_read = excluded.cumulative_read,
				cumulative_write = excluded.cumulative_write,
				cumulative_read_ios = excluded.cumulative_read_ios,
				cumulative_write_ios = excluded.cumulative_write_ios,
				updated_at = excluded.updated_at,
				last_sample = excluded.last_sample`,
			key, agentID, p.GetDevice(), bootID,
			clampI64(d.GetReadBytes()), clampI64(d.GetWriteBytes()), clampI64(d.GetReadIos()), clampI64(d.GetWriteIos()),
			clampI64(newCumR), clampI64(newCumW), clampI64(newCumRIO), clampI64(newCumWIO),
			now, lastSample); err != nil {
			return err
		}
	}

	for _, svc := range rep.GetServicesIo() {
		unit := svc.GetUnit()
		if unit == "" {
			continue
		}
		for _, entry := range svc.GetEntries() {
			diskKey := "dev:" + agentID + ":" + entry.GetDevice()
			if entry.GetDisk() != nil && entry.GetDisk().GetDevice() != "" {
				diskKey = physDiskKey(agentID, entry.GetDisk())
			} else if k, ok := diskByDevice[entry.GetDevice()]; ok {
				diskKey = k
			}

			var lastBoot string
			var lastRawR, lastRawW, cumR, cumW, lastSample int64
			err := tx.QueryRowContext(ctx, `
				SELECT last_boot_id, last_raw_read, last_raw_write, cumulative_read, cumulative_write, last_sample
				FROM service_io_totals WHERE agent_id = ? AND unit = ? AND disk_key = ?`,
				agentID, unit, diskKey).
				Scan(&lastBoot, &lastRawR, &lastRawW, &cumR, &cumW, &lastSample)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			exists := err == nil
			// A service restart resets its io.stat counters even without a reboot,
			// so counterDelta checks both bootID and cur >= prev.
			sameBoot := exists && lastBoot != "" && bootID != "" && lastBoot == bootID

			newCumR := uint64(max(0, cumR)) + counterDelta(entry.GetReadBytes(), uint64(max(0, lastRawR)), sameBoot)
			newCumW := uint64(max(0, cumW)) + counterDelta(entry.GetWriteBytes(), uint64(max(0, lastRawW)), sameBoot)

			if lastSample == 0 || now-lastSample >= gap {
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO service_io_samples (agent_id, unit, disk_key, at, read_bytes, write_bytes)
					VALUES (?, ?, ?, ?, ?, ?)
					ON CONFLICT (agent_id, unit, disk_key, at) DO NOTHING`,
					agentID, unit, diskKey, now, clampI64(newCumR), clampI64(newCumW)); err != nil {
					return err
				}
				lastSample = now
			}

			if _, err := tx.ExecContext(ctx, `
				INSERT INTO service_io_totals (
					agent_id, unit, disk_key, device, last_boot_id,
					last_raw_read, last_raw_write, cumulative_read, cumulative_write,
					updated_at, last_sample
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT (agent_id, unit, disk_key) DO UPDATE SET
					device = excluded.device,
					last_boot_id = excluded.last_boot_id,
					last_raw_read = excluded.last_raw_read,
					last_raw_write = excluded.last_raw_write,
					cumulative_read = excluded.cumulative_read,
					cumulative_write = excluded.cumulative_write,
					updated_at = excluded.updated_at,
					last_sample = excluded.last_sample`,
				agentID, unit, diskKey, entry.GetDevice(), bootID,
				clampI64(entry.GetReadBytes()), clampI64(entry.GetWriteBytes()),
				clampI64(newCumR), clampI64(newCumW),
				now, lastSample); err != nil {
				return err
			}
		}
	}

	if spaceAt > 0 && spaceAt != prevSpaceAt {
		if _, err := tx.ExecContext(ctx, `DELETE FROM service_disk_space WHERE agent_id = ?`, agentID); err != nil {
			return err
		}
		for _, svc := range rep.GetServicesSpace() {
			unit := svc.GetUnit()
			if unit == "" {
				continue
			}
			for _, dir := range svc.GetDirectories() {
				if dir.GetPath() == "" {
					continue
				}
				diskKey := diskByDevice[dir.GetDevice()]
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO service_disk_space (
						agent_id, unit, path, kind, mount_point, fs_type, device, disk_key, bytes, status, collected_at
					) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
					ON CONFLICT (agent_id, unit, path) DO UPDATE SET
						kind = excluded.kind,
						mount_point = excluded.mount_point,
						fs_type = excluded.fs_type,
						device = excluded.device,
						disk_key = excluded.disk_key,
						bytes = excluded.bytes,
						status = excluded.status,
						collected_at = excluded.collected_at`,
					agentID, unit, dir.GetPath(), dir.GetKind(), dir.GetMountPoint(), dir.GetFsType(),
					dir.GetDevice(), diskKey, clampI64(dir.GetBytes()), dir.GetStatus(), spaceAt); err != nil {
					return err
				}
			}
		}
	}

	return tx.Commit()
}

// AgentDiskUsage returns the latest disk I/O, per-service I/O, and service space
// for one server. For an older agent that never sent DiskUsageReport, State is
// "not_reported" (UX-2).
func (h *Hub) AgentDiskUsage(ctx context.Context, agentID string) (AgentDiskUsageJSON, error) {
	out := AgentDiskUsageJSON{
		Agent:         agentID,
		CgroupIOState: "not_reported",
		Disks:         []DiskIOTotalJSON{},
		ServicesIO:    []ServiceIOJSON{},
		ServicesSpace: []ServiceSpaceJSON{},
	}

	var ver, reportedAt, spaceAt int64
	var ioTrunc, spTrunc int
	err := h.db.QueryRowContext(ctx, `
		SELECT usage_version, cgroup_io_state, services_io_truncated, services_space_truncated, space_collected_at, reported_at
		FROM disk_usage_agents WHERE agent_id = ?`, agentID).
		Scan(&ver, &out.CgroupIOState, &ioTrunc, &spTrunc, &spaceAt, &reportedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	out.UsageVersion = uint32(max(0, ver))
	out.ServicesIOTruncated = ioTrunc != 0
	out.ServicesSpaceTruncated = spTrunc != 0
	if reportedAt > 0 {
		t := time.Unix(reportedAt, 0).UTC()
		out.ReportedAt = &t
	}
	if spaceAt > 0 {
		t := time.Unix(spaceAt, 0).UTC()
		out.SpaceCollectedAt = &t
	}

	rows, err := h.db.QueryContext(ctx, `
		SELECT identity_key, device, cumulative_read, cumulative_write, cumulative_read_ios, cumulative_write_ios, updated_at
		FROM disk_io_totals WHERE agent_id = ? ORDER BY device`, agentID)
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var r DiskIOTotalJSON
		var rb, wb, rio, wio, upd int64
		if err := rows.Scan(&r.Key, &r.Device, &rb, &wb, &rio, &wio, &upd); err != nil {
			return out, err
		}
		r.Agent = agentID
		r.ReadBytes = uint64(max(0, rb))
		r.WriteBytes = uint64(max(0, wb))
		r.ReadIOs = uint64(max(0, rio))
		r.WriteIOs = uint64(max(0, wio))
		r.UpdatedAt = time.Unix(upd, 0).UTC()
		out.Disks = append(out.Disks, r)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}

	svcRows, err := h.db.QueryContext(ctx, `
		SELECT unit, disk_key, device, cumulative_read, cumulative_write
		FROM service_io_totals WHERE agent_id = ? ORDER BY cumulative_write DESC, unit`, agentID)
	if err != nil {
		return out, err
	}
	defer func() { _ = svcRows.Close() }()
	for svcRows.Next() {
		var s ServiceIOJSON
		var rb, wb int64
		if err := svcRows.Scan(&s.Unit, &s.DiskKey, &s.Device, &rb, &wb); err != nil {
			return out, err
		}
		s.Agent = agentID
		s.ReadBytes = uint64(max(0, rb))
		s.WriteBytes = uint64(max(0, wb))
		out.ServicesIO = append(out.ServicesIO, s)
	}
	if err := svcRows.Err(); err != nil {
		return out, err
	}

	spRows, err := h.db.QueryContext(ctx, `
		SELECT unit, path, kind, mount_point, fs_type, device, disk_key, bytes, status, collected_at
		FROM service_disk_space WHERE agent_id = ? ORDER BY bytes DESC, unit`, agentID)
	if err != nil {
		return out, err
	}
	defer func() { _ = spRows.Close() }()
	for spRows.Next() {
		var s ServiceSpaceJSON
		var b, cat int64
		if err := spRows.Scan(&s.Unit, &s.Path, &s.Kind, &s.MountPoint, &s.FsType, &s.Device, &s.DiskKey, &b, &s.Status, &cat); err != nil {
			return out, err
		}
		s.Agent = agentID
		s.Bytes = uint64(max(0, b))
		s.CollectedAt = time.Unix(cat, 0).UTC()
		out.ServicesSpace = append(out.ServicesSpace, s)
	}
	return out, spRows.Err()
}

// smartBytesWritten extracts cumulative bytes written from a SMART sample if
// the drive reported a known unit (NVMe data_units_written, ATA 241 lbas_written,
// or SCSI gigabytes_written).
func smartBytesWritten(vals []SmartValueJSON, blockSize uint32) (uint64, bool) {
	for _, v := range vals {
		if v.Raw < 0 {
			continue
		}
		switch v.Metric {
		case "data_units_written":
			return uint64(v.Raw) * 512000, true
		case "lbas_written":
			if blockSize > 0 {
				return uint64(v.Raw) * uint64(blockSize), true
			}
		case "gigabytes_written":
			return uint64(v.Raw) * 1_000_000_000, true
		}
	}
	return 0, false
}

// DiskIOHistory returns bytes written (and read, when from kernel counters) over
// time for a disk. It uses SMART where available (#149), otherwise kernel
// counters (#151).
func (h *Hub) DiskIOHistory(ctx context.Context, key string, from, to time.Time, points int) (DiskIOHistoryJSON, bool, error) {
	out := DiskIOHistoryJSON{Key: key, Points: []DiskIOPointJSON{}}

	// Try SMART first (#149).
	var smartAgent, smartDevice string
	if err := h.db.QueryRowContext(ctx, `SELECT agent_id, device FROM smart_disks WHERE identity_key = ?`, key).Scan(&smartAgent, &smartDevice); err == nil {
		sRows, err := h.db.QueryContext(ctx, `
			SELECT at, block_size, values_json FROM smart_samples
			WHERE identity_key = ? AND at >= ? AND at <= ? ORDER BY at ASC`,
			key, from.UTC().Unix(), to.UTC().Unix())
		if err != nil {
			return out, false, err
		}
		var pts []DiskIOPointJSON
		for sRows.Next() {
			var at, bs int64
			var rawJSON string
			if err := sRows.Scan(&at, &bs, &rawJSON); err != nil {
				_ = sRows.Close()
				return out, false, err
			}
			var vals []SmartValueJSON
			_ = json.Unmarshal([]byte(rawJSON), &vals)
			if wb, ok := smartBytesWritten(vals, uint32(max(0, bs))); ok {
				pts = append(pts, DiskIOPointJSON{
					At:         time.Unix(at, 0).UTC(),
					WriteBytes: wb,
				})
			}
		}
		_ = sRows.Close()
		if len(pts) > 0 {
			out.Agent = smartAgent
			out.Device = smartDevice
			out.Source = "smart"
			out.Points = downsampleDiskIOPoints(pts, points)
			return out, true, nil
		}
	}

	// Fall back to kernel I/O counters (#151).
	err := h.db.QueryRowContext(ctx, `SELECT agent_id, device FROM disk_io_totals WHERE identity_key = ?`, key).Scan(&out.Agent, &out.Device)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}

	rows, err := h.db.QueryContext(ctx, `
		SELECT at, read_bytes, write_bytes, read_ios, write_ios
		FROM disk_io_samples
		WHERE identity_key = ? AND at >= ? AND at <= ?
		ORDER BY at ASC`,
		key, from.UTC().Unix(), to.UTC().Unix())
	if err != nil {
		return out, false, err
	}
	defer func() { _ = rows.Close() }()

	var pts []DiskIOPointJSON
	for rows.Next() {
		var at, rb, wb, rio, wio int64
		if err := rows.Scan(&at, &rb, &wb, &rio, &wio); err != nil {
			return out, false, err
		}
		pts = append(pts, DiskIOPointJSON{
			At:         time.Unix(at, 0).UTC(),
			ReadBytes:  uint64(max(0, rb)),
			WriteBytes: uint64(max(0, wb)),
			ReadIOs:    uint64(max(0, rio)),
			WriteIOs:   uint64(max(0, wio)),
		})
	}
	if err := rows.Err(); err != nil {
		return out, false, err
	}
	out.Source = "kernel"
	out.Points = downsampleDiskIOPoints(pts, points)
	return out, true, nil
}

func downsampleDiskIOPoints(pts []DiskIOPointJSON, limit int) []DiskIOPointJSON {
	if limit <= 0 || len(pts) <= limit {
		return pts
	}
	out := make([]DiskIOPointJSON, 0, limit)
	step := float64(len(pts)-1) / float64(limit-1)
	for i := 0; i < limit-1; i++ {
		idx := int(float64(i) * step)
		out = append(out, pts[idx])
	}
	out = append(out, pts[len(pts)-1])
	return out
}

// DiskUsageRanking returns per-service I/O ranking over a chosen period,
// per-server cgroup accounting states, and approximate space used by services.
func (h *Hub) DiskUsageRanking(ctx context.Context, period time.Duration, agentFilter, diskFilter string) (DiskUsageRankingJSON, error) {
	now := time.Now().UTC()
	from := now.Add(-period)
	out := DiskUsageRankingJSON{
		Period:        period.String(),
		From:          from,
		To:            now,
		Agents:        []AgentCgroupStateJSON{},
		Ranking:       []ServiceIOJSON{},
		ServicesSpace: []ServiceSpaceJSON{},
	}

	// List all known agents and their cgroup_io_state (or not_reported).
	agRows, err := h.db.QueryContext(ctx, `
		SELECT a.id, COALESCE(d.cgroup_io_state, 'not_reported'), COALESCE(d.reported_at, 0), COALESCE(d.space_collected_at, 0)
		FROM agents a
		LEFT JOIN disk_usage_agents d ON d.agent_id = a.id
		ORDER BY a.id`)
	if err != nil {
		return out, err
	}
	for agRows.Next() {
		var st AgentCgroupStateJSON
		var repAt, spAt int64
		if err := agRows.Scan(&st.Agent, &st.CgroupIOState, &repAt, &spAt); err != nil {
			_ = agRows.Close()
			return out, err
		}
		if agentFilter != "" && st.Agent != agentFilter {
			continue
		}
		if repAt > 0 {
			t := time.Unix(repAt, 0).UTC()
			st.ReportedAt = &t
		}
		if spAt > 0 {
			t := time.Unix(spAt, 0).UTC()
			st.SpaceCollectedAt = &t
		}
		out.Agents = append(out.Agents, st)
	}
	_ = agRows.Close()

	// Compute per-service I/O delta over [from, now] using service_io_samples.
	// For each (agent_id, unit, disk_key), take MAX(write_bytes)-MIN(write_bytes)
	// in [from, now]; if only 1 sample exists in the window, fall back to the
	// sample's delta against the latest sample before `from` (or the sample
	// itself if the service started inside the window).
	query := `
		SELECT t.agent_id, t.unit, t.disk_key, t.device,
		       COALESCE(MIN(s.read_bytes), t.cumulative_read),
		       COALESCE(MAX(s.read_bytes), t.cumulative_read),
		       COALESCE(MIN(s.write_bytes), t.cumulative_write),
		       COALESCE(MAX(s.write_bytes), t.cumulative_write),
		       COUNT(s.at)
		FROM service_io_totals t
		LEFT JOIN service_io_samples s
		  ON s.agent_id = t.agent_id AND s.unit = t.unit AND s.disk_key = t.disk_key
		 AND s.at >= ? AND s.at <= ?
		WHERE (? = '' OR t.agent_id = ?)
		  AND (? = '' OR t.disk_key = ?)
		GROUP BY t.agent_id, t.unit, t.disk_key, t.device, t.cumulative_read, t.cumulative_write`

	rRows, err := h.db.QueryContext(ctx, query,
		from.Unix(), now.Unix(),
		agentFilter, agentFilter,
		diskFilter, diskFilter)
	if err != nil {
		return out, err
	}
	type rankedRow struct {
		item            ServiceIOJSON
		minR, maxR      int64
		minW, maxW, cnt int64
	}
	var ranked []rankedRow
	for rRows.Next() {
		var item ServiceIOJSON
		var minR, maxR, minW, maxW, cnt int64
		if err := rRows.Scan(&item.Agent, &item.Unit, &item.DiskKey, &item.Device, &minR, &maxR, &minW, &maxW, &cnt); err != nil {
			_ = rRows.Close()
			return out, err
		}
		ranked = append(ranked, rankedRow{item: item, minR: minR, maxR: maxR, minW: minW, maxW: maxW, cnt: cnt})
	}
	if err := rRows.Err(); err != nil {
		_ = rRows.Close()
		return out, err
	}
	_ = rRows.Close()

	for _, r := range ranked {
		item := r.item
		if r.cnt >= 2 {
			item.ReadBytes = uint64(max(0, r.maxR-r.minR))
			item.WriteBytes = uint64(max(0, r.maxW-r.minW))
		} else {
			// Single or zero samples in window: compare latest against baseline before `from`.
			var baseR, baseW int64
			err := h.db.QueryRowContext(ctx, `
				SELECT read_bytes, write_bytes FROM service_io_samples
				WHERE agent_id = ? AND unit = ? AND disk_key = ? AND at < ?
				ORDER BY at DESC LIMIT 1`,
				item.Agent, item.Unit, item.DiskKey, from.Unix()).Scan(&baseR, &baseW)
			if err == nil {
				item.ReadBytes = uint64(max(0, r.maxR-baseR))
				item.WriteBytes = uint64(max(0, r.maxW-baseW))
			} else if r.cnt == 1 {
				item.ReadBytes = uint64(max(0, r.maxR))
				item.WriteBytes = uint64(max(0, r.maxW))
			}
		}
		if item.ReadBytes == 0 && item.WriteBytes == 0 {
			continue
		}
		out.Ranking = append(out.Ranking, item)
	}

	sort.Slice(out.Ranking, func(i, j int) bool {
		if out.Ranking[i].WriteBytes != out.Ranking[j].WriteBytes {
			return out.Ranking[i].WriteBytes > out.Ranking[j].WriteBytes
		}
		if out.Ranking[i].ReadBytes != out.Ranking[j].ReadBytes {
			return out.Ranking[i].ReadBytes > out.Ranking[j].ReadBytes
		}
		return out.Ranking[i].Unit < out.Ranking[j].Unit
	})
	if len(out.Ranking) > maxRankingServices {
		out.Ranking = out.Ranking[:maxRankingServices]
	}

	spRows, err := h.db.QueryContext(ctx, `
		SELECT agent_id, unit, path, kind, mount_point, fs_type, device, disk_key, bytes, status, collected_at
		FROM service_disk_space
		WHERE (? = '' OR agent_id = ?)
		  AND (? = '' OR disk_key = ?)
		ORDER BY bytes DESC, unit
		LIMIT 200`, agentFilter, agentFilter, diskFilter, diskFilter)
	if err != nil {
		return out, err
	}
	defer func() { _ = spRows.Close() }()
	for spRows.Next() {
		var s ServiceSpaceJSON
		var b, cat int64
		if err := spRows.Scan(&s.Agent, &s.Unit, &s.Path, &s.Kind, &s.MountPoint, &s.FsType, &s.Device, &s.DiskKey, &b, &s.Status, &cat); err != nil {
			return out, err
		}
		s.Bytes = uint64(max(0, b))
		s.CollectedAt = time.Unix(cat, 0).UTC()
		out.ServicesSpace = append(out.ServicesSpace, s)
	}
	return out, spRows.Err()
}

func (h *Hub) pruneDiskUsageLoop(ctx context.Context) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := h.pruneDiskUsage(ctx, time.Now()); err != nil && ctx.Err() == nil {
				h.log.Warn("pruning disk usage history", "err", err)
			}
		}
	}
}

func (h *Hub) pruneDiskUsage(ctx context.Context, now time.Time) error {
	svcCutoff := now.UTC().Add(-diskUsageServiceRetain).Unix()
	if _, err := h.db.ExecContext(ctx, `DELETE FROM service_io_samples WHERE at < ?`, svcCutoff); err != nil {
		return err
	}
	diskCutoff := now.UTC().Add(-h.smartRetention()).Unix()
	if _, err := h.db.ExecContext(ctx, `DELETE FROM disk_io_samples WHERE at < ?`, diskCutoff); err != nil {
		return err
	}
	return nil
}

type diskUsageRoutes struct {
	src   DiskUsageSource
	audit func(r *http.Request, target, detail string, kv ...string)
}

func (dr diskUsageRoutes) agent(w http.ResponseWriter, r *http.Request) {
	if dr.src == nil {
		http.NotFound(w, r)
		return
	}
	id := r.PathValue("id")
	body, err := dr.src.AgentDiskUsage(r.Context(), id)
	if err != nil {
		writeInternal(w)
		return
	}
	dr.record(r, id, "server", "")
	w.Header().Set("Cache-Control", "no-store")
	writeJSONBody(w, http.StatusOK, body)
}

func (dr diskUsageRoutes) history(w http.ResponseWriter, r *http.Request) {
	if dr.src == nil {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	key := q.Get("key")
	if key == "" || len(key) > 512 {
		writeJSONErrorCode(w, http.StatusBadRequest, "key must name a disk", codeInvalidRange)
		return
	}
	to := time.Now().UTC()
	from := time.Unix(0, 0).UTC()
	var err error
	if v := q.Get("from"); v != "" {
		if from, err = time.Parse(time.RFC3339, v); err != nil {
			writeJSONErrorCode(w, http.StatusBadRequest, "from must be an RFC 3339 time", codeInvalidRange)
			return
		}
	}
	if v := q.Get("to"); v != "" {
		if to, err = time.Parse(time.RFC3339, v); err != nil {
			writeJSONErrorCode(w, http.StatusBadRequest, "to must be an RFC 3339 time", codeInvalidRange)
			return
		}
	}
	if !from.Before(to) {
		writeJSONErrorCode(w, http.StatusBadRequest, "from must be before to", codeInvalidRange)
		return
	}
	points := defaultDiskIOPoints
	if v := q.Get("points"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 2 || n > maxDiskIOPoints {
			writeJSONErrorCode(w, http.StatusBadRequest, "points must be an integer from 2 to 5000", codeInvalidRange)
			return
		}
		points = n
	}
	body, found, err := dr.src.DiskIOHistory(r.Context(), key, from, to, points)
	if err != nil {
		writeInternal(w)
		return
	}
	if !found {
		writeJSONErrorCode(w, http.StatusNotFound, "no I/O history for that disk", codeDiskHealthUnknown)
		return
	}
	dr.record(r, body.Agent, "disk", body.Device)
	w.Header().Set("Cache-Control", "no-store")
	writeJSONBody(w, http.StatusOK, body)
}

func (dr diskUsageRoutes) ranking(w http.ResponseWriter, r *http.Request) {
	if dr.src == nil {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	period := 24 * time.Hour
	switch q.Get("period") {
	case "", "24h":
	case "1h":
		period = time.Hour
	case "7d":
		period = 7 * 24 * time.Hour
	case "30d":
		period = 30 * 24 * time.Hour
	default:
		writeJSONErrorCode(w, http.StatusBadRequest, "period must be one of 1h, 24h, 7d, 30d", codeInvalidRange)
		return
	}
	agentFilter := cleanUsageText(q.Get("agent"), 128)
	diskFilter := cleanUsageText(q.Get("disk"), 512)
	body, err := dr.src.DiskUsageRanking(r.Context(), period, agentFilter, diskFilter)
	if err != nil {
		writeInternal(w)
		return
	}
	dr.record(r, agentFilter, "ranking", "")
	w.Header().Set("Cache-Control", "no-store")
	writeJSONBody(w, http.StatusOK, body)
}

func (dr diskUsageRoutes) record(r *http.Request, target, what, device string) {
	if dr.audit == nil {
		return
	}
	detail := "read disk usage"
	switch what {
	case "server":
		detail = "read disk usage of server"
	case "disk":
		detail = "read disk I/O history of " + device
	case "ranking":
		detail = "read service disk usage ranking"
	}
	dr.audit(r, target, detail, "what", what, "device", device)
}

func diskUsageAudit(a *auth.Service) func(r *http.Request, target, detail string, kv ...string) {
	if a == nil {
		return nil
	}
	return func(r *http.Request, target, detail string, kv ...string) {
		u, _ := auth.UserFrom(r.Context())
		a.RecordCode(r.Context(), u.Username, auth.EventDiskUsageRead, target, detail, auth.CodeDiskUsageRead, kv...)
	}
}
