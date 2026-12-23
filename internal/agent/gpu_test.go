package agent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseNvidiaSMI(t *testing.T) {
	out := "NVIDIA GeForce RTX 4090, 42, 24564, 8192\nNVIDIA L4, 105, 23034, 1024\nbad line\n"
	gpus := parseNvidiaSMI(out)
	if len(gpus) != 2 {
		t.Fatalf("got %d GPUs, want 2", len(gpus))
	}
	if gpus[0].GetName() != "NVIDIA GeForce RTX 4090" || gpus[0].GetVendor() != "nvidia" || gpus[0].GetUsagePercent() != 42 {
		t.Fatalf("unexpected GPU[0]: %+v", gpus[0])
	}
	if gpus[0].GetVramTotalBytes() != 24564*1024*1024 || gpus[0].GetVramUsedBytes() != 8192*1024*1024 {
		t.Fatalf("unexpected VRAM[0]: %+v", gpus[0])
	}
	if gpus[1].GetUsagePercent() != 100 {
		t.Fatalf("expected clamped usage 100, got %v", gpus[1].GetUsagePercent())
	}
}

func TestCollectAMDGPUsExcludesIntegrated(t *testing.T) {
	root := t.TempDir()
	// card0: Intel integrated (vendor 0x8086) -> ignored
	intel := filepath.Join(root, "card0", "device")
	if err := os.MkdirAll(intel, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(intel, "vendor"), []byte("0x8086\n"), 0o644)

	// card1: AMD APU with 256 MiB UMA and no vram_vendor -> excluded
	apu := filepath.Join(root, "card1", "device")
	if err := os.MkdirAll(apu, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(apu, "vendor"), []byte("0x1002\n"), 0o644)
	_ = os.WriteFile(filepath.Join(apu, "mem_info_vram_total"), []byte("268435456\n"), 0o644)
	_ = os.WriteFile(filepath.Join(apu, "mem_info_vram_used"), []byte("67108864\n"), 0o644)
	_ = os.WriteFile(filepath.Join(apu, "gpu_busy_percent"), []byte("15\n"), 0o644)

	// card2: Dedicated AMD Radeon RX 7900 XT (20 GiB VRAM + vram_vendor) -> included
	dgpu := filepath.Join(root, "card2", "device")
	if err := os.MkdirAll(dgpu, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dgpu, "vendor"), []byte("0x1002\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dgpu, "vram_vendor"), []byte("samsung\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dgpu, "product_name"), []byte("AMD Radeon RX 7900 XT\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dgpu, "mem_info_vram_total"), []byte("21458059264\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dgpu, "mem_info_vram_used"), []byte("4294967296\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dgpu, "gpu_busy_percent"), []byte("68\n"), 0o644)

	gpus := collectAMDGPUs(root)
	if len(gpus) != 1 {
		t.Fatalf("got %d GPUs, want 1", len(gpus))
	}
	if gpus[0].GetName() != "AMD Radeon RX 7900 XT" || gpus[0].GetVendor() != "amd" || gpus[0].GetUsagePercent() != 68 {
		t.Fatalf("unexpected GPU: %+v", gpus[0])
	}
}
