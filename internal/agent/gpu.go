package agent

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

const (
	maxCollectedGPUs    = 16
	minDedicatedVRAM    = 512 << 20 // 512 MiB: integrated APUs typically carve out <= 512 MiB
	nvidiaQueryTimeout  = 2 * time.Second
)

// collectDedicatedGPUs reads utilisation and VRAM for dedicated NVIDIA and AMD
// GPUs (#1205). Integrated GPUs are excluded; systems without a dedicated GPU
// return nil.
func collectDedicatedGPUs(ctx context.Context, sysfsDRM string) []*agentv1.GpuMetrics {
	var out []*agentv1.GpuMetrics
	out = append(out, collectNvidiaGPUs(ctx)...)
	out = append(out, collectAMDGPUs(sysfsDRM)...)
	if len(out) > maxCollectedGPUs {
		out = out[:maxCollectedGPUs]
	}
	return out
}

func collectNvidiaGPUs(ctx context.Context) []*agentv1.GpuMetrics {
	bin, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return nil
	}
	qctx, cancel := context.WithTimeout(ctx, nvidiaQueryTimeout)
	defer cancel()
	raw, err := exec.CommandContext(qctx, bin,
		"--query-gpu=name,utilization.gpu,memory.total,memory.used",
		"--format=csv,noheader,nounits",
	).Output()
	if err != nil {
		return nil
	}
	return parseNvidiaSMI(string(raw))
}

func parseNvidiaSMI(out string) []*agentv1.GpuMetrics {
	var gpus []*agentv1.GpuMetrics
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() && len(gpus) < maxCollectedGPUs {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 4 {
			continue
		}
		name := strings.TrimSpace(parts[0])
		util, err1 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		totalMiB, err2 := strconv.ParseUint(strings.TrimSpace(parts[2]), 10, 64)
		usedMiB, err3 := strconv.ParseUint(strings.TrimSpace(parts[3]), 10, 64)
		if err1 != nil || err2 != nil || err3 != nil || totalMiB == 0 {
			continue
		}
		util = max(0, min(100, util))
		gpus = append(gpus, &agentv1.GpuMetrics{
			Name:           name,
			Vendor:         "nvidia",
			UsagePercent:   util,
			VramTotalBytes: totalMiB * 1024 * 1024,
			VramUsedBytes:  usedMiB * 1024 * 1024,
		})
	}
	return gpus
}

func collectAMDGPUs(sysfsDRM string) []*agentv1.GpuMetrics {
	if sysfsDRM == "" {
		return nil
	}
	cards, err := filepath.Glob(filepath.Join(sysfsDRM, "card[0-9]*", "device"))
	if err != nil {
		return nil
	}
	sort.Strings(cards)
	var gpus []*agentv1.GpuMetrics
	for _, dev := range cards {
		if len(gpus) >= maxCollectedGPUs {
			break
		}
		// Skip connector entries like card0-DP-1 that have no device/vendor.
		if strings.Contains(filepath.Base(filepath.Dir(dev)), "-") {
			continue
		}
		vendor := strings.TrimSpace(readSmallFile(filepath.Join(dev, "vendor")))
		if !strings.EqualFold(vendor, "0x1002") {
			continue
		}
		total, ok1 := readUint64File(filepath.Join(dev, "mem_info_vram_total"))
		used, ok2 := readUint64File(filepath.Join(dev, "mem_info_vram_used"))
		busy, ok3 := readFloatFile(filepath.Join(dev, "gpu_busy_percent"))
		if !ok1 || !ok2 || !ok3 || total == 0 {
			continue
		}
		// Exclude integrated AMD APUs: dedicated GPUs expose vram_vendor or
		// have > 512 MiB of dedicated VRAM.
		hasVRAMVendor := strings.TrimSpace(readSmallFile(filepath.Join(dev, "vram_vendor"))) != ""
		if !hasVRAMVendor && total <= minDedicatedVRAM {
			continue
		}
		name := strings.TrimSpace(readSmallFile(filepath.Join(dev, "product_name")))
		if name == "" {
			name = "AMD Radeon GPU"
		}
		gpus = append(gpus, &agentv1.GpuMetrics{
			Name:           name,
			Vendor:         "amd",
			UsagePercent:   max(0, min(100, busy)),
			VramTotalBytes: total,
			VramUsedBytes:  used,
		})
	}
	return gpus
}

func readSmallFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

func readUint64File(path string) (uint64, bool) {
	s := strings.TrimSpace(readSmallFile(path))
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 10, 64)
	return v, err == nil
}

func readFloatFile(path string) (float64, bool) {
	s := strings.TrimSpace(readSmallFile(path))
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}
