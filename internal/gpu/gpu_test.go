package gpu

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/roothelper"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestParseNvidiaSMI(t *testing.T) {
	out := "NVIDIA GeForce RTX 4090, 42, 24564, 8192\nNVIDIA L4, 105, 23034, 1024\n" +
		"NVIDIA A100, [N/A], 40960, 1\nOrin, 3, [N/A], [N/A]\nodd, nan, 100, 1\nbad line\n"
	gpus := parseNvidiaSMI(out)
	if len(gpus) != 2 {
		t.Fatalf("got %d GPUs, want 2: %v", len(gpus), gpus)
	}
	g := gpus[0]
	if g.GetName() != "NVIDIA GeForce RTX 4090" || g.GetVendor() != "nvidia" || g.GetUsagePercent() != 42 ||
		g.GetVramTotalBytes() != 24564<<20 || g.GetVramUsedBytes() != 8192<<20 {
		t.Fatalf("unexpected GPU: %v", g)
	}
	if gpus[1].GetUsagePercent() != 100 {
		t.Fatalf("expected clamped usage 100, got %v", gpus[1].GetUsagePercent())
	}
}

func TestReadAMDExcludesIntegrated(t *testing.T) {
	root := t.TempDir()
	card := func(n, vendor, maker, vram string) string {
		dev := filepath.Join(root, n, "device")
		write(t, filepath.Join(dev, "vendor"), vendor+"\n")
		if maker != "" {
			write(t, filepath.Join(dev, "mem_info_vram_vendor"), maker+"\n")
		}
		write(t, filepath.Join(dev, "mem_info_vram_total"), vram+"\n")
		write(t, filepath.Join(dev, "mem_info_vram_used"), "4294967296\n")
		write(t, filepath.Join(dev, "gpu_busy_percent"), "68\n")
		return dev
	}
	card("card0", "0x8086", "samsung", "21458059264")
	// APUs, also one given 8 GiB of the system's memory.
	card("card1", "0x1002", "unknown", "268435456")
	card("card2", "0x1002", "", "8589934592")
	apu := card("card3", "0x1002", "samsung", "8589934592")
	write(t, filepath.Join(apu, "hwmon", "hwmon3", "in1_label"), "vddnb\n")
	dgpu := card("card4", "0x1002", "samsung", "21458059264")
	write(t, filepath.Join(dgpu, "product_name"), "AMD Radeon RX 7900 XT\n")

	gpus, ok := readAMD(root)
	if !ok {
		t.Fatal("a readable machine is not complete")
	}
	if len(gpus) != 1 {
		t.Fatalf("got %d GPUs, want 1: %v", len(gpus), gpus)
	}
	if gpus[0].GetName() != "AMD Radeon RX 7900 XT" || gpus[0].GetVendor() != "amd" || gpus[0].GetUsagePercent() != 68 {
		t.Fatalf("unexpected GPU: %v", gpus[0])
	}
}

func one() []*agentv1.GpuMetrics {
	return []*agentv1.GpuMetrics{{Name: "RTX", Vendor: "nvidia", UsagePercent: 7, VramTotalBytes: 100, VramUsedBytes: 10}}
}

// With the helper's socket there, the agent gets the NVIDIA cards from it and
// never runs nvidia-smi inside its own sandbox.
func TestReadAsksTheRootHelper(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "helper.sock")
	srv := roothelper.NewServer(roothelper.Options{SocketPath: sock, AllowedUIDs: []uint32{uint32(os.Getuid())}})
	registerHelperOps(srv, func(context.Context) ([]*agentv1.GpuMetrics, bool) { return one(), true }, time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	for i := 0; !roothelper.Available(sock); i++ {
		if i > 200 {
			t.Fatal("no socket")
		}
		time.Sleep(10 * time.Millisecond)
	}
	proc := filepath.Join(dir, "version")
	write(t, proc, "NVRM\n")
	r := &Reader{drm: dir, nvidiaProc: proc, helperSocket: sock, timeout: time.Second,
		smi: func(context.Context) ([]*agentv1.GpuMetrics, bool) {
			t.Error("nvidia-smi run by the agent")
			return nil, false
		}}
	got, complete := r.Read(context.Background())
	if !complete || len(got) != 1 || got[0].GetName() != "RTX" || got[0].GetVramUsedBytes() != 10 || got[0].GetUsagePercent() != 7 {
		t.Fatalf("got %v", got)
	}
	// Without the driver nothing is asked.
	r.nvidiaProc = filepath.Join(dir, "absent")
	if got, complete := r.Read(context.Background()); len(got) != 0 || !complete {
		t.Fatalf("got %v, complete %v without a driver: that is a complete answer", got, complete)
	}
}

// A driver that never answers delays one report by the timeout at most, and no
// second query is started while the first is stuck.
func TestReadDoesNotWaitForAHungDriver(t *testing.T) {
	dir := t.TempDir()
	proc := filepath.Join(dir, "version")
	write(t, proc, "NVRM\n")
	release := make(chan struct{})
	started := make(chan struct{}, 2)
	var stuck flight
	r := &Reader{drm: dir, nvidiaProc: proc, helperSocket: filepath.Join(dir, "none"), timeout: 50 * time.Millisecond}
	r.smi = func(ctx context.Context) ([]*agentv1.GpuMetrics, bool) {
		return stuck.do(ctx, func() ([]*agentv1.GpuMetrics, bool) { started <- struct{}{}; <-release; return one(), true })
	}
	for range 2 {
		begin := time.Now()
		if got, complete := r.Read(context.Background()); len(got) != 0 || complete {
			t.Fatalf("got %v, complete %v from a hung driver", got, complete)
		}
		if time.Since(begin) > time.Second {
			t.Fatal("the report waited for the driver")
		}
	}
	<-started
	if len(started) != 0 {
		t.Fatal("a second query was started while the first was stuck")
	}
	close(release)
}

// A killed nvidia-smi whose child keeps the output open does not block.
func TestRunNvidiaSMITimesOut(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "nvidia-smi")
	write(t, bin, "#!/bin/sh\nsleep 5\n")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	begin := time.Now()
	if got, ok := runNvidiaSMI(ctx, bin); len(got) != 0 || ok {
		t.Fatalf("got %v", got)
	}
	if time.Since(begin) > 3*time.Second {
		t.Fatal("waited for the child of a killed nvidia-smi")
	}
}

// What could not be read is not "no GPU" (#1278): a driver that fails, one that
// lists only cards without values, and an AMD card with unreadable files.
func TestReadIsNotCompleteWhenACardCannotBeRead(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "nvidia-smi")
	for script, want := range map[string]bool{
		"exit 9":                           false,
		"echo 'Orin, 3, [N/A], [N/A]'":     false,
		"true":                             true,
		"echo 'NVIDIA L4, 1, 23034, 1024'": true,
	} {
		write(t, bin, "#!/bin/sh\n"+script+"\n")
		if _, ok := runNvidiaSMI(context.Background(), bin); ok != want {
			t.Errorf("%q: complete %v, want %v", script, ok, want)
		}
	}
	dev := filepath.Join(dir, "card0", "device")
	write(t, filepath.Join(dev, "vendor"), "0x1002\n")
	write(t, filepath.Join(dev, "mem_info_vram_vendor"), "samsung\n")
	if gpus, ok := readAMD(dir); len(gpus) != 0 || ok {
		t.Fatalf("got %v, complete %v for an unreadable card", gpus, ok)
	}
}
