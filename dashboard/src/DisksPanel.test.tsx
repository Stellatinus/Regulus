import { render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Agent, Disk, User } from "./api";
import { LiveProvider } from "./live";
import { ServerPage } from "./nodes";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS, VIEWER_PERMISSIONS } from "./test-users";

const now = new Date().toISOString();
const user = (role: string, permissions: string[]): User => ({ username: role, role, permissions, created_at: now, disabled: false, two_factor: false });
const admin = user("admin", ADMIN_PERMISSIONS);
const viewer = user("viewer", VIEWER_PERMISSIONS);

const server: Agent = {
  id: "web1",
  name: "Web",
  version: "0.1.0",
  status: "offline",
  hostname: "web1.lan",
  connected_at: null,
  last_heartbeat: null,
  metrics_at: null,
  uptime_seconds: null,
};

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

const disks: Disk[] = [
  disk({}),
  disk({ key: "slot:web1:vda", kind: "none", identifiable: false, reason: "virtual", device: "vda", model: "QEMU HARDDISK", serial: "", size_bytes: 0 }),
  disk({ key: "wwn:5000c500a1b2c3d4", kind: "wwn", device: "sdb", serial: "ZA2", present: false }),
  disk({ key: "model-serial:st4000|clone", device: "sdc", serial: "CLONE", contested: true, contested_by: "db1" }),
];

function mockHub(seen: string[]) {
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string) => {
      seen.push(path);
      const reply = (status: number, data?: unknown) => Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data) });
      if (path === "/api/agents/web1") return reply(200, server);
      if (path === "/api/agents/web1/disks") return reply(200, { agent: "web1", disks });
      if (path.startsWith("/api/disks/moves")) return reply(500, { error: "the core must not ask for moves" });
      return reply(404, { error: "not found" });
    }),
  );
}

function renderAs(u: User) {
  return render(
    <SessionContext.Provider value={{ user: u, signOut: () => Promise.resolve(), expired: vi.fn() }}>
      <LiveProvider>
        <ServerPage id="web1" />
      </LiveProvider>
    </SessionContext.Provider>,
  );
}

beforeEach(() => window.localStorage.removeItem("regulus.language"));
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("DisksPanel on the page of a server", () => {
  it("shows only the device, the disk, its size and its state", async () => {
    const seen: string[] = [];
    mockHub(seen);
    renderAs(admin);
    expect(await screen.findByRole("heading", { name: "Physical disks" })).toBeInTheDocument();
    expect((await screen.findAllByText("ST4000VN008")).length).toBeGreaterThan(0);
    expect(screen.getAllByText("4.0 TiB").length).toBeGreaterThan(0);
    expect(screen.getAllByText("present").length).toBeGreaterThan(0);
    expect(screen.getByText("not reported now")).toBeInTheDocument();
    for (const name of ["Device", "Disk", "Size", "State"]) {
      expect(screen.getByRole("columnheader", { name })).toBeInTheDocument();
    }
    // Identity, serial and the moves of disks are the plugin's, not the core's.
    for (const gone of ["Serial", "Identity"]) {
      expect(screen.queryByRole("columnheader", { name: gone })).not.toBeInTheDocument();
    }
    expect(screen.queryByText("ZA1")).not.toBeInTheDocument();
    expect(screen.queryByText("model-serial:st4000|za1")).not.toBeInTheDocument();
    expect(screen.queryByText(/follows the drive/)).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Moves of disks" })).not.toBeInTheDocument();
    expect(seen.some((p) => p.startsWith("/api/disks/moves"))).toBe(false);
  });

  it("is in Italian", async () => {
    window.localStorage.setItem("regulus.language", "it");
    mockHub([]);
    renderAs(admin);
    expect(await screen.findByRole("heading", { name: "Dischi fisici" })).toBeInTheDocument();
    expect(await screen.findByRole("columnheader", { name: "Dispositivo" })).toBeInTheDocument();
    expect(screen.getByText("non segnalato ora")).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Spostamenti di dischi" })).not.toBeInTheDocument();
    expect(screen.queryByText(/L'identità segue il disco/)).not.toBeInTheDocument();
  });

  it("is not shown, and not even asked for, without inventory.read", async () => {
    const seen: string[] = [];
    mockHub(seen);
    renderAs(viewer);
    // The node is offline: its window is still drawn (#913), the disks are not.
    expect(await screen.findByRole("dialog", { name: /Web/ })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Physical disks" })).not.toBeInTheDocument();
    expect(seen.some((p) => p.includes("disks"))).toBe(false);
  });

  it("says so when the disks cannot be loaded", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn((path: string) => {
        const reply = (status: number, data?: unknown) => Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data) });
        return path === "/api/agents/web1" ? reply(200, server) : reply(500, { error: "boom" });
      }),
    );
    renderAs(admin);
    expect(await screen.findByText(/Could not load the disks/)).toBeInTheDocument();
  });
});
