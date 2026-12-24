package gpu

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/roothelper"
)

// OpRead is the root helper's operation that queries the NVIDIA GPUs.
const OpRead = "gpu.read"

const (
	// maxGPUs bounds what one report carries (ENG-6).
	maxGPUs = 16
	// readTimeout is how long a report waits for the GPUs. With the wait for
	// the disks it stays below the agent's limit for one collection.
	readTimeout = 2 * time.Second
	// waitDelay ends the wait for a killed nvidia-smi whose children still
	// hold its output.
	waitDelay = 500 * time.Millisecond

	sysfsDRM = "/sys/class/drm"
	// nvidiaProc exists while the NVIDIA kernel driver is loaded, also on a
	// server with no display driver (and so no DRM card).
	nvidiaProc = "/proc/driver/nvidia/version"
)

// Reader reads the dedicated GPUs of this machine.
type Reader struct {
	drm, nvidiaProc, helperSocket string
	timeout                       time.Duration
	smi                           func(context.Context) []*agentv1.GpuMetrics

	all flight
}

// NewReader returns a Reader for this machine.
func NewReader() *Reader {
	return &Reader{drm: sysfsDRM, nvidiaProc: nvidiaProc, helperSocket: roothelper.DefaultSocketPath, timeout: readTimeout, smi: queryNvidia}
}

// Read returns the dedicated GPUs, NVIDIA first. It returns within the
// reader's timeout: when the driver does not answer, or an earlier reading has
// still not returned, the result is nil ("not reported").
func (r *Reader) Read(ctx context.Context) []*agentv1.GpuMetrics {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	// NVIDIA and AMD are waited for apart, so a hung driver of one does not
	// hide the other.
	nvidia := make(chan []*agentv1.GpuMetrics, 1)
	go func() { nvidia <- r.nvidia(ctx) }()
	amd, _ := r.all.do(ctx, func() []*agentv1.GpuMetrics { return readAMD(r.drm) })
	out := append(<-nvidia, amd...)
	if len(out) > maxGPUs {
		out = out[:maxGPUs]
	}
	return out
}

// nvidia asks the root helper, and runs nvidia-smi itself only where there is
// no helper (an agent started by hand).
func (r *Reader) nvidia(ctx context.Context) []*agentv1.GpuMetrics {
	if _, err := os.Stat(r.nvidiaProc); err != nil {
		return nil
	}
	if !roothelper.Available(r.helperSocket) {
		return r.smi(ctx)
	}
	resp, err := roothelper.NewClient(r.helperSocket).Call(ctx, OpRead, "", nil)
	if err != nil || !resp.OK {
		return nil
	}
	var gpus []*agentv1.GpuMetrics
	if json.Unmarshal(resp.Data, &gpus) != nil {
		return nil
	}
	return gpus
}

// RegisterHelperOps registers gpu.read on the root helper.
func RegisterHelperOps(srv *roothelper.Server) {
	registerHelperOps(srv, queryNvidia, readTimeout)
}

func registerHelperOps(srv *roothelper.Server, smi func(context.Context) []*agentv1.GpuMetrics, timeout time.Duration) {
	var one flight
	srv.Register(roothelper.OpSpec{
		Name:  OpRead,
		Level: roothelper.LevelRead,
		Handler: func(ctx context.Context, _ roothelper.Request) roothelper.Response {
			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			gpus, ok := one.do(ctx, func() []*agentv1.GpuMetrics { return smi(ctx) })
			if !ok {
				return roothelper.ErrorResponse(roothelper.CodeBusy, "the GPU driver has not answered")
			}
			return roothelper.OKResponse(gpus)
		},
	})
}

// flight runs at most one reading at a time. A process stuck in the kernel (a
// hung driver) ignores every signal, so waiting for it could block for ever and
// starting another at every report would pile them up.
type flight struct {
	mu   sync.Mutex
	busy bool
}

// do runs read on its own goroutine and waits for it until ctx ends. ok is
// false when it did not answer, or an earlier one has still not returned.
func (f *flight) do(ctx context.Context, read func() []*agentv1.GpuMetrics) (gpus []*agentv1.GpuMetrics, ok bool) {
	f.mu.Lock()
	if f.busy {
		f.mu.Unlock()
		return nil, false
	}
	f.busy = true
	f.mu.Unlock()
	done := make(chan []*agentv1.GpuMetrics, 1)
	go func() {
		out := read()
		f.mu.Lock()
		f.busy = false
		f.mu.Unlock()
		done <- out
	}()
	select {
	case gpus = <-done:
		return gpus, true
	case <-ctx.Done():
		return nil, false
	}
}

func queryNvidia(ctx context.Context) []*agentv1.GpuMetrics {
	bin, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return nil
	}
	return runNvidiaSMI(ctx, bin)
}

func runNvidiaSMI(ctx context.Context, bin string) []*agentv1.GpuMetrics {
	cmd := exec.CommandContext(ctx, bin,
		"--query-gpu=name,utilization.gpu,memory.total,memory.used",
		"--format=csv,noheader,nounits",
	)
	cmd.WaitDelay = waitDelay
	raw, err := cmd.Output()
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	return parseNvidiaSMI(string(raw))
}

// parseNvidiaSMI reads the CSV of the query. A card with a value the driver
// does not give ("[N/A]") is left out rather than shown with a zero (UX-2).
func parseNvidiaSMI(out string) []*agentv1.GpuMetrics {
	var gpus []*agentv1.GpuMetrics
	for _, line := range strings.Split(out, "\n") {
		parts := strings.Split(line, ",")
		if len(parts) != 4 || len(gpus) >= maxGPUs {
			continue
		}
		util, err1 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		totalMiB, err2 := strconv.ParseUint(strings.TrimSpace(parts[2]), 10, 64)
		usedMiB, err3 := strconv.ParseUint(strings.TrimSpace(parts[3]), 10, 64)
		if err1 != nil || err2 != nil || err3 != nil || totalMiB == 0 || math.IsNaN(util) {
			continue
		}
		gpus = append(gpus, &agentv1.GpuMetrics{
			Name:           strings.TrimSpace(parts[0]),
			Vendor:         "nvidia",
			UsagePercent:   max(0, min(100, util)),
			VramTotalBytes: totalMiB << 20,
			VramUsedBytes:  usedMiB << 20,
		})
	}
	return gpus
}

// readAMD reads the dedicated cards of the amdgpu driver.
func readAMD(drm string) []*agentv1.GpuMetrics {
	cards, err := filepath.Glob(filepath.Join(drm, "card[0-9]*", "device"))
	if err != nil {
		return nil
	}
	sort.Strings(cards)
	var gpus []*agentv1.GpuMetrics
	for _, dev := range cards {
		// Entries like card0-DP-1 are the connectors of a card.
		if len(gpus) >= maxGPUs || strings.Contains(filepath.Base(filepath.Dir(dev)), "-") {
			continue
		}
		if !strings.EqualFold(readLine(filepath.Join(dev, "vendor")), "0x1002") || !dedicatedAMD(dev) {
			continue
		}
		total, err1 := strconv.ParseUint(readLine(filepath.Join(dev, "mem_info_vram_total")), 10, 64)
		used, err2 := strconv.ParseUint(readLine(filepath.Join(dev, "mem_info_vram_used")), 10, 64)
		busy, err3 := strconv.ParseFloat(readLine(filepath.Join(dev, "gpu_busy_percent")), 64)
		if err1 != nil || err2 != nil || err3 != nil || total == 0 || math.IsNaN(busy) {
			continue
		}
		name := readLine(filepath.Join(dev, "product_name"))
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

// dedicatedAMD tells a card from a processor's integrated GPU. The size of the
// memory does not: an APU can be given many gigabytes of the system's. Only an
// APU has the northbridge voltage sensor (vddnb), and only a card with memory
// of its own names its maker; a card of which neither says so is left out,
// because an integrated GPU is never measured.
func dedicatedAMD(dev string) bool {
	labels, _ := filepath.Glob(filepath.Join(dev, "hwmon", "hwmon*", "in1_label"))
	for _, l := range labels {
		if readLine(l) == "vddnb" {
			return false
		}
	}
	maker := readLine(filepath.Join(dev, "mem_info_vram_vendor"))
	return maker != "" && maker != "unknown"
}

// readLine is a small sysfs file without its newline; "" when unreadable.
func readLine(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
