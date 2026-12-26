import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Agent, Inventory, User } from "./api";
import { LiveProvider } from "./live";
import { InventoryPart } from "./NodeInventory";
import { ServerPage } from "./nodes";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS } from "./test-users";

const now = new Date().toISOString();
const user = (role: string, permissions: string[]): User => ({ username: role, role, permissions, created_at: now, disabled: false, two_factor: false });
const admin = user("admin", ADMIN_PERMISSIONS);

const server: Agent = {
  id: "web1",
  name: "Web",
  version: "0.1.0",
  status: "connected",
  hostname: "web1.lan",
  connected_at: now,
  last_heartbeat: now,
  metrics_at: now,
  uptime_seconds: 10,
};

const reported: Inventory = {
  agent: "web1",
  connected: true,
  state: "reported",
  can_refresh: true,
  inventory_version: 1,
  trigger: "change",
  collected_at: now,
  received_at: now,
  snapshot: {
    inventory_version: 1,
    collected_at: now,
    sections: [
      { name: "network", state: "ok" },
      { name: "hardware", state: "partial", notes: [{ code: "permission_denied", subject: "/sys/class/dmi/id/product_serial" }] },
      { name: "drivers", state: "ok" },
      { name: "users", state: "ok", notes: [{ code: "needs_grant", subject: "sudo rules" }] },
      { name: "config", state: "unavailable", notes: [{ code: "not_found", subject: "package manager" }] },
    ],
    network: {
      hostname: "web1",
      interfaces: [{ name: "eth0", state: "up", addresses: ["192.168.1.20/24"], mtu: 1500 }],
      listeners: [
        { protocol: "tcp", address: "0.0.0.0", port: 22, process: "sshd", pid: 812, user: "root" },
        { protocol: "tcp", address: "0.0.0.0", port: 8443 },
      ],
    },
    hardware: { cpu_model: "Demo CPU", cpu_sockets: 1, cpu_cores: 4, cpu_threads: 8, memory_bytes: "8589934592" },
    users: {
      users: [
        { name: "admin", uid: 1000, home: "/home/admin", shell: "/bin/bash", groups: ["sudo"], locked: "unknown" },
        { name: "daemon", uid: 1, home: "/usr/sbin", shell: "/usr/sbin/nologin", system: true },
      ],
      groups: [{ name: "sudo", gid: 27, members: ["admin"], privilege: "sudo" }],
    },
  },
};

function mockHub(seen: string[], inv: Inventory | { status: number; body: unknown }, refreshed?: Inventory) {
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      seen.push(`${init?.method ?? "GET"} ${path}`);
      const reply = (status: number, data?: unknown) => Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data) });
      if (path === "/api/agents/web1") return reply(200, server);
      if (path === "/api/agents/web1/inventory") return "status" in inv ? reply(inv.status, inv.body) : reply(200, inv);
      if (path === "/api/agents/web1/inventory/refresh") return refreshed ? reply(200, refreshed) : reply(409, { error: "offline", code: "inventory_offline" });
      return reply(404, { error: "not found" });
    }),
  );
}

function renderPart(u: User = admin) {
  return render(
    <SessionContext.Provider value={{ user: u, signOut: () => Promise.resolve(), expired: vi.fn() }}>
      <InventoryPart agentId="web1" />
    </SessionContext.Provider>,
  );
}

beforeEach(() => window.localStorage.removeItem("regulus.language"));
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("Inventory tab (#62)", () => {
  it("shows the snapshot by part, with its time and what could not be read", async () => {
    mockHub([], reported);
    renderPart();
    expect(await screen.findByText("web1")).toBeInTheDocument();
    expect(screen.getByText(/^Taken /)).toBeInTheDocument();
    // Listening ports, and the one whose process the agent may not read says so.
    expect(screen.getByText("sshd (812)")).toBeInTheDocument();
    expect(screen.getByText("not readable by the agent")).toBeInTheDocument();
    // Parts that are not whole are marked on their tab.
    expect(screen.getByRole("button", { name: /Hardware.*partial/ })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Configuration.*not available/ })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /Hardware/ }));
    expect(await screen.findByText(/product_serial: the agent's user may not read it/)).toBeInTheDocument();
    expect(screen.getByText("1 sockets, 4 cores, 8 threads")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /Users and groups/ }));
    expect(await screen.findByText(/does not read \/etc\/sudoers/)).toBeInTheDocument();
    expect(screen.getAllByText("admin").length).toBeGreaterThan(0);
    // System accounts are hidden until asked for.
    expect(screen.queryByText("daemon")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Show system accounts" }));
    expect(screen.getByText("daemon")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /Configuration/ }));
    expect(await screen.findByText(/package manager: not present on this machine/)).toBeInTheDocument();
  });

  it("asks the agent for a new one", async () => {
    const seen: string[] = [];
    const later = { ...reported, trigger: "request", snapshot: { ...reported.snapshot!, network: { hostname: "web1-renamed" } } };
    mockHub(seen, reported, later);
    renderPart();
    fireEvent.click(await screen.findByRole("button", { name: "Refresh now" }));
    expect(await screen.findByText("web1-renamed")).toBeInTheDocument();
    expect(seen).toContain("POST /api/agents/web1/inventory/refresh");
  });

  it("says when the agent is older than the inventory", async () => {
    mockHub([], { agent: "web1", connected: true, state: "not_reported", can_refresh: false, collected_at: null, received_at: null, snapshot: null });
    renderPart();
    expect(await screen.findByText(/older than the inventory/)).toBeInTheDocument();
    expect(screen.getByText("No inventory has been taken yet.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Refresh now" })).not.toBeInTheDocument();
  });

  it("keeps the last one while the server is offline, without a refresh button", async () => {
    mockHub([], { ...reported, connected: false, state: "offline", can_refresh: false });
    renderPart();
    expect(await screen.findByText(/last inventory the hub kept/)).toBeInTheDocument();
    expect(screen.getByText("web1")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Refresh now" })).not.toBeInTheDocument();
  });

  it("says why it could not be loaded", async () => {
    mockHub([], { status: 403, body: { error: "forbidden", code: "forbidden" } });
    renderPart();
    expect(await screen.findByText(/The inventory could not be loaded/)).toBeInTheDocument();
  });

  it.each([
    [{ unattended_upgrades: true }, "Enabled"],
    [{ unattended_upgrades: false }, "Disabled"],
    [{}, "Not reported"],
    [undefined, "Not reported"],
  ])("says whether unattended-upgrades is on (#1115): %j", async (security_facts, text) => {
    mockHub([], { ...reported, security_facts });
    renderPart();
    fireEvent.click(await screen.findByRole("button", { name: /Configuration/ }));
    const name = await screen.findByText("Automatic updates (unattended-upgrades)");
    expect(name.parentElement).toHaveTextContent(text);
  });

  it("is in Italian", async () => {
    window.localStorage.setItem("regulus.language", "it");
    mockHub([], reported);
    renderPart();
    expect(await screen.findByText("Porte in ascolto")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Utenti e gruppi/ })).toBeInTheDocument();
  });
});

describe("Inventory tab on the server page", () => {
  function renderPage(u: User, seen: string[]) {
    mockHub(seen, reported);
    return render(
      <SessionContext.Provider value={{ user: u, signOut: () => Promise.resolve(), expired: vi.fn() }}>
        <LiveProvider>
          <ServerPage id="web1" />
        </LiveProvider>
      </SessionContext.Provider>,
    );
  }

  it("is drawn for a role with inventory.system and loads only when opened", async () => {
    const seen: string[] = [];
    renderPage(admin, seen);
    const tab = await screen.findByRole("tab", { name: /Inventory/ });
    expect(seen.some((p) => p.includes("/inventory"))).toBe(false);
    fireEvent.click(tab);
    expect(await screen.findByText("sshd (812)")).toBeInTheDocument();
  });

  it("is not drawn for a role without it, even with inventory.read", async () => {
    const seen: string[] = [];
    renderPage(user("operator", ["servers.read", "inventory.read"]), seen);
    expect(await screen.findByRole("tab", { name: /General/ })).toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: /Inventory/ })).not.toBeInTheDocument();
    expect(seen.some((p) => p.includes("/inventory"))).toBe(false);
  });
});
