package sysmem

import (
	"errors"
	"testing"
)

func files(m map[string]string) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		if v, ok := m[p]; ok {
			return []byte(v), nil
		}
		return nil, errors.New("not found")
	}
}

func TestTotalIsTheSmallerOfTheMachineAndTheCgroup(t *testing.T) {
	const meminfo = "MemTotal:        4096000 kB\nMemFree: 1 kB\n"
	for _, c := range []struct {
		name  string
		files map[string]string
		want  uint64
	}{
		{"machine only", map[string]string{"/proc/meminfo": meminfo}, 4096000 << 10},
		{"cgroup v2 limit", map[string]string{"/proc/meminfo": meminfo, "/sys/fs/cgroup/memory.max": "536870912\n"}, 512 << 20},
		{"cgroup v2 unlimited", map[string]string{"/proc/meminfo": meminfo, "/sys/fs/cgroup/memory.max": "max\n"}, 4096000 << 10},
		{"cgroup v1 limit", map[string]string{"/proc/meminfo": meminfo, "/sys/fs/cgroup/memory/memory.limit_in_bytes": "268435456"}, 256 << 20},
		{"cgroup v1 unlimited", map[string]string{"/proc/meminfo": meminfo, "/sys/fs/cgroup/memory/memory.limit_in_bytes": "9223372036854771712"}, 4096000 << 10},
		{"cgroup only", map[string]string{"/sys/fs/cgroup/memory.max": "1073741824"}, 1 << 30},
		{"nothing readable", map[string]string{}, 0},
	} {
		if got := totalFrom(files(c.files)); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

func TestSoftLimitIsSeventyPercentWithAFloor(t *testing.T) {
	for _, c := range []struct {
		total uint64
		want  int64
	}{
		{0, 0},
		{512 << 20, int64(512<<20) / 10 * 7},
		{32 << 20, Floor},
		{8 << 30, int64(8<<30) / 10 * 7},
	} {
		if got := SoftLimit(c.total); got != c.want {
			t.Errorf("SoftLimit(%d) = %d, want %d", c.total, got, c.want)
		}
	}
}

func TestMetricsBudgetScalesWithMemory(t *testing.T) {
	const min, max = 16 << 20, 256 << 20
	for _, c := range []struct {
		total, want uint64
	}{
		{0, max},
		{512 << 20, 32 << 20},
		{1 << 30, 64 << 20},
		{8 << 30, max},
		{64 << 20, min},
	} {
		if got := MetricsBudget(c.total, min, max); got != c.want {
			t.Errorf("MetricsBudget(%d) = %d, want %d", c.total, got, c.want)
		}
	}
}

func TestApplyLimitSetsOneUnlessTheAdministratorDid(t *testing.T) {
	var set []int64
	record := func(n int64) int64 { set = append(set, n); return 0 }
	none := func(string) string { return "" }
	if got := ApplyLimit(none, 512<<20, record); got != int64(512<<20)/10*7 || len(set) != 1 || set[0] != got {
		t.Errorf("on 512 MiB: %d, set %v", got, set)
	}
	set = nil
	if got := ApplyLimit(func(k string) string {
		if k == "GOMEMLIMIT" {
			return "100MiB"
		}
		return ""
	}, 512<<20, record); got != 0 || len(set) != 0 {
		t.Errorf("GOMEMLIMIT set: %d, %v", got, set)
	}
	if got := ApplyLimit(none, 0, record); got != 0 || len(set) != 0 {
		t.Errorf("unknown memory: %d, %v", got, set)
	}
}
