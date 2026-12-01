package hub

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Reading the stored metrics history (#416, docs/architecture.md "Persistent
// metrics history"): GET /api/agents/{id}/metrics with from and to.

// maxHistoryPoints is the most points one answer holds: nothing is downloaded
// that a chart cannot draw.
const maxHistoryPoints = 1000

// Where the points of an answer come from.
const (
	sourceMemory  = "memory"
	sourceMinute  = "1m"
	sourceQuarter = "15m"
)

// errHistoryOff is returned for a range the stored tiers cannot serve because
// they are both turned off.
var errHistoryOff = errors.New("the stored metrics history is turned off (metrics_retention_1m and metrics_retention_15m are 0)")

// historyPlan says how a request for [from, to) with a step is answered.
type historyPlan struct {
	source string
	// tier is the stored tier (1 or 15), 0 for memory.
	tier int
	// step is the length of one point, a multiple of the tier's bucket.
	step time.Duration
	// retention is how long the source keeps its data; a range that starts
	// before now-retention is partly empty, and the dashboard says so.
	retention time.Duration
}

// plan picks the source from the step (docs/architecture.md): under one minute
// from memory, from one minute the 1-minute tier, from fifteen minutes the
// 15-minute tier, and a coarser tier when the range starts beyond what the
// finer one keeps. A step is rounded up to a multiple of the bucket of the
// tier that answers.
func (m *metricsHistory) plan(from, to time.Time, step time.Duration, now time.Time) (historyPlan, error) {
	if step < time.Minute {
		return historyPlan{source: sourceMemory, step: step, retention: defaultMetricsRetention}, nil
	}
	has1, has15 := m != nil && m.retention1m > 0, m != nil && m.retention15m > 0
	if !has1 && !has15 {
		return historyPlan{}, errHistoryOff
	}
	useQuarter := step >= 15*time.Minute
	if !useQuarter && has1 && has15 && from.Before(now.Add(-m.retention1m)) {
		useQuarter = true // the finer tier does not reach back that far
	}
	if useQuarter && !has15 {
		useQuarter = false
	}
	if !useQuarter && !has1 {
		useQuarter = true
	}
	if useQuarter {
		return historyPlan{source: sourceQuarter, tier: tierQuarter, step: roundUp(step, 15*time.Minute), retention: m.retention15m}, nil
	}
	return historyPlan{source: sourceMinute, tier: tierMinute, step: roundUp(step, time.Minute), retention: m.retention1m}, nil
}

func roundUp(d, unit time.Duration) time.Duration {
	return (d + unit - 1) / unit * unit
}

// historyRow is a stored bucket as it is read.
type historyRow struct {
	start                                  int64
	samples                                int
	cpu, rx, tx, disk                      sql.NullFloat64
	load1                                  float64
	memUsed, memTotal, swapUsed, swapTotal int64
}

// query returns the points of the agent between from (included) and to
// (excluded), one per step, oldest first. Stored buckets are merged into the
// step by the number of reports each holds, over the buckets that have the
// value at all; a step with no bucket has no point.
func (m *metricsHistory) query(ctx context.Context, agentID string, tier int, from, to time.Time, step time.Duration) ([]pointJSON, error) {
	rows, err := m.db.QueryContext(ctx, `SELECT start, samples, cpu, load1, mem_used, mem_total, swap_used, swap_total, rx_bps, tx_bps, disk_pct
		FROM metric_buckets WHERE agent_id = ? AND tier = ? AND start >= ? AND start < ? ORDER BY start`,
		agentID, tier, from.Unix(), to.Unix())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []pointJSON
	var group []historyRow
	stepSec := int64(step / time.Second)
	flush := func() {
		if len(group) > 0 {
			out = append(out, mergeStored(group, stepSec))
			group = group[:0]
		}
	}
	for rows.Next() {
		var r historyRow
		if err := rows.Scan(&r.start, &r.samples, &r.cpu, &r.load1, &r.memUsed, &r.memTotal, &r.swapUsed, &r.swapTotal, &r.rx, &r.tx, &r.disk); err != nil {
			return nil, err
		}
		if len(group) > 0 && r.start/stepSec != group[0].start/stepSec {
			flush()
		}
		group = append(group, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	flush()
	return out, nil
}

// mergeStored makes one point of the stored buckets of a step. The point is at
// the start of the step. The fields
// the history does not keep (load 5 and 15, uptime, disks) are zero or empty;
// the network is one interface, "total", the sum over the physical ones, the
// rule the history was written with; disk_pct becomes one disk of 100 bytes.
func mergeStored(rows []historyRow, stepSec int64) pointJSON {
	var weight, cpuW, rxW, txW, diskW float64
	var cpu, rx, tx, disk, load, memUsed, memTotal, swapUsed, swapTotal float64
	for _, r := range rows {
		w := float64(r.samples)
		weight += w
		load += r.load1 * w
		memUsed += float64(r.memUsed) * w
		memTotal += float64(r.memTotal) * w
		swapUsed += float64(r.swapUsed) * w
		swapTotal += float64(r.swapTotal) * w
		if r.cpu.Valid {
			cpu += r.cpu.Float64 * w
			cpuW += w
		}
		if r.rx.Valid {
			rx += r.rx.Float64 * w
			rxW += w
		}
		if r.tx.Valid {
			tx += r.tx.Float64 * w
			txW += w
		}
		if r.disk.Valid {
			disk += r.disk.Float64 * w
			diskW += w
		}
	}
	p := pointJSON{
		At:               time.Unix(rows[0].start/stepSec*stepSec, 0).UTC(),
		Load1:            load / weight,
		MemoryUsedBytes:  uint64(memUsed / weight),
		MemoryTotalBytes: uint64(memTotal / weight),
		SwapUsedBytes:    uint64(swapUsed / weight),
		SwapTotalBytes:   uint64(swapTotal / weight),
		Disks:            []diskJSON{},
		Networks:         []networkJSON{},
	}
	p.MemoryAvailableBytes = p.MemoryTotalBytes - min(p.MemoryUsedBytes, p.MemoryTotalBytes)
	if cpuW > 0 {
		v := cpu / cpuW
		p.CPUPercent = &v
	}
	if rxW > 0 || txW > 0 {
		n := networkJSON{Interface: "total"}
		if rxW > 0 {
			v := rx / rxW
			n.RxBytesPerSec = &v
		}
		if txW > 0 {
			v := tx / txW
			n.TxBytesPerSec = &v
		}
		p.Networks = append(p.Networks, n)
	}
	if diskW > 0 {
		p.Disks = append(p.Disks, diskJSON{MountPoint: "", Filesystem: "", TotalBytes: 100, UsedBytes: uint64(disk / diskW)})
	}
	return p
}
