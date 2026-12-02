// Package sysmem says how much memory this process may use, and derives the
// settings that depend on it: the soft memory limit of the Go runtime and the
// default size of the metrics history (#601). It reads /proc/meminfo and the
// cgroup limits; it changes nothing by itself and does not measure what the
// process uses.
package sysmem

import (
	"bytes"
	"os"
	"strconv"
	"strings"
)

// Total is the memory the process may use: the smaller of the machine's
// MemTotal and the memory limit of its cgroup (a container, a systemd unit with
// MemoryMax). It is 0 when neither can be read (not Linux).
func Total() uint64 { return totalFrom(os.ReadFile) }

func totalFrom(read func(string) ([]byte, error)) uint64 {
	var total uint64
	if data, err := read("/proc/meminfo"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if rest, ok := strings.CutPrefix(line, "MemTotal:"); ok {
				fields := strings.Fields(rest)
				if len(fields) >= 1 {
					if kb, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
						total = kb << 10
					}
				}
			}
		}
	}
	// cgroup v2, then v1. "max" is no limit; v1 writes a huge number for none.
	for _, path := range []string{"/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"} {
		data, err := read(path)
		if err != nil {
			continue
		}
		v := string(bytes.TrimSpace(data))
		limit, err := strconv.ParseUint(v, 10, 64)
		if err != nil || limit == 0 {
			continue
		}
		if total == 0 || limit < total {
			total = limit
		}
	}
	return total
}

// Floor is the smallest soft limit ever set: a limit below what the hub needs
// at idle would make the runtime collect all the time.
const Floor = 48 << 20

// SoftLimit is the soft memory limit to give the Go runtime on a machine with
// total bytes: 70% of it, never below Floor. 0 means "do not set one" (the size
// is unknown).
func SoftLimit(total uint64) int64 {
	if total == 0 {
		return 0
	}
	limit := total / 10 * 7
	if limit < Floor {
		limit = Floor
	}
	return int64(limit)
}

// MetricsBudget is the default size of the metrics history on a machine with
// total bytes: the smaller of max and one sixteenth of the memory, never below
// min. An unknown size gives max (the value before this was scaled).
func MetricsBudget(total, minimum, maximum uint64) uint64 {
	if total == 0 {
		return maximum
	}
	b := total / 16
	if b > maximum {
		b = maximum
	}
	if b < minimum {
		b = minimum
	}
	return b
}

// ApplyLimit gives the Go runtime a soft memory limit chosen from the machine
// (SoftLimit of total), unless GOMEMLIMIT is set: what an administrator wrote
// wins. It returns the limit it set, or 0 when it set none. set is
// runtime/debug.SetMemoryLimit.
func ApplyLimit(getenv func(string) string, total uint64, set func(int64) int64) int64 {
	if getenv("GOMEMLIMIT") != "" {
		return 0
	}
	limit := SoftLimit(total)
	if limit == 0 {
		return 0
	}
	set(limit)
	return limit
}
