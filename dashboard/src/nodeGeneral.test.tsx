import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Agent, MetricsPoint, User } from "./api";
import { FakeSocket } from "./fake-socket";
import { LanguageProvider } from "./i18n";
import { LiveProvider } from "./live";
import { ServerPage } from "./nodes";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS } from "./test-users";

// xterm needs a canvas, which jsdom has not: the terminals are drawn by a fake.
vi.mock("@xterm/xterm", () => import("./fake-xterm"));
vi.mock("@xterm/addon-fit", async () => ({ FitAddon: (await import("./fake-xterm")).FitAddon }));
vi.mock("@xterm/addon-canvas", async () => ({ CanvasAddon: (await import("./fake-xterm")).CanvasAddon }));
vi.mock("@xterm/xterm/css/xterm.css", () => ({}));

const now = new Date().toISOString();
const admin: User = { username: "ana", role: "admin", permissions: ADMIN_PERMISSIONS, created_at: now, disabled: false, two_factor: false };

const web: Agent = {
  id: "web1",
  name: "Web",
  version: "0.1.0",
  status: "connected",
  hostname: "web1.lan",
  os: "linux",
  os_version: "Ubuntu 24.04",
  arch: "amd64",
  kernel: "6.8.0",
  cpu_count: 8,
  memory_total_bytes: 8 * 2 ** 30,
  connected_at: now,
  last_heartbeat: now,
  metrics_at: now,
  uptime_seconds: 3700,
  cert_not_after: new Date(Date.now() + 10 * 86400e3).toISOString(),
};
const hub: Agent = { ...web, id: "local", name: "Hub", role: "hub", version: "0.2.0", cert_not_after: undefined };

const point: MetricsPoint = {
  at: now,
  cpu_percent: 82,
  load_1: 1.5,
  load_5: 1.25,
  load_15: 1,
  memory_total_bytes: 8 * 2 ** 30,
  memory_used_bytes: 2 * 2 ** 30,
  gpus_reported: true,
  memory_available_bytes: 6 * 2 ** 30,
  swap_total_bytes: 0,
  swap_used_bytes: 0,
  uptime_seconds: 3700,
  disks: [{ mount_point: "/", filesystem: "ext4", total_bytes: 100, used_bytes: 30 }],
  networks: [{ interface: "eth0", rx_bytes: 1, tx_bytes: 1, rx_bytes_per_sec: 2048, tx_bytes_per_sec: 1024 }],
};

// What the Updates hub of the window reads (GET /api/updates, /rollout, /apt).
let updatesStatus: Record<string, unknown> = { current_version: "0.2.0", release_build: true, checks_enabled: true, mode: "manual", channel: "stable", platform: "linux/amd64", checked_at: null, checking: false, latest: null, update_available: false, staged: null };
let rollout: unknown = { target: "0.2.0", state: "idle", candidates: [], agents: [], started_at: null, finished_at: null };
let aptStatus: unknown = { servers: [], run: null };
let afterStart: unknown;
// The answer of POST /api/agents/{id}/os-release/check (#911); a string is a refusal with that code.
let osRelease: { newer: boolean; current?: string; version?: string } | string = { newer: false, current: "24.04" };
const calls: { method: string; path: string; body: unknown }[] = [];

// The answer of GET /api/agents/{id}/ssh.
let ssh: { state: string; username?: string; sshd?: string; terminal_insecure?: boolean } = { state: "off" };

function mockHub(agent: Agent) {
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      if (init?.method && init.method !== "GET") {
        calls.push({ method: init.method, path, body: init.body ? JSON.parse(String(init.body)) : undefined });
        // Starting a rollout makes the hub answer with the running one from then on.
        if (path === "/api/updates/rollout" && afterStart) rollout = afterStart;
      }
      if (path.endsWith("/os-release/check") && typeof osRelease === "string") {
        return Promise.resolve({ ok: false, status: 409, headers: new Headers(), json: () => Promise.resolve({ error: "refused", code: osRelease }) });
      }
      const data = path.endsWith("/os-release/check") ? osRelease : path === "/api/updates" || path === "/api/updates/check" || path === "/api/updates/download" || path === "/api/updates/apply" ? updatesStatus : path === "/api/updates/rollout" ? rollout : path === "/api/updates/apt" || path === "/api/updates/apt/refresh" ? aptStatus : path === `/api/agents/${agent.id}/ssh` ? ssh : path === `/api/agents/${agent.id}` ? agent : path.endsWith("/disks") ? { agent: agent.id, disks: [] } : path.startsWith("/api/agents") ? [agent] : path === "/api/plugins/ui" ? [] : {};
      return Promise.resolve({ ok: true, status: 200, headers: new Headers(), json: () => Promise.resolve(data) });
    }),
  );
}

async function openWindow(agent: Agent, agents: Agent[] = [agent], user: User = admin, ready = "Real-time telemetry") {
  // The part of the window is in the address: a test starts at General.
  window.location.hash = "";
  mockHub(agent);
  render(
    <LanguageProvider>
      <SessionContext.Provider value={{ user, signOut: () => Promise.resolve(), expired: vi.fn() }}>
        <LiveProvider>
          <ServerPage id={agent.id} />
        </LiveProvider>
      </SessionContext.Provider>
    </LanguageProvider>,
  );
  await waitFor(() => expect(FakeSocket.last).toBeDefined());
  act(() => FakeSocket.last.open());
  act(() => FakeSocket.last.send({ type: "snapshot", stale_after_seconds: 30, agents }));
  act(() => FakeSocket.last.send({ type: "agent.metrics", id: agent.id, point }));
  await screen.findByText(ready);
}

const card = (id: string) => document.querySelector(`[data-metric="${id}"]`) as HTMLElement;

afterEach(() => {
  vi.unstubAllGlobals();
  window.location.hash = "";
  window.localStorage.clear();
  calls.length = 0;
  afterStart = undefined;
  rollout = { target: "0.2.0", state: "idle", candidates: [], agents: [], started_at: null, finished_at: null };
  aptStatus = { servers: [], run: null };
});

describe("General, as design v3.2 draws it", () => {
  it("shows the four metric cards with their value, and highlights an urgent one with the design's wording", async () => {
    await openWindow(web);
    await waitFor(() => expect(within(card("cpu")).getByText("82%")).toBeInTheDocument());
    expect(within(card("ram")).getByText("25%")).toBeInTheDocument();
    expect(within(card("ram")).getByText("2.0 GiB of 8.0 GiB")).toBeInTheDocument();
    expect(within(card("disk")).getByText("30%")).toBeInTheDocument();
    expect(within(card("net")).getByText("3.0 KiB/s")).toBeInTheDocument();
    expect(within(card("cpu")).getByText("8 cores")).toBeInTheDocument();
    expect(card("cpu")).toHaveClass("urgent-highlight");
    expect(within(card("cpu")).getByText("High threshold")).toBeInTheDocument();
    expect(card("ram")).not.toHaveClass("urgent-highlight");
    expect(within(card("ram")).getByText("live")).toBeInTheDocument();
  });

  it("filters the cards with the design's three levels, and hides the load average row with Load avg", async () => {
    const u = userEvent.setup();
    await openWindow(web);
    expect(screen.getByRole("button", { name: "Complete" })).toHaveAttribute("aria-pressed", "true");
    expect(document.querySelectorAll("[data-metric]")).toHaveLength(4);
    await u.click(screen.getByRole("button", { name: "Essentials" }));
    expect(Array.from(document.querySelectorAll("[data-metric]")).map((c) => (c as HTMLElement).dataset.metric)).toEqual(["cpu", "ram"]);
    // The person chooses the cards of Essentials, and at least one stays.
    await u.click(screen.getByRole("checkbox", { name: "Disk" }));
    await u.click(screen.getByRole("checkbox", { name: "Memory" }));
    expect(Array.from(document.querySelectorAll("[data-metric]")).map((c) => (c as HTMLElement).dataset.metric)).toEqual(["cpu", "disk"]);
    expect(window.localStorage.getItem("regulus.node.essentials")).toBe("cpu,disk");
    await u.click(screen.getByRole("checkbox", { name: "CPU" }));
    expect(screen.getByRole("checkbox", { name: "Disk" })).toBeDisabled();
    await u.click(screen.getByRole("button", { name: "Urgent only" }));
    expect(Array.from(document.querySelectorAll("[data-metric]")).map((c) => (c as HTMLElement).dataset.metric)).toEqual(["cpu"]);

    expect(screen.getByText("1.50 / 1.25 / 1.00")).toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Load avg" }));
    expect(screen.queryByText("1.50 / 1.25 / 1.00")).not.toBeInTheDocument();
  });

  it("says that nothing is urgent when it is so", async () => {
    const u = userEvent.setup();
    await openWindow({ ...web });
    act(() => FakeSocket.last.send({ type: "agent.metrics", id: "web1", point: { ...point, at: new Date(Date.now() + 1000).toISOString(), cpu_percent: 5 } }));
    await waitFor(() => expect(within(card("cpu")).getByText("5%")).toBeInTheDocument());
    await u.click(screen.getByRole("button", { name: "Urgent only" }));
    expect(screen.getByText(/No urgent metric on Web/)).toBeInTheDocument();
  });

  it("draws the identity rows in the design's order, only with what the hub knows, split in parts, and the certificate in amber near its end", async () => {
    await openWindow(web);
    const rows = Array.from(document.querySelectorAll(".specs-panel .spec-key")).map((e) => e.textContent);
    expect(rows).toEqual(["Server name", "Role", "Status", "Agent version", "Load average (1m / 5m / 15m)", "Uptime", "Last contact"]);
    const keys = () => Array.from(document.querySelectorAll(".specs-panel .spec-key")).map((e) => e.textContent);
    await userEvent.click(screen.getByRole("button", { name: "Hardware" }));
    expect(keys()).toEqual(["System", "Kernel", "CPUs", "Memory"]);
    await userEvent.click(screen.getByRole("button", { name: "Security and mTLS" }));
    expect(keys()).toEqual(["Agent id", "Certificate ends"]);
    // Ten days left: the row is amber (a CSS variable, which jsdom does not resolve, so the attribute is read).
    expect(screen.getByText(/in (9|10) days/).closest(".spec-val")).toHaveAttribute("style", expect.stringContaining("var(--warn)"));
  });

  // #800: the agent id is masked, with the first three characters and the last one.
  it("masks the agent id until Show, hides it again, and copies only when shown", async () => {
    const id = "c2ef4a7b9d01";
    await openWindow({ ...web, id });
    await userEvent.click(screen.getByRole("button", { name: "Security and mTLS" }));
    expect(screen.queryByText(id)).not.toBeInTheDocument();
    expect(screen.getByText("c2e••••••••1")).toBeInTheDocument();
    // A screen reader is told it is hidden, not given the mask.
    expect(screen.getByText(/The agent id is hidden/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Copy the agent id" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Show" }));
    expect(screen.getByText(id)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Copy the agent id" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Hide" }));
    expect(screen.queryByText(id)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Copy the agent id" })).not.toBeInTheDocument();
  });

  it("draws the services section as an empty state, since the hub has no data for it (#508)", async () => {
    await openWindow(web);
    expect(screen.getByText("Services and active containers")).toBeInTheDocument();
    expect(screen.getByText(/Not reported yet/)).toBeInTheDocument();
  });

  const aptServer = (extra: object = {}) => ({
    id: "web1",
    hostname: "web1",
    reporting: true,
    supported: true,
    refreshed_at: now,
    upgradable: 2,
    security: 1,
    held: 0,
    reboot_required: false,
    fresh: true,
    packages: [
      { name: "openssl", old_version: "3.0.1", new_version: "3.0.2", security: true },
      { name: "curl", old_version: "8.4", new_version: "8.5", security: false },
    ],
    ...extra,
  });

  it("draws the update cards of design V4 in the node window: apt packages and the system, under one Regulus Mesh card", async () => {
    aptStatus = { servers: [aptServer()], run: null };
    rollout = { target: "0.2.0", state: "idle", candidates: [{ id: "web1", hostname: "web1", from: "0.1.0", status: "pending" }], agents: [], started_at: null, finished_at: null };
    await openWindow({ ...web, compatibility: "behind" }, [hub, { ...web, compatibility: "behind" }]);
    expect(screen.getByText("Updates hub")).toBeInTheDocument();
    expect(await screen.findByText("System packages (apt)")).toBeInTheDocument();
    expect(screen.getByText("2 packages")).toBeInTheDocument();
    expect(screen.getByText("openssl")).toBeInTheDocument();
    expect(screen.getByText("Operating system")).toBeInTheDocument();
    // #911: a check that works, not the disabled placeholder of #870.
    expect(screen.getByRole("button", { name: "Check updates" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Update OS" })).not.toBeInTheDocument();
    // #912: the release card is a duplicate, and it is gone.
    expect(screen.queryByText("Regulus release")).not.toBeInTheDocument();
    expect(await screen.findByText("0.1.0 → 0.2.0")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Update all" })).toBeInTheDocument();
  });

  // #911: the system card says whether the system has updates, and checks again.
  it("checks the system updates of the node and says what is available", async () => {
    aptStatus = { servers: [aptServer()], run: null };
    const u = userEvent.setup();
    await openWindow(web);
    expect(await screen.findByText(/2 system updates available, 1 of them security/)).toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Check updates" }));
    await waitFor(() =>
      expect(calls).toContainEqual({ method: "POST", path: "/api/updates/apt/refresh", body: { agents: ["web1"] } }),
    );
  });

  // #911: the same button asks the node, with a read-only command, whether the distribution has a newer release.
  describe("the check for a newer release of the system", () => {
    const withTool: Agent = { ...web, os_release: { supported: true } };
    const post = () => calls.filter((c) => c.path === "/api/agents/web1/os-release/check");

    it("says there is no newer release than the one the node runs", async () => {
      aptStatus = { servers: [aptServer()], run: null };
      osRelease = { newer: false, current: "24.04" };
      const u = userEvent.setup();
      await openWindow(withTool);
      expect(screen.queryByText(/No newer release/)).not.toBeInTheDocument();
      await u.click(screen.getByRole("button", { name: "Check updates" }));
      expect(await screen.findByText("No newer release than 24.04.")).toBeInTheDocument();
      expect(post()).toHaveLength(1);
    });

    it("names the newer release and says Regulus does not upgrade it", async () => {
      aptStatus = { servers: [aptServer()], run: null };
      osRelease = { newer: true, current: "24.04", version: "26.04 LTS" };
      const u = userEvent.setup();
      await openWindow(withTool);
      await u.click(screen.getByRole("button", { name: "Check updates" }));
      expect(await screen.findByText(/Version 26.04 LTS of the system is available\. Regulus does not upgrade the release/)).toBeInTheDocument();
    });

    it("says that the check failed and why", async () => {
      aptStatus = { servers: [aptServer()], run: null };
      osRelease = "os_release_failed";
      const u = userEvent.setup();
      await openWindow(withTool);
      await u.click(screen.getByRole("button", { name: "Check updates" }));
      expect(await screen.findByRole("alert")).toHaveTextContent("The release check failed: The check gave no answer.");
    });

    it("says not reported for an agent that does not report the check, and sends nothing", async () => {
      aptStatus = { servers: [aptServer()], run: null };
      const u = userEvent.setup();
      await openWindow(web);
      expect(await screen.findByText(/does not report the release check/)).toBeInTheDocument();
      await u.click(screen.getByRole("button", { name: "Check updates" }));
      await waitFor(() => expect(calls).toContainEqual({ method: "POST", path: "/api/updates/apt/refresh", body: { agents: ["web1"] } }));
      expect(post()).toHaveLength(0);
    });

    it("says that a system without do-release-upgrade has nothing to look for, and sends nothing", async () => {
      aptStatus = { servers: [aptServer()], run: null };
      const u = userEvent.setup();
      await openWindow({ ...web, os_release: { supported: false } });
      expect(await screen.findByText(/no do-release-upgrade/)).toBeInTheDocument();
      await u.click(screen.getByRole("button", { name: "Check updates" }));
      await waitFor(() => expect(calls.some((c) => c.path === "/api/updates/apt/refresh")).toBe(true));
      expect(post()).toHaveLength(0);
    });
  });

  // #913: a node that is offline shows no live telemetry and no package card.
  it("hides the live telemetry and the apt and system cards of a node that is offline, and keeps the disks and the terminal", async () => {
    aptStatus = { servers: [aptServer()], run: null };
    const off: Agent = { ...web, status: "offline", last_heartbeat: null };
    await openWindow(off, [off], admin, "The node is offline: remote updates are paused until it connects again.");
    expect(screen.queryByText("Real-time telemetry")).not.toBeInTheDocument();
    expect(document.querySelector("[data-metric]")).toBeNull();
    expect(screen.queryByText("System packages (apt)")).not.toBeInTheDocument();
    expect(screen.queryByText("Operating system")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Check updates" })).not.toBeInTheDocument();
    // The Mesh card keeps the banner, its version, and no button.
    expect(screen.getByText("Regulus Mesh")).toBeInTheDocument();
    expect(screen.getByText(/The node is offline: remote updates are paused/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Check now" })).not.toBeInTheDocument();
    // What the hub last knew stays: the terminal tab.
    expect(screen.getByRole("tab", { name: "SSH terminal" })).toBeInTheDocument();
  });

  it("updates Regulus Mesh of this node alone and shows the bar of the phase it is in", async () => {
    rollout = { target: "0.2.0", state: "idle", candidates: [{ id: "web1", hostname: "web1", from: "0.1.0", status: "pending" }], agents: [], started_at: null, finished_at: null };
    const u = userEvent.setup();
    await openWindow({ ...web, compatibility: "behind" }, [hub, { ...web, compatibility: "behind" }]);
    afterStart = { target: "0.2.0", state: "running", candidates: [{ id: "web1", hostname: "web1", from: "0.1.0", status: "installing" }], agents: [{ id: "web1", hostname: "web1", from: "0.1.0", status: "installing" }], started_at: now, finished_at: null };
    await u.click(await screen.findByRole("button", { name: "Update Mesh" }));
    // The button only opens the dialog; Confirm starts it (#693).
    expect(calls.some((c) => c.path === "/api/updates/rollout" && c.method === "POST")).toBe(false);
    await u.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Confirm" }));
    expect(calls).toContainEqual({ method: "POST", path: "/api/updates/rollout", body: { wave_size: 1, agents: ["web1"] } });
    const bar = await screen.findByRole("progressbar");
    expect(bar).toHaveAttribute("aria-valuenow", "72");
    expect(screen.getByRole("status", { name: "Progress of the Regulus update of this server" })).toHaveTextContent("installing, waiting for it to come back");
  });

  // #912: the release card of the node window is gone. On the hub the Mesh card
  // looks for the release; on another node Check now only reads the hub again.
  it("checks for a new release from the node of the hub, and reads the hub's state on another node", async () => {
    const u = userEvent.setup();
    const release = { version: "0.3.0", channel: "stable", url: "https://example.test/r", notes: "" };
    const base = updatesStatus;
    updatesStatus = { ...base, latest: release, update_available: true };
    try {
      await openWindow(web);
      await u.click(await screen.findByRole("button", { name: "Check now" }));
      // A node follows the hub: it does not look for a release of its own.
      expect(calls.some((c) => c.path === "/api/updates/check")).toBe(false);
      cleanup();
      calls.length = 0;
      await openWindow(hub);
      await u.click(await screen.findByRole("button", { name: "Check now" }));
      expect(calls).toContainEqual({ method: "POST", path: "/api/updates/check", body: {} });
    } finally {
      updatesStatus = base;
    }
  });

  const stagedRelease = { version: "0.3.0", tag: "v0.3.0", archive: "regulus.tar.gz", sha256: "", size: 1, verified: "signature", staged_at: now, signed: true };

  it("shows the three states of the release in the one Regulus Mesh card of the hub", async () => {
    const u = userEvent.setup();
    const release = { version: "0.3.0", channel: "stable", url: "https://example.test/r", notes: "" };
    const base = updatesStatus;
    updatesStatus = { ...base, latest: release, update_available: true, apply_available: true };
    try {
      await openWindow(hub);
      // An update is available: Download and install on the left, Download update on the right.
      const install = await screen.findByRole("button", { name: "Download and install" });
      const download = screen.getByRole("button", { name: "Download update" });
      expect(install.compareDocumentPosition(download) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
      // Downloaded: Install update on the left, Check now on the right.
      updatesStatus = { ...updatesStatus, staged: stagedRelease };
      await u.click(download);
      const apply = await screen.findByRole("button", { name: "Install update 0.3.0" });
      expect(screen.queryByRole("button", { name: "Download update" })).not.toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Download and install" })).not.toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Check now" })).toBeInTheDocument();
      await u.click(apply);
      await u.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Confirm" }));
      expect(calls).toContainEqual({ method: "POST", path: "/api/updates/apply", body: {} });
    } finally {
      updatesStatus = base;
    }
  }, 15000);

  it("downloads and installs the new release in one step from the node of the hub", async () => {
    const u = userEvent.setup();
    const release = { version: "0.3.0", channel: "stable", url: "https://example.test/r", notes: "" };
    const base = updatesStatus;
    updatesStatus = { ...base, latest: release, update_available: true, apply_available: true };
    try {
      await openWindow(hub);
      await u.click(await screen.findByRole("button", { name: "Download and install" }));
      // The hub downloads in the background: the release is staged when the person confirms.
      updatesStatus = { ...updatesStatus, staged: stagedRelease };
      await u.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Confirm" }));
      expect(calls).toContainEqual({ method: "POST", path: "/api/updates/download", body: {} });
      await waitFor(() => expect(calls).toContainEqual({ method: "POST", path: "/api/updates/apply", body: {} }));
    } finally {
      updatesStatus = base;
    }
  }, 15000);

  it("applies the apt packages after a confirmation, lists them, and marks each when the run ends", async () => {
    aptStatus = { servers: [aptServer()], run: null };
    const u = userEvent.setup();
    await openWindow(web);
    await u.click(await screen.findByRole("button", { name: /Upgrade all/ }));
    await u.click(await screen.findByRole("button", { name: /^Apply/ }));
    expect(calls).toContainEqual({ method: "POST", path: "/api/updates/apt/apply", body: { agents: ["web1"], scope: "all", confirm: true } });
    // The hub's answer to the next reading: the run is over and curl stayed.
    aptStatus = {
      servers: [aptServer({ upgradable: 1, security: 0, packages: [{ name: "curl", old_version: "8.4", new_version: "8.5", security: false }] })],
      run: { kind: "apply", scope: "all", state: "done", servers: [{ id: "web1", status: "done" }], started_at: now, finished_at: now },
    };
    const steps = await screen.findByRole("group", { name: "Packages of this update" }, { timeout: 7000 });
    expect(within(steps).getByText("openssl").closest("li")).toHaveTextContent("updated");
    expect(within(steps).getByText("curl").closest("li")).toHaveTextContent("not updated");
    expect(steps).toHaveTextContent("1 of 2 updated");
  }, 12000);

  it("chooses packages in the apt card and upgrades only those, after a dry run of exactly those (#711)", async () => {
    aptStatus = { servers: [aptServer({ selectable: true })], run: null };
    const u = userEvent.setup();
    await openWindow(web);
    await u.click(await screen.findByRole("button", { name: "Choose packages" }));
    // Nothing is ticked: nothing can be upgraded yet.
    expect(screen.getByRole("button", { name: "Upgrade selected (0)" })).toBeDisabled();
    const list = within(screen.getByRole("list", { name: "Packages of Web to upgrade" }));
    expect(list.getAllByRole("checkbox")).toHaveLength(2);
    // The search narrows the list; the shortcuts tick a group.
    await u.type(screen.getByRole("searchbox", { name: "Search packages" }), "cur");
    expect(list.getAllByRole("checkbox")).toHaveLength(1);
    await u.clear(screen.getByRole("searchbox", { name: "Search packages" }));
    await u.click(screen.getByRole("button", { name: "Select security (1)" }));
    expect(list.getByRole("checkbox", { name: /openssl/ })).toBeChecked();
    expect(list.getByRole("checkbox", { name: /curl/ })).not.toBeChecked();
    await u.click(screen.getByRole("button", { name: "Select all (2)" }));
    await u.click(list.getByRole("checkbox", { name: /openssl/ }));
    expect(screen.getByRole("button", { name: "Upgrade selected (1)" })).toBeEnabled();

    await u.click(screen.getByRole("button", { name: "Upgrade selected (1)" }));
    const dialog = await screen.findByRole("dialog", { name: "Upgrade the chosen packages" });
    expect(dialog).toHaveTextContent("curl: 8.4 → 8.5");
    expect(dialog).not.toHaveTextContent("openssl");
    expect(dialog).toHaveTextContent("only the packages you chose");
    await u.click(within(dialog).getByRole("button", { name: /^Apply/ }));
    expect(calls).toContainEqual({ method: "POST", path: "/api/updates/apt/apply", body: { agents: ["web1"], scope: "selected", confirm: true, packages: { web1: ["curl"] } } });
  }, 15000);

  it("says an older agent cannot upgrade chosen packages, and offers no choice for it", async () => {
    aptStatus = { servers: [aptServer()], run: null };
    await openWindow(web);
    const choose = await screen.findByRole("button", { name: "Choose packages" });
    expect(choose).toBeDisabled();
    expect(choose).toHaveAttribute("title", expect.stringMatching(/too old to upgrade chosen packages/));
    expect(screen.queryByRole("button", { name: /Upgrade selected/ })).not.toBeInTheDocument();
  });

  it("shows the package apt is installing and the ones done while the run goes on, without a reload (#871)", async () => {
    aptStatus = { servers: [aptServer({ selectable: true })], run: null };
    const u = userEvent.setup();
    await openWindow(web);
    await u.click(await screen.findByRole("button", { name: /Upgrade all/ }));
    await u.click(await screen.findByRole("button", { name: /^Apply/ }));
    // The hub's next answers: the helper is on curl and openssl is done, then it is over.
    const running = (progress: object) => ({
      servers: [aptServer({ selectable: true })],
      run: { kind: "apply", scope: "all", state: "running", servers: [{ id: "web1", status: "running", progress }], started_at: now, finished_at: null },
    });
    aptStatus = running({ current: "curl", done: ["openssl"], total: 2, finished: false });
    const steps = await screen.findByRole("group", { name: "Packages of this update" }, { timeout: 7000 });
    await waitFor(() => expect(steps).toHaveTextContent("Installing curl (1 of 2 done)"), { timeout: 7000 });
    expect(within(steps).getByText("openssl").closest("li")).toHaveTextContent("updated");
    expect(within(steps).getByText("curl").closest("li")).toHaveTextContent("installing");
    expect(steps).toHaveTextContent("Each package is marked as the server finishes it");
    aptStatus = {
      servers: [aptServer({ upgradable: 0, security: 0, packages: [] })],
      run: { kind: "apply", scope: "all", state: "done", servers: [{ id: "web1", status: "done", progress: { done: ["openssl", "curl"], total: 2, finished: true } }], started_at: now, finished_at: now },
    };
    await waitFor(() => expect(steps).toHaveTextContent("2 of 2 updated"), { timeout: 7000 });
  }, 20000);

  it("shows a person without core.update only the version of the node", async () => {
    await openWindow(web, [web], { ...admin, role: "viewer", permissions: ["servers.read"] });
    expect(screen.queryByRole("button", { name: "Update Mesh" })).not.toBeInTheDocument();
    expect(screen.getByText("The agent runs the release of the hub.")).toBeInTheDocument();
    expect(calls.filter((c) => c.method !== "GET")).toEqual([]);
  });

  it("is in Italian when the language is", async () => {
    window.localStorage.setItem("regulus.language", "it");
    mockHub(web);
    render(
      <LanguageProvider>
        <SessionContext.Provider value={{ user: admin, signOut: () => Promise.resolve(), expired: vi.fn() }}>
          <LiveProvider>
            <ServerPage id="web1" />
          </LiveProvider>
        </SessionContext.Provider>
      </LanguageProvider>,
    );
    expect(await screen.findByText("Telemetria in tempo reale")).toBeInTheDocument();
    expect(screen.getByText("Hub aggiornamenti")).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Terminale SSH" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Editor di file" })).toBeInTheDocument();
  });
});

describe("the bar of parts of the node window", () => {
  it("is a tab list with the agent and the certificate on its right, and moves with the arrow keys", async () => {
    const u = userEvent.setup();
    await openWindow(web);
    const tabs = screen.getByRole("tablist", { name: "What to show of the node" });
    expect(within(tabs).getAllByRole("tab").map((t) => t.textContent)).toEqual(["General", "Inventory", "SSH terminal", "File editor"]);
    expect(screen.getByText(/Agent 0\.1\.0 · mTLS cert: \d+d/)).toBeInTheDocument();

    within(tabs).getByRole("tab", { name: "General" }).focus();
    await u.keyboard("{ArrowRight}");
    expect(within(tabs).getByRole("tab", { name: "Inventory" })).toHaveAttribute("aria-selected", "true");
    expect(within(tabs).getByRole("tab", { name: "Inventory" })).toHaveFocus();
    await u.keyboard("{End}");
    expect(within(tabs).getByRole("tab", { name: "File editor" })).toHaveAttribute("aria-selected", "true");
    await u.keyboard("{ArrowRight}");
    expect(within(tabs).getByRole("tab", { name: "General" })).toHaveAttribute("aria-selected", "true");
  });

  it("has no Ping, draws Restart and Shut down (#705) between the pencil and the close button, and only for who may", async () => {
    await openWindow(web);
    expect(screen.queryByRole("button", { name: /Ping/ })).not.toBeInTheDocument();
    const names = ["Edit the node", "Restart the server", "Shut down the server", "Close the node window"];
    const order = names.map((n) => screen.getByRole("button", { name: n }));
    for (let i = 1; i < order.length; i++) expect(order[i - 1].compareDocumentPosition(order[i]) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    cleanup();
    await openWindow(web, [web], { ...admin, permissions: ADMIN_PERMISSIONS.filter((p) => p !== "servers.power") });
    expect(screen.queryByRole("button", { name: /Restart|Shut down/ })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Edit the node" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Close the node window" })).toBeInTheDocument();
  });

  it("puts the part of the node window in the address, and opens the part in the address", async () => {
    const u = userEvent.setup();
    await openWindow(web);
    expect(window.location.hash).toBe("");
    await u.click(screen.getByRole("tab", { name: "SSH terminal" }));
    expect(window.location.hash).toBe("#/servers/web1/terminal");
    await u.click(screen.getByRole("tab", { name: "File editor" }));
    expect(window.location.hash).toBe("#/servers/web1/files");
    await u.click(screen.getByRole("tab", { name: "General" }));
    expect(window.location.hash).toBe("#/servers/web1");
    expect(screen.getByText("Real-time telemetry")).toBeInTheDocument();
    // An address opens its part; a part this window does not have opens General.
    act(() => {
      window.location.hash = "#/servers/web1/files";
    });
    expect(await screen.findByText("No file open")).toBeInTheDocument();
    act(() => {
      window.location.hash = "#/servers/web1/nowhere";
    });
    expect(await screen.findByText("Real-time telemetry")).toBeInTheDocument();
  });

  it("draws the File editor locked as alpha, with a note that says why", async () => {
    const u = userEvent.setup();
    await openWindow(web);
    await u.click(screen.getByRole("tab", { name: "File editor" }));
    expect(screen.getByRole("button", { name: "Upload" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Download" })).toBeDisabled();
    expect(screen.getByText("No file open")).toBeInTheDocument();
    expect(screen.getByText("Alpha")).toBeInTheDocument();
    expect(screen.queryByText("0 items")).not.toBeInTheDocument();
  });
});

describe("the terminal part of the node window", () => {
  const termAdmin: User = { ...admin, permissions: [...ADMIN_PERMISSIONS, "terminal.open"] };
  const open = async (user: User = termAdmin) => {
    const u = userEvent.setup();
    await openWindow(web, [web], user);
    await u.click(screen.getByRole("tab", { name: "SSH terminal" }));
    return u;
  };

  it("says SSH access is off on the node, and lists the steps to turn it on there (#697)", async () => {
    ssh = { state: "off" };
    await open();
    expect(await screen.findByText("SSH access is off on this node")).toBeInTheDocument();
    const steps = screen.getAllByRole("listitem").map((li) => li.textContent);
    expect(steps[0]).toMatch(/^Install and start the OpenSSH server.*sudo apt install openssh-server.*sudo systemctl enable --now ssh/);
    expect(steps[1]).toMatch(/sudo regulus node-access enable$/);
    expect(steps[2]).toBe("Press Check again here.");
    expect(screen.getByText(/Each server that should have a terminal needs them, the hub's own machine included/)).toBeInTheDocument();
    expect(screen.getByText(/Regulus installs and changes nothing until you run the command on the node/)).toBeInTheDocument();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.getByText("SSH off")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Check again" })).toBeInTheDocument();
    expect(document.querySelector(".term-tabs")).toBeNull();
  });

  it("says that sshd is missing or stopped when the node reports it, (#697)", async () => {
    ssh = { state: "off", sshd: "missing" };
    await open();
    expect(await screen.findByRole("alert")).toHaveTextContent("The node says its OpenSSH server (sshd) is not installed: do step 1 first.");
    cleanup();
    ssh = { state: "off", sshd: "stopped" };
    await open();
    expect(await screen.findByRole("alert")).toHaveTextContent("installed but not running");
  });

  it("tells a missing key and an agent that is too old apart", async () => {
    ssh = { state: "key_missing" };
    await open();
    expect(await screen.findByText("The hub's key is missing on this node")).toBeInTheDocument();
    expect(screen.getByText("Key missing")).toBeInTheDocument();
    cleanup();
    ssh = { state: "unsupported" };
    await open();
    expect(await screen.findByText("The agent of this node is too old")).toBeInTheDocument();
    expect(screen.getByText("Agent too old")).toBeInTheDocument();
  });

  it("checks again when asked, and opens the terminals once SSH is on", async () => {
    ssh = { state: "off" };
    const u = await open();
    await screen.findByText("SSH access is off on this node");
    ssh = { state: "on", username: "regulus-ssh" };
    await u.click(screen.getByRole("button", { name: "Check again" }));
    expect(await screen.findByRole("tablist", { name: "Terminals" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Terminal 1" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Quick commands" })).toBeInTheDocument();
  });

  // #710: on plain HTTP from another machine the terminal is shown off up front, with how to get HTTPS.
  it("shows the terminal off up front, and says how to get HTTPS, when the hub says this browser is on plain HTTP", async () => {
    ssh = { state: "on", username: "regulus-ssh", terminal_insecure: true };
    await open();
    expect(await screen.findByText("The terminal needs HTTPS")).toBeInTheDocument();
    expect(screen.getByText("HTTPS needed")).toBeInTheDocument();
    expect(screen.getByText(/tls_cert and tls_key in \/etc\/regulus\/config.yaml/)).toBeInTheDocument();
    expect(screen.getByText(/trusted_proxies/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "How to serve the dashboard over HTTPS" })).toHaveAttribute("href", expect.stringContaining("reaching-the-dashboard"));
    // An administrator may also allow it, in Settings, Security.
    expect(screen.getByRole("link", { name: /Allow the terminal over plain HTTP/ })).toHaveAttribute("href", "#/settings/security");
    // The action is there, and off, with its reason; no terminal opens.
    const add = screen.getByRole("button", { name: "New terminal" });
    expect(add).toBeDisabled();
    expect(add).toHaveAccessibleDescription("Needs HTTPS: the dashboard is on plain HTTP.");
    expect(screen.queryByRole("tablist", { name: "Terminals" })).not.toBeInTheDocument();
  });

  it("opens the terminals when the hub does not flag the transport", async () => {
    ssh = { state: "on", username: "regulus-ssh", terminal_insecure: false };
    await open();
    expect(await screen.findByRole("tablist", { name: "Terminals" })).toBeInTheDocument();
    expect(screen.queryByText("The terminal needs HTTPS")).not.toBeInTheDocument();
  });

  it("says the HTTPS need in Italian", async () => {
    window.localStorage.setItem("regulus.language", "it");
    ssh = { state: "on", terminal_insecure: true };
    const u = userEvent.setup();
    mockHub(web);
    render(
      <LanguageProvider>
        <SessionContext.Provider value={{ user: termAdmin, signOut: () => Promise.resolve(), expired: vi.fn() }}>
          <LiveProvider>
            <ServerPage id="web1" />
          </LiveProvider>
        </SessionContext.Provider>
      </LanguageProvider>,
    );
    await u.click(await screen.findByRole("tab", { name: "Terminale SSH" }));
    expect(await screen.findByText("Il terminale richiede HTTPS")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Nuovo terminale" })).toBeDisabled();
  });

  it("draws no terminal part for a role without terminal.open, and never asks for the SSH state", async () => {
    ssh = { state: "on" };
    const operator: User = { ...admin, role: "operator", permissions: ADMIN_PERMISSIONS.filter((p) => p !== "terminal.open") };
    await openWindow(web, [web], operator);
    expect(screen.queryByRole("tab", { name: "SSH terminal" })).not.toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "File editor" })).not.toBeInTheDocument();
    expect(document.querySelector(".term-tabs")).toBeNull();
    const fetched = (fetch as unknown as { mock: { calls: string[][] } }).mock.calls.map((c) => c[0]);
    expect(fetched.some((p) => p.endsWith("/ssh"))).toBe(false);
  });

  it("is in Italian", async () => {
    window.localStorage.setItem("regulus.language", "it");
    ssh = { state: "off" };
    const u = userEvent.setup();
    mockHub(web);
    render(
      <LanguageProvider>
        <SessionContext.Provider value={{ user: termAdmin, signOut: () => Promise.resolve(), expired: vi.fn() }}>
          <LiveProvider>
            <ServerPage id="web1" />
          </LiveProvider>
        </SessionContext.Provider>
      </LanguageProvider>,
    );
    await u.click(await screen.findByRole("tab", { name: "Terminale SSH" }));
    expect(await screen.findByText("L'accesso SSH è spento su questo nodo")).toBeInTheDocument();
    expect(screen.getByText("SSH spento")).toBeInTheDocument();
  });
});

describe("what the node telemetry remembers (#614)", () => {
  it("keeps Load avg and the level off across windows and reloads, with a default in Settings", async () => {
    const u = userEvent.setup();
    await openWindow(web);
    await u.click(screen.getByRole("button", { name: "Load avg" }));
    await u.click(screen.getByRole("button", { name: "Essentials" }));
    expect(window.localStorage.getItem("regulus.node.loadAvg")).toBe("off");
    expect(window.localStorage.getItem("regulus.node.level")).toBe("essentials");
    cleanup();
    // Another node window, as after a reload: the choice is still there.
    await openWindow({ ...web, id: "web1" });
    expect(screen.getByRole("button", { name: "Load avg" })).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByRole("button", { name: "Essentials" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.queryByText("1.50 / 1.25 / 1.00")).not.toBeInTheDocument();
  });

  it("uses the default of Settings when the person has made no choice, and the own choice wins over it", async () => {
    window.localStorage.setItem("regulus.node.loadAvg.default", "off");
    window.localStorage.setItem("regulus.node.level.default", "urgent");
    const u = userEvent.setup();
    await openWindow(web);
    expect(screen.getByRole("button", { name: "Load avg" })).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByRole("button", { name: "Urgent only" })).toHaveAttribute("aria-pressed", "true");
    await u.click(screen.getByRole("button", { name: "Load avg" }));
    expect(screen.getByRole("button", { name: "Load avg" })).toHaveAttribute("aria-pressed", "true");
    expect(window.localStorage.getItem("regulus.node.loadAvg")).toBe("on");
  });

  it("reads a level stored as \"partial\" before #613 as Essentials, with CPU and memory", async () => {
    window.localStorage.setItem("regulus.node.level", "partial");
    await openWindow(web);
    expect(screen.getByRole("button", { name: "Essentials" })).toHaveAttribute("aria-pressed", "true");
    expect(Array.from(document.querySelectorAll("[data-metric]")).map((c) => (c as HTMLElement).dataset.metric)).toEqual(["cpu", "ram"]);
    cleanup();
    window.localStorage.clear();
    window.localStorage.setItem("regulus.node.level.default", "partial");
    window.localStorage.setItem("regulus.node.essentials.default", "net,bogus");
    await openWindow(web);
    expect(screen.getByRole("button", { name: "Essentials" })).toHaveAttribute("aria-pressed", "true");
    expect(Array.from(document.querySelectorAll("[data-metric]")).map((c) => (c as HTMLElement).dataset.metric)).toEqual(["net"]);
  });

  it("still works when the browser refuses to store", async () => {
    const u = userEvent.setup();
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new Error("blocked");
    });
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("blocked");
    });
    await openWindow(web);
    await u.click(screen.getByRole("button", { name: "Load avg" }));
    expect(screen.getByRole("button", { name: "Load avg" })).toHaveAttribute("aria-pressed", "false");
    vi.restoreAllMocks();
  });
});

describe("reading the telemetry charts at a point (#615)", () => {
  it("shows the value and the time under the pointer on every card, with its unit", async () => {
    await openWindow(web);
    await waitFor(() => expect(within(card("cpu")).getByText("82%")).toBeInTheDocument());
    for (const [id, text] of [
      ["cpu", "82%"],
      ["ram", "25% (2.0 GiB of 8.0 GiB)"],
      ["disk", "30%"],
    ] as const) {
      const plot = card(id).querySelector(".chart-hover") as HTMLElement;
      plot.getBoundingClientRect = () => ({ left: 0, top: 0, right: 100, bottom: 30, width: 100, height: 30, x: 0, y: 0, toJSON: () => ({}) });
      fireEvent.pointerMove(plot, { clientX: 40 });
      expect(card(id).querySelector(".chart-tip-value")).toHaveTextContent(text);
      expect(card(id).querySelector(".chart-cursor")).not.toBeNull();
      fireEvent.pointerLeave(plot);
      expect(card(id).querySelector(".chart-tip")).toBeNull();
    }
    // The keyboard reaches the network card as well.
    const net = card("net").querySelector(".chart-hover") as HTMLElement;
    expect(net).toHaveAttribute("tabindex", "0");
  });
});
