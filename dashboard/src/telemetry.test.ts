import { describe, expect, it } from "vitest";
import type { Agent, MetricsPoint } from "./api";
import { diskPercent, metricCards, thin, visibleCards, busiestGpu, essentialsHere } from "./telemetry";

const agent: Agent = { id: "a", version: "1", status: "connected", connected_at: null, last_heartbeat: null, metrics_at: null, uptime_seconds: null };

const point = (over: Partial<MetricsPoint> = {}): MetricsPoint => ({
  at: "2026-11-30T10:00:00Z",
  cpu_percent: 10,
  load_1: 0.1,
  load_5: 0.1,
  load_15: 0.1,
  memory_total_bytes: 1000,
  memory_used_bytes: 100,
  memory_available_bytes: 900,
  swap_total_bytes: 0,
  swap_used_bytes: 0,
  uptime_seconds: 60,
  gpus_reported: true,
  disks: [{ mount_point: "/", filesystem: "ext4", total_bytes: 1000, used_bytes: 500 }],
  networks: [{ interface: "eth0", rx_bytes: 0, tx_bytes: 0, rx_bytes_per_sec: 100, tx_bytes_per_sec: 50 }],
  ...over,
});

const byId = (cards: ReturnType<typeof metricCards>, id: string) => cards.find((c) => c.id === id)!;

describe("metricCards (the thresholds of design v3.2)", () => {
  it("is urgent from 70% of CPU, 75% of memory and 70% of disk, and turns CPU and memory amber from 75%", () => {
    const calm = metricCards(agent, [point({ cpu_percent: 69, memory_used_bytes: 749 })]);
    expect(calm.some((c) => c.urgent)).toBe(false);
    const busy = metricCards(agent, [point({ cpu_percent: 70, memory_used_bytes: 750, disks: [{ mount_point: "/", filesystem: "ext4", total_bytes: 100, used_bytes: 70 }] })]);
    expect(byId(busy, "cpu").urgent).toBe(true);
    expect(byId(busy, "cpu").color).toBe("var(--chart-cpu)"); // urgent, not amber yet
    expect(byId(busy, "ram").urgent).toBe(true);
    expect(byId(busy, "ram").color).toBe("var(--chart-amber)");
    expect(byId(busy, "disk").urgent).toBe(true);
    expect(byId(busy, "disk").color).toBe("var(--chart-disk)"); // the disk card keeps its colour
  });

  it("takes the fullest file system for the disk card and ignores the empty ones", () => {
    const p = point({
      disks: [
        { mount_point: "/", filesystem: "ext4", total_bytes: 1000, used_bytes: 100 },
        { mount_point: "/data", filesystem: "ext4", total_bytes: 1000, used_bytes: 900 },
        { mount_point: "/proc", filesystem: "proc", total_bytes: 0, used_bytes: 0 },
      ],
    });
    expect(diskPercent(p)).toBe(90);
    expect(diskPercent(point({ disks: [] }))).toBeNull();
  });

  it("never calls the traffic urgent (the hub knows no link capacity) and draws it against the busiest report", () => {
    const quiet = point({ networks: [{ interface: "eth0", rx_bytes: 0, tx_bytes: 0, rx_bytes_per_sec: 10, tx_bytes_per_sec: 10 }] });
    const loud = point({ networks: [{ interface: "eth0", rx_bytes: 0, tx_bytes: 0, rx_bytes_per_sec: 1e9, tx_bytes_per_sec: 1e9 }] });
    const net = byId(metricCards(agent, [quiet, loud]), "net");
    expect(net.urgent).toBe(false);
    expect(net.available).toBe(true);
    expect(net.history[1]).toBe(100);
    expect(net.history[0]).toBeLessThan(1);
  });

  it("says a part is unreadable, and shows no history for it, instead of a zero", () => {
    const cards = metricCards({ ...agent, unavailable: ["memory"] }, [point({ unavailable: ["memory"], memory_total_bytes: 0, memory_used_bytes: 0 })]);
    const ram = byId(cards, "ram");
    expect(ram.unreadable).toBe(true);
    expect(ram.available).toBe(false);
    expect(ram.history).toEqual([]);
    expect(byId(cards, "cpu").unreadable).toBe(false);
  });

  it("has no value before the first report, and a null CPU is not a zero", () => {
    expect(metricCards(agent, []).every((c) => !c.available && !c.urgent)).toBe(true);
    const cards = metricCards(agent, [point({ cpu_percent: null })]);
    expect(byId(cards, "cpu").available).toBe(false);
  });
});

describe("visibleCards", () => {
  const cards = metricCards(agent, [point({ cpu_percent: 90 })]);
  it("shows the chosen cards as essentials (CPU and memory by default), everything as complete, and only the urgent ones", () => {
    expect(visibleCards(cards, "essentials", true).map((c) => c.id)).toEqual(["cpu", "ram"]);
    expect(visibleCards(cards, "essentials", true, ["disk", "net"]).map((c) => c.id)).toEqual(["disk", "net"]);
    expect(visibleCards(cards, "complete", true)).toHaveLength(4);
    expect(visibleCards(cards, "urgent", true).map((c) => c.id)).toEqual(["cpu"]);
  });
  it("has nothing urgent while the node is not online", () => {
    expect(visibleCards(cards, "urgent", false)).toEqual([]);
  });

  it("shows the GPU card only when the node reports a dedicated GPU and includes it in Essentials and Complete", () => {
    expect(cards.some((c) => c.id === "gpu")).toBe(false);
    const gpuCards = metricCards(agent, [
      point({
        gpus: [{ name: "NVIDIA RTX 4090", vendor: "nvidia", usage_percent: 88, vram_total_bytes: 24e9, vram_used_bytes: 8e9 }],
      }),
    ]);
    expect(byId(gpuCards, "gpu").pct).toBe(88);
    expect(byId(gpuCards, "gpu").urgent).toBe(true);
    expect(visibleCards(gpuCards, "complete", true).map((c) => c.id)).toContain("gpu");
    expect(visibleCards(gpuCards, "essentials", true, ["cpu", "gpu"]).map((c) => c.id)).toEqual(["cpu", "gpu"]);
    expect(visibleCards(gpuCards, "urgent", true).map((c) => c.id)).toContain("gpu");
  });

  it("tells a node without a GPU from an agent that does not report GPUs (#1278)", () => {
    // Looked and found none: no card.
    expect(metricCards(agent, [point()]).some((c) => c.id === "gpu")).toBe(false);
    // An older agent sends neither GPUs nor the flag: the card says so.
    const old = metricCards(agent, [point({ gpus_reported: undefined })]);
    expect(byId(old, "gpu")).toMatchObject({ notReported: true, available: false, pct: null, urgent: false });
    expect(visibleCards(old, "complete", true).map((c) => c.id)).toContain("gpu");
    expect(visibleCards(old, "urgent", true).map((c) => c.id)).not.toContain("gpu");
    // No report yet: nothing is claimed either way.
    expect(metricCards(agent, []).some((c) => c.id === "gpu")).toBe(false);
  });

  it("takes the GPU card's value from the busiest GPU", () => {
    const p = point({
      gpus: [
        { name: "idle", vendor: "nvidia", usage_percent: 1, vram_total_bytes: 8e9, vram_used_bytes: 1e9 },
        { name: "busy", vendor: "amd", usage_percent: 90, vram_total_bytes: 16e9, vram_used_bytes: 9e9 },
      ],
    });
    expect(busiestGpu(p)?.name).toBe("busy");
    expect(byId(metricCards(agent, [p]), "gpu").pct).toBe(90);
  });

  it("falls back to CPU and memory when the only chosen card is a GPU the node lacks", () => {
    expect(visibleCards(cards, "essentials", true, ["gpu"]).map((c) => c.id)).toEqual(["cpu", "ram"]);
    expect(essentialsHere(cards, ["disk", "gpu"])).toEqual(["disk"]);
  });
});

describe("thin", () => {
  it("keeps a short series as it is and spreads a long one, ending on the last value", () => {
    expect(thin([1, 2, 3], 40)).toEqual([1, 2, 3]);
    const long = Array.from({ length: 500 }, (_, i) => i);
    const out = thin(long, 40);
    expect(out).toHaveLength(40);
    expect(out[0]).toBe(0);
    expect(out.at(-1)).toBe(499);
  });
});
