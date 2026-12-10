import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Disk, SmartAgent, SmartHistory, SmartPoint } from "./api";
import { DiskHealth, bytesWritten, trend, valueOf } from "./DiskHealth";

const now = new Date().toISOString();

const disk = (over: Partial<Disk>): Disk => ({
  key: "model-serial:st4000|za1",
  kind: "model-serial",
  identifiable: true,
  conflict: false,
  contested: false,
  agent: "web1",
  device: "sda",
  vendor: "",
  model: "ST4000VN008",
  serial: "ZA1",
  wwn: "",
  transport: "sata",
  size_bytes: 4 * 1024 ** 4,
  virtual: false,
  present: true,
  first_seen: now,
  last_seen: now,
  ...over,
});

const disks = [disk({}), disk({ key: "slot:web1:vda", kind: "none", identifiable: false, device: "vda", model: "QEMU HARDDISK" })];

const healthy: SmartAgent = {
  agent: "web1",
  state: "ok",
  smart_version: 1,
  reported_at: now,
  disks: [
    {
      key: "model-serial:st4000|za1",
      device: "sda",
      vendor: "",
      model: "ST4000VN008",
      transport: "sata",
      size_bytes: 4 * 1024 ** 4,
      status: "ok",
      protocol: "ATA",
      verdict: "passed",
      block_size: 512,
      read_at: now,
      current: true,
      values: [
        { metric: "power_on_hours", source: "ata:9", raw: 21000 },
        { metric: "temperature_celsius", source: "smartctl:temperature.current", raw: 35 },
      ],
    },
    {
      key: "slot:web1:vda",
      device: "vda",
      vendor: "",
      model: "QEMU HARDDISK",
      transport: "",
      size_bytes: 0,
      status: "no_smart",
      protocol: "",
      verdict: "",
      message: "device does not support SMART",
      read_at: now,
      current: true,
      values: [],
    },
    // A disk of another server is never shown here.
    { key: "other", device: "sdz", vendor: "", model: "X", transport: "", size_bytes: 0, status: "ok", protocol: "ATA", verdict: "failed", read_at: now, current: true, values: [] },
  ],
};

const day = 86_400_000;
const history: SmartHistory = {
  key: "model-serial:st4000|za1",
  agent: "web1",
  device: "sda",
  from: new Date(Date.now() - 2 * day).toISOString(),
  to: now,
  points: [0, 1, 2].map((k) => ({
    at: new Date(Date.now() - (2 - k) * day).toISOString(),
    verdict: "passed",
    block_size: 512,
    values: { temperature_celsius: 34 + k, reallocated_sectors: k },
  })),
  sources: { temperature_celsius: "smartctl:temperature.current", reallocated_sectors: "ata:5" },
  total: 3,
  thinned: false,
  interval_seconds: 3600,
  retention_days: 3650,
};

function mockHub(smart: SmartAgent | number, seen: string[] = []) {
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string) => {
      seen.push(path);
      const reply = (status: number, data?: unknown) => Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data) });
      if (path === "/api/agents/web1/smart") return typeof smart === "number" ? reply(smart, { error: "boom" }) : reply(200, smart);
      if (path.startsWith("/api/disks/smart/history?")) return reply(200, history);
      return reply(404, { error: "not found" });
    }),
  );
}

beforeEach(() => window.localStorage.removeItem("regulus.language"));
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("DiskHealth", () => {
  it("shows the verdict, hours and temperature of the server's own disks only", async () => {
    mockHub(healthy);
    render(<DiskHealth serverId="web1" disks={disks} />);
    expect(await screen.findByText("passed")).toBeInTheDocument();
    expect(screen.getByText("21000 h")).toBeInTheDocument();
    expect(screen.getByText("35 °C")).toBeInTheDocument();
    expect(screen.getByText("no S.M.A.R.T. available")).toBeInTheDocument();
    expect(screen.queryByText("sdz")).not.toBeInTheDocument();
    expect(screen.queryByText("failed")).not.toBeInTheDocument();
  });

  it("explains how to allow the reading when it is not granted", async () => {
    mockHub({ agent: "web1", state: "not_granted", disks: [] });
    render(<DiskHealth serverId="web1" disks={disks} />);
    expect(await screen.findByText(/sudo systemctl enable --now regulus-agent-smart.path/)).toBeInTheDocument();
  });

  it("says an older agent does not report it, never that the disk is fine", async () => {
    mockHub({ agent: "web1", state: "not_reported", disks: [] });
    render(<DiskHealth serverId="web1" disks={disks} />);
    expect(await screen.findByText(/does not report disk health/)).toBeInTheDocument();
    expect(screen.queryByText("passed")).not.toBeInTheDocument();
  });

  it("names the missing helper and the missing smartctl", async () => {
    mockHub({ agent: "web1", state: "no_helper", disks: [] });
    const { unmount } = render(<DiskHealth serverId="web1" disks={disks} />);
    expect(await screen.findByText(/sudo regulus host-sync/)).toBeInTheDocument();
    unmount();
    vi.unstubAllGlobals();
    mockHub({ agent: "web1", state: "smartctl_missing", disks: [] });
    render(<DiskHealth serverId="web1" disks={disks} />);
    expect(await screen.findByText(/smartmontools/)).toBeInTheDocument();
  });

  it("opens the history of a disk with a chart and its source", async () => {
    const seen: string[] = [];
    mockHub(healthy, seen);
    render(<DiskHealth serverId="web1" disks={disks} />);
    fireEvent.click(await screen.findByRole("button", { name: "Show" }));
    expect(await screen.findByRole("heading", { name: "History of sda" })).toBeInTheDocument();
    expect(screen.getByText("ata:5")).toBeInTheDocument();
    expect(screen.getByText(/3 samples/)).toBeInTheDocument();
    expect(seen.some((p) => p.includes("key=model-serial%3Ast4000%7Cza1"))).toBe(true);
  });

  it("says so when the health cannot be loaded", async () => {
    mockHub(500);
    render(<DiskHealth serverId="web1" disks={disks} />);
    expect(await screen.findByText(/Could not load the disk health/)).toBeInTheDocument();
  });

  it("is in Italian", async () => {
    window.localStorage.setItem("regulus.language", "it");
    mockHub({ agent: "web1", state: "not_granted", disks: [] });
    render(<DiskHealth serverId="web1" disks={disks} />);
    expect(await screen.findByText(/sudo systemctl enable --now regulus-agent-smart.path/)).toBeInTheDocument();
    expect(screen.queryByText(/an administrator has not allowed it/)).not.toBeInTheDocument();
  });
});

describe("the derived values", () => {
  const p = (over: Partial<SmartPoint>): SmartPoint => ({ at: now, values: {}, ...over });

  it("derives bytes written only where the unit is known", () => {
    expect(bytesWritten(p({ values: { data_units_written: 2 } }))).toBe(1_024_000);
    expect(bytesWritten(p({ values: { lbas_written: 10 }, block_size: 4096 }))).toBe(40960);
    expect(bytesWritten(p({ values: { lbas_written: 10 } }))).toBeNull();
    expect(bytesWritten(p({ values: { gigabytes_written: 3 } }))).toBe(3e9);
    expect(bytesWritten(p({}))).toBeNull();
  });

  it("reads the normalized wear indicator and nothing that was not reported", () => {
    expect(valueOf(p({ normalized: { wear_leveling: 97 } }), "wear_leveling")).toBe(97);
    expect(valueOf(p({ values: { media_errors: 0 } }), "media_errors")).toBe(0);
    expect(valueOf(p({}), "media_errors")).toBeNull();
  });

  it("draws a straight trend, none with fewer than two values", () => {
    expect(trend([0, 1, 2], [1, 2, 3])).toEqual([1, 2, 3]);
    expect(trend([0, 1, 2], [1, null, 3])).toEqual([1, null, 3]);
    expect(trend([0, 1], [5, null])).toEqual([null, null]);
    expect(trend([0, 1, 2], [3, 2, 1]).every((v) => v !== null && v >= 0)).toBe(true);
  });
});
