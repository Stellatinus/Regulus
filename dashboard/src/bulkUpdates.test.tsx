import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Agent, AptRun, AptServer, AptStatus, RolloutAgent, RolloutStatus, User } from "./api";
import { LiveProvider } from "./live";
import { ServersPage } from "./nodes";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS, VIEWER_PERMISSIONS } from "./test-users";

// Actions on several nodes of the Nodes page (#883): the checkbox per node, the
// bar with the count, Refresh list, Upgrade all, Upgrade security, Update Mesh and
// Update all, the nodes that are skipped, the progress of each and the summary.
// What the per-server cards of Settings, Mesh updates did is covered here.

const now = new Date().toISOString();
const admin: User = { username: "ana", role: "admin", permissions: ADMIN_PERMISSIONS, created_at: now, disabled: false, two_factor: false };
const viewer: User = { username: "eve", role: "viewer", permissions: VIEWER_PERMISSIONS, created_at: now, disabled: false, two_factor: false };

const node = (id: string, name: string, extra: Partial<Agent> = {}): Agent => ({
  id,
  name,
  version: "0.1.0",
  status: "connected",
  hostname: `${id}.lan`,
  os: "linux",
  connected_at: now,
  last_heartbeat: now,
  metrics_at: now,
  uptime_seconds: 100,
  ...extra,
});

const hub = node("local", "Hub", { role: "hub", version: "0.2.0" });
const web1 = node("web1", "Web1");
const web2 = node("web2", "Web2");
const db = node("db1", "Database", { status: "offline", last_heartbeat: null, uptime_seconds: null });
const noApt = node("nas", "Nas");
const only = node("old", "Oldie", { update_only: true, compatibility: "too_old" });
const fleet = [hub, web1, web2, db, noApt, only];
let fleetOverride: Agent[] | null = null;

const pkgs = [
  { name: "libssl3", old_version: "3.0.2-1", new_version: "3.0.2-2", security: true },
  { name: "tzdata", old_version: "2024a", new_version: "2024b", security: false },
];
const aptServer = (id: string, extra: Partial<AptServer> = {}): AptServer => ({
  id,
  hostname: id,
  reporting: true,
  supported: true,
  refreshed_at: now,
  upgradable: 2,
  security: 1,
  held: 0,
  reboot_required: false,
  fresh: true,
  packages: pkgs,
  ...extra,
});

const candidate = (id: string, extra: Partial<RolloutAgent> = {}): RolloutAgent => ({ id, hostname: `${id}.lan`, from: "0.1.0", status: "pending", ...extra });

interface State {
  apt: AptStatus;
  rollout: RolloutStatus;
}
let state: State;
let calls: { method: string; path: string; body?: unknown }[];

const idle: RolloutStatus = { target: "0.2.0", state: "idle", candidates: [], agents: [], started_at: null, finished_at: null };

function freshState(): State {
  return {
    apt: {
      servers: [aptServer("local", { upgradable: 0, security: 0, packages: [] }), aptServer("web1"), aptServer("web2", { upgradable: 1, security: 0, packages: [pkgs[1]] }), aptServer("nas", { reporting: false, packages: [] })],
      run: null,
    },
    rollout: { ...idle, candidates: [candidate("web1"), candidate("web2"), candidate("old")] },
  };
}

type Post = (body: unknown) => unknown;
function mockHub(posts: Record<string, Post> = {}) {
  calls = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = init?.body ? (JSON.parse(init.body as string) as unknown) : undefined;
      calls.push({ method, path, body });
      const key = `${method} ${path}`;
      const get: Record<string, unknown> = {
        "GET /api/agents?all=true": fleetOverride ?? fleet,
        "GET /api/agents": (fleetOverride ?? fleet).filter((a) => a.status === "connected"),
        "GET /api/agents/listener": { enabled: true, editable: true },
        "GET /api/layout": { layout: null, updated_at: null },
        "GET /api/updates/apt": state.apt,
        "GET /api/updates/rollout": state.rollout,
      };
      const data = key in get ? get[key] : posts[key] ? posts[key](body) : undefined;
      if (data === undefined) return Promise.resolve({ ok: false, status: 404, json: () => Promise.resolve({ error: "not found" }) });
      return Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(data) });
    }),
  );
}

function renderPage(user: User = admin) {
  return render(
    <SessionContext.Provider value={{ user, signOut: () => Promise.resolve(), expired: vi.fn() }}>
      <LiveProvider>
        <ServersPage />
      </LiveProvider>
    </SessionContext.Provider>,
  );
}

const run = (kind: AptRun["kind"], servers: AptRun["servers"], extra: Partial<AptRun> = {}): AptRun => ({ kind, state: "running", servers, started_at: "2026-12-09T10:00:00Z", finished_at: null, ...extra });

beforeEach(() => {
  window.localStorage.clear();
  window.localStorage.setItem("regulus.nodesView", "compact");
  window.location.hash = "#/servers";
  state = freshState();
  fleetOverride = null;
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  window.location.hash = "";
});

const tick = (name: string) => screen.getByRole("checkbox", { name: `Select ${name}` });
const toolbar = () => screen.getByRole("toolbar", { name: "Actions on the selected nodes" });

describe("selecting nodes", () => {
  it("draws no checkbox for a person without core.update, and reads nothing about packages", async () => {
    mockHub();
    renderPage(viewer);
    await screen.findByRole("link", { name: "Open the node Web1" });
    expect(screen.queryAllByRole("checkbox")).toHaveLength(0);
    expect(calls.some((c) => c.path.startsWith("/api/updates"))).toBe(false);
  });

  it("ticks nodes in the list and in the cards, with a bar that counts them", async () => {
    mockHub();
    const user = userEvent.setup();
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web1" });
    expect(screen.queryByRole("toolbar")).toBeNull();
    await user.click(tick("Web1"));
    await user.click(tick("Web2"));
    expect(within(toolbar()).getByText("2 selected")).toBeInTheDocument();
    // The link of the row is not what the tick does.
    expect(window.location.hash).toBe("#/servers");
    for (const name of ["Refresh list", "Upgrade all", "Upgrade security", "Update Mesh", "Update all"]) {
      expect(within(toolbar()).getByRole("button", { name })).toBeInTheDocument();
    }
    // The cards have the same tick; the selection stays when the view changes.
    await user.click(screen.getByRole("button", { name: "Grid view (cards)" }));
    expect(document.querySelector(".servers-grid")).not.toBeNull();
    expect(tick("Web1")).toBeChecked();
    await user.click(tick("Web1"));
    expect(within(toolbar()).getByText("1 selected")).toBeInTheDocument();
  });

  it("selects all of the filtered list, keeps the selection when the filter changes, and Escape clears it", async () => {
    mockHub();
    const user = userEvent.setup();
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web1" });
    await user.type(screen.getByRole("searchbox"), "web");
    await user.click(screen.getByRole("checkbox", { name: "Select all shown" }));
    expect(within(toolbar()).getByText("2 selected")).toBeInTheDocument();
    expect(screen.getByRole("checkbox", { name: "Select all shown" })).toBeChecked();

    // Another filter: the two stay selected and the bar says they are hidden.
    await user.clear(screen.getByRole("searchbox"));
    await user.type(screen.getByRole("searchbox"), "database");
    expect(within(toolbar()).getByText("2 selected, 2 not shown by the filter")).toBeInTheDocument();
    expect(screen.getByRole("checkbox", { name: "Select all shown" })).not.toBeChecked();
    await user.clear(screen.getByRole("searchbox"));
    expect(tick("Web1")).toBeChecked();

    // A second click on select-all takes the shown ones off.
    await user.click(screen.getByRole("checkbox", { name: "Select all shown" }));
    expect(screen.getByRole("checkbox", { name: "Select all shown" })).toBeChecked();
    await user.click(screen.getByRole("checkbox", { name: "Select all shown" }));
    expect(screen.queryByRole("toolbar")).toBeNull();

    await user.click(tick("Web1"));
    expect(screen.getByRole("toolbar")).toBeInTheDocument();
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("toolbar")).toBeNull();
    expect(tick("Web1")).not.toBeChecked();

    await user.click(tick("Web1"));
    await user.click(within(toolbar()).getByRole("button", { name: "Clear selection" }));
    expect(screen.queryByRole("toolbar")).toBeNull();
  });
});

describe("Refresh list", () => {
  it("refreshes the nodes that can, names the ones it skips, follows each and sums up", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const running = run("refresh", [
      { id: "web1", status: "running" },
      { id: "web2", status: "pending" },
    ]);
    mockHub({ "POST /api/updates/apt/refresh": () => ({ ...state.apt, run: (state.apt.run = running) }) });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web1" });
    for (const n of ["Web1", "Web2", "Database", "Nas", "Oldie"]) await user.click(tick(n));
    await waitFor(() => expect(screen.getByRole("button", { name: "Refresh list" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "Refresh list" }));

    await waitFor(() => expect(calls).toContainEqual({ method: "POST", path: "/api/updates/apt/refresh", body: { agents: ["web1", "web2"] } }));
    // The selection is cleared by the action; each node shows its bar.
    expect(screen.queryByRole("toolbar")).toBeNull();
    expect(await screen.findByRole("status", { name: "Progress of Web1" })).toHaveTextContent("working");
    expect(screen.getByRole("status", { name: "Progress of Web2" })).toHaveTextContent("waiting");
    expect(screen.getByRole("button", { name: "Stop" })).toBeInTheDocument();

    state.apt = { ...state.apt, run: { ...running, state: "done", finished_at: now, servers: [{ id: "web1", status: "done" }, { id: "web2", status: "failed", message: "apt-get update failed" }] } };
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2100);
    });
    const summary = await screen.findByRole("group", { name: "Update of several nodes" });
    expect(summary).toHaveTextContent("Refresh list: finished");
    expect(summary).toHaveTextContent("1 of 5 nodes done, 1 failed, 3 skipped.");
    expect(within(summary).getByRole("list", { name: "Nodes that failed" })).toHaveTextContent("Web2: apt-get update failed");
    const skipped = within(summary).getByRole("list", { name: "Nodes skipped" });
    expect(skipped).toHaveTextContent("Database: offline");
    expect(skipped).toHaveTextContent("Nas: does not report packages, or has no apt");
    expect(skipped).toHaveTextContent("Oldie: connected only to be updated");
    expect(summary).toHaveTextContent("which is not an error");
    // The bar of a node stays until the summary is closed.
    expect(screen.getByRole("status", { name: "Progress of Web1" })).toHaveTextContent("done");
    await user.click(within(summary).getByRole("button", { name: "Close summary" }));
    expect(screen.queryByRole("group", { name: "Update of several nodes" })).toBeNull();
    expect(screen.queryByRole("status", { name: "Progress of Web1" })).toBeNull();
  });

  it("says so when no ticked node can take the action", async () => {
    mockHub();
    const user = userEvent.setup();
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web1" });
    await user.click(tick("Database"));
    await user.click(tick("Nas"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Refresh list" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "Refresh list" }));
    const summary = await screen.findByRole("group", { name: "Update of several nodes" });
    expect(summary).toHaveTextContent("No selected node can take this action.");
    expect(summary).toHaveTextContent("Database: offline");
    expect(calls.some((c) => c.method === "POST")).toBe(false);
  });
});

describe("Upgrade all and Upgrade security", () => {
  it("asks first, with what the dry run says, and applies to the nodes with something to upgrade", async () => {
    mockHub({ "POST /api/updates/apt/apply": () => ({ ...state.apt, run: (state.apt.run = run("apply", [{ id: "web1", status: "running" }], { scope: "security" })) }) });
    const user = userEvent.setup();
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web1" });
    for (const n of ["Hub", "Web1", "Web2", "Database"]) await user.click(tick(n));
    await waitFor(() => expect(screen.getByRole("button", { name: "Upgrade security" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "Upgrade security" }));

    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("Apply security updates");
    expect(dialog).toHaveTextContent("Dry run (apt-get -s upgrade)");
    expect(dialog).toHaveTextContent("libssl3: 3.0.2-1 → 3.0.2-2 (security)");
    expect(dialog).not.toHaveTextContent("tzdata");
    // Web2 has no security update, the hub has none at all, Database is offline.
    expect(dialog).toHaveTextContent("Web2: nothing to upgrade for this choice.");
    expect(dialog).toHaveTextContent("do not report packages, or have no apt");
    expect(calls.some((c) => c.path === "/api/updates/apt/apply")).toBe(false);
    await user.click(within(dialog).getByRole("button", { name: "Apply to this server" }));
    await waitFor(() => expect(calls).toContainEqual({ method: "POST", path: "/api/updates/apt/apply", body: { agents: ["web1"], scope: "security", confirm: true } }));
    expect(await screen.findByRole("status", { name: "Progress of Web1" })).toBeInTheDocument();
    expect(screen.queryByRole("toolbar")).toBeNull();
  });

  it("does not apply while the lists are old, and can be cancelled", async () => {
    state.apt.servers = [aptServer("web1", { fresh: false })];
    mockHub();
    const user = userEvent.setup();
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web1" });
    await user.click(tick("Web1"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Upgrade all" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "Upgrade all" }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("were not refreshed in the last hour");
    expect(within(dialog).getByRole("button", { name: "Apply to this server" })).toBeDisabled();
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(calls.some((c) => c.method === "POST")).toBe(false);
    // Cancelling keeps the selection.
    expect(tick("Web1")).toBeChecked();
  });

  it("warns outside the maintenance window and names every node when several are ticked", async () => {
    state.apt.window = { start: "03:00", end: "05:00", open: false };
    mockHub();
    const user = userEvent.setup();
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web1" });
    await user.click(screen.getByRole("checkbox", { name: "Select all shown" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Upgrade all" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "Upgrade all" }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("outside the maintenance window you set (03:00 to 05:00, hub time)");
    expect(dialog).toHaveTextContent("on 2 servers, one at a time, and stops at the first failure");
    expect(dialog).toHaveTextContent("Web1");
    expect(dialog).toHaveTextContent("tzdata: 2024a → 2024b");
    expect(within(dialog).getByRole("button", { name: "Apply to 2 servers" })).toBeEnabled();
  });

  it("stops a run that works", async () => {
    state.apt.run = run("apply", [{ id: "web1", status: "running" }, { id: "web2", status: "pending" }], { scope: "all" });
    mockHub({ "POST /api/updates/apt/stop": () => ({ ...state.apt, run: (state.apt.run = { ...(state.apt.run as AptRun), state: "stopped", servers: [{ id: "web1", status: "done" }, { id: "web2", status: "skipped", code: "apt_stopped", message: "not reached: the run stopped" }] }) }) });
    const user = userEvent.setup();
    renderPage();
    // A run another administrator started shows its bars on the nodes it works on.
    expect(await screen.findByRole("status", { name: "Progress of Web1" })).toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: "Stop" }));
    await waitFor(() => expect(calls).toContainEqual({ method: "POST", path: "/api/updates/apt/stop", body: {} }));
  });

  it("leaves out the package actions on a hub without them, and still offers Mesh", async () => {
    mockHub();
    // A hub that does not have the endpoint answers 404.
    const original = globalThis.fetch;
    vi.stubGlobal("fetch", vi.fn((path: string, init?: RequestInit) => (path === "/api/updates/apt" ? Promise.resolve({ ok: false, status: 404, json: () => Promise.resolve({}) }) : (original as typeof fetch)(path, init))));
    const user = userEvent.setup();
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web1" });
    await user.click(tick("Web1"));
    await waitFor(() => expect(screen.queryByRole("button", { name: "Refresh list" })).toBeNull());
    expect(screen.getByRole("button", { name: "Update Mesh" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Upgrade all" })).toBeNull();
  });
});

describe("Update Mesh", () => {
  it("asks once for the group, updates the nodes that are behind and skips the rest", async () => {
    const started = "2026-12-09T11:00:00Z";
    mockHub({
      "POST /api/updates/rollout": () => (state.rollout = { ...state.rollout, state: "running", started_at: started, wave_size: 3, agents: [{ ...candidate("web1"), status: "installing" }, { ...candidate("web2"), status: "pending" }] }),
    });
    const user = userEvent.setup();
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web1" });
    for (const n of ["Hub", "Web1", "Web2", "Database", "Nas"]) await user.click(tick(n));
    await waitFor(() => expect(screen.getByRole("button", { name: "Update Mesh" })).toBeEnabled());
    // The hub's own server is not one of the nodes it updates.
    state.rollout.candidates = [candidate("web1"), candidate("web2")];
    await user.click(screen.getByRole("button", { name: "Update Mesh" }));
    const dialog = await screen.findByRole("alertdialog");
    expect(dialog).toHaveTextContent("Update the servers to 0.2.0");
    expect(within(dialog).getByRole("list", { name: "Servers behind" })).toHaveTextContent("Web1 runs 0.1.0");
    expect(dialog).toHaveTextContent("3 selected nodes cannot be updated now");
    // The focus starts on Cancel: an update is not one stray Enter away (#693).
    expect(within(dialog).getByRole("button", { name: "Cancel" })).toHaveFocus();
    await user.selectOptions(within(dialog).getByRole("combobox", { name: "At a time" }), "3");
    await user.click(within(dialog).getByRole("button", { name: "Confirm" }));
    await waitFor(() => expect(calls).toContainEqual({ method: "POST", path: "/api/updates/rollout", body: { wave_size: 3, agents: ["web1", "web2"] } }));
    expect(await screen.findByRole("status", { name: "Progress of Web1" })).toHaveTextContent("installing, waiting for it to come back");
    expect(screen.getByRole("status", { name: "Progress of Web2" })).toHaveTextContent("waiting");
  });

  it("does not offer Update Mesh or Update all while the hub is being updated (#823)", async () => {
    state.rollout = { ...idle, hub_updating: true, candidates: [candidate("web1")] };
    mockHub();
    const user = userEvent.setup();
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web1" });
    await user.click(tick("Web1"));
    expect(await screen.findByText("Update the hub first: the hub is being updated.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Update Mesh" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Update all" })).toBeDisabled();
  });

  it("names why a node is skipped: the hub, one that is current, one that cannot be updated", async () => {
    state.rollout = { ...idle, candidates: [candidate("web1")] };
    mockHub({ "POST /api/updates/rollout": () => (state.rollout = { ...idle, state: "done", started_at: "x", finished_at: now, agents: [{ ...candidate("web1"), status: "updated" }] }) });
    const user = userEvent.setup();
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web1" });
    for (const n of ["Hub", "Web1", "Nas"]) await user.click(tick(n));
    await waitFor(() => expect(screen.getByRole("button", { name: "Update Mesh" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "Update Mesh" }));
    await user.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Confirm" }));
    // Only Web1 was posted; the summary names the others and why.
    await waitFor(() => expect(calls).toContainEqual({ method: "POST", path: "/api/updates/rollout", body: { wave_size: 1, agents: ["web1"] } }));
    const summary = await screen.findByRole("group", { name: "Update of several nodes" });
    const skipped = within(summary).getByRole("list", { name: "Nodes skipped" });
    expect(skipped).toHaveTextContent("Hub: the hub itself");
    expect(skipped).toHaveTextContent("Nas: runs 0.1.0, which Regulus Mesh cannot update");
  });

  it("asks first when that lowers the level, and takes the yes for the group", async () => {
    state.rollout = { ...idle, target: "0.2.0-alpha.1", target_level: "alpha", lowers_level: 2, candidates: [candidate("web1"), candidate("web2")] };
    mockHub({ "POST /api/updates/rollout": () => (state.rollout = { ...state.rollout, state: "running", started_at: "t", agents: [] }) });
    const user = userEvent.setup();
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web1" });
    await user.click(screen.getByRole("checkbox", { name: "Select all shown" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Update Mesh" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "Update Mesh" }));
    const dialog = await screen.findByRole("alertdialog");
    expect(within(dialog).getByRole("alert", { name: "Less stable level" })).toHaveTextContent("2 of the servers run a more stable level than alpha (0.1.0)");
    const button = within(dialog).getByRole("button", { name: "Confirm" });
    expect(button).toBeDisabled();
    await user.click(within(dialog).getByRole("checkbox", { name: /Force the move to a less stable release \(0\.1\.0 → 0\.2\.0 alpha 1\)/ }));
    expect(within(dialog).getByRole("link", { name: "What the levels mean" })).toHaveAttribute("href", expect.stringContaining("release-levels"));
    await user.click(button);
    await waitFor(() => expect(calls).toContainEqual({ method: "POST", path: "/api/updates/rollout", body: { wave_size: 1, confirm_lower_level: true, agents: ["web1", "web2"] } }));
  });

  it("says a beta server and an alpha hub the way a person says it, and lists servers that have not reconnected", async () => {
    state.rollout = { ...idle, target: "0.5.0-alpha.1", target_level: "alpha", lowers_level: 1, candidates: [candidate("web1", { from: "0.4.1-beta.4" })], waiting: [candidate("web2")] };
    mockHub();
    const user = userEvent.setup();
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web1" });
    await user.click(tick("Web1"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Update Mesh" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "Update Mesh" }));
    const dialog = await screen.findByRole("alertdialog");
    expect(within(dialog).getByRole("alert", { name: "Less stable level" })).toHaveTextContent("A server runs a more stable level than alpha (0.4.1 beta 4).");
    expect(dialog).toHaveTextContent("has not reconnected yet");
    expect(within(dialog).getByRole("list", { name: "Servers behind that are not connected" })).toHaveTextContent("web2.lan runs 0.1.0");
  });

  it("follows the rollout to the end, shows what failed and can stop it", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const started = "2026-12-09T11:00:00Z";
    const running: RolloutStatus = { ...idle, state: "running", started_at: started, agents: [{ ...candidate("web1"), status: "installing" }, { ...candidate("web2"), status: "pending" }] };
    mockHub({
      "POST /api/updates/rollout": () => (state.rollout = running),
      "POST /api/updates/rollout/stop": () => (state.rollout = { ...running, state: "stopped", agents: [{ ...candidate("web1"), status: "unknown", message: "stopped before the result was known" }, { ...candidate("web2"), status: "skipped" }] }),
    });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web1" });
    await user.click(tick("Web1"));
    await user.click(tick("Web2"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Update Mesh" })).toBeEnabled());
    state.rollout = { ...idle, candidates: [candidate("web1"), candidate("web2")] };
    await user.click(screen.getByRole("button", { name: "Update Mesh" }));
    await user.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Confirm" }));
    expect(await screen.findByRole("status", { name: "Progress of Web1" })).toBeInTheDocument();

    // The hub ends it: web1 came back with the old version and was rolled back.
    state.rollout = {
      ...running,
      state: "failed",
      finished_at: now,
      agents: [{ ...candidate("web1"), status: "failed", message: "the server came back with version 0.1.0: the update did not take and was rolled back" }, { ...candidate("web2"), status: "skipped" }],
    };
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2100);
    });
    const summary = await screen.findByRole("group", { name: "Update of several nodes" });
    expect(summary).toHaveTextContent("Update Mesh: stopped by a failure");
    expect(summary).toHaveTextContent("0 of 2 nodes done, 1 failed, 1 skipped.");
    expect(within(summary).getByRole("list", { name: "Nodes that failed" })).toHaveTextContent("Web1: the server came back with version 0.1.0");
    expect(within(summary).getByRole("list", { name: "Nodes skipped" })).toHaveTextContent("Web2: not reached: the run stopped");
    expect(screen.getByRole("status", { name: "Progress of Web1" })).toHaveTextContent("failed");
  });

  it("is cancelled by Escape and nothing is started (#693)", async () => {
    mockHub();
    const user = userEvent.setup();
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web1" });
    await user.click(tick("Web1"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Update Mesh" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "Update Mesh" }));
    expect(await screen.findByRole("alertdialog")).toBeInTheDocument();
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(calls.some((c) => c.method === "POST")).toBe(false);
    expect(tick("Web1")).toBeChecked();
  });

  it("never calls a server that has not reported its version current, and names it as skipped (#695)", async () => {
    fleetOverride = [hub, { ...web1, version: "" }, web2];
    state.rollout = { ...idle, candidates: [candidate("web2")] };
    mockHub({ "POST /api/updates/rollout": () => (state.rollout = { ...idle, state: "done", started_at: "x", finished_at: now, agents: [{ ...candidate("web2"), status: "updated" }] }) });
    const user = userEvent.setup();
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web2" });
    await user.click(tick("Web1"));
    await user.click(tick("Web2"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Update Mesh" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "Update Mesh" }));
    await user.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Confirm" }));
    const summary = await screen.findByRole("group", { name: "Update of several nodes" });
    expect(within(summary).getByRole("list", { name: "Nodes skipped" })).toHaveTextContent("Web1: has not reported its version yet");
  });

  it("stops a rollout", async () => {
    state.rollout = { ...idle, state: "running", started_at: "t", agents: [{ ...candidate("web1"), status: "installing" }] };
    mockHub({ "POST /api/updates/rollout/stop": () => (state.rollout = { ...state.rollout, state: "stopped", finished_at: now }) });
    const user = userEvent.setup();
    renderPage();
    await user.click(await screen.findByRole("button", { name: "Stop" }));
    await waitFor(() => expect(calls).toContainEqual({ method: "POST", path: "/api/updates/rollout/stop", body: {} }));
  });
});

describe("Update all", () => {
  it("applies the packages first and starts Mesh only when that run ended well", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const apply = run("apply", [{ id: "web1", status: "running" }], { scope: "all" });
    mockHub({
      "POST /api/updates/apt/apply": () => ({ ...state.apt, run: (state.apt.run = apply) }),
      "POST /api/updates/rollout": () => (state.rollout = { ...state.rollout, state: "running", started_at: "mesh-1", agents: [{ ...candidate("web1"), status: "offered" }] }),
    });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web1" });
    for (const n of ["Web1", "Database"]) await user.click(tick(n));
    state.rollout = { ...idle, candidates: [candidate("web1")] };
    await waitFor(() => expect(screen.getByRole("button", { name: "Update all" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "Update all" }));

    // One confirmation for the packages (the dry run), one for Mesh.
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("Apply all updates");
    await user.click(within(dialog).getByRole("button", { name: "Apply to this server" }));
    const meshDialog = await screen.findByRole("alertdialog");
    expect(meshDialog).toHaveTextContent("Mesh starts only when the packages run ended well");
    await user.click(within(meshDialog).getByRole("button", { name: "Confirm" }));
    await waitFor(() => expect(calls).toContainEqual({ method: "POST", path: "/api/updates/apt/apply", body: { agents: ["web1"], scope: "all", confirm: true } }));
    // Mesh has not started: the packages run is still going.
    expect(calls.some((c) => c.path === "/api/updates/rollout" && c.method === "POST")).toBe(false);
    expect(await screen.findByRole("status", { name: "Progress of Web1" })).toHaveTextContent("working");

    state.apt = { ...state.apt, run: { ...apply, state: "done", finished_at: now, servers: [{ id: "web1", status: "done" }] } };
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2100);
    });
    await waitFor(() => expect(calls).toContainEqual({ method: "POST", path: "/api/updates/rollout", body: { wave_size: 1, agents: ["web1"] } }));
    expect(await screen.findByRole("status", { name: "Progress of Web1" })).toHaveTextContent("fetching the update");

    state.rollout = { ...state.rollout, state: "done", finished_at: now, agents: [{ ...candidate("web1"), status: "updated" }] };
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2100);
    });
    const summary = await screen.findByRole("group", { name: "Update of several nodes" });
    expect(summary).toHaveTextContent("Update all: finished");
    expect(summary).toHaveTextContent("1 of 2 nodes done, 0 failed, 1 skipped.");
    expect(within(summary).getByRole("list", { name: "Nodes skipped" })).toHaveTextContent("Database: offline");
  });

  it("does not start Mesh when the packages step failed, and says so", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const apply = run("apply", [{ id: "web1", status: "running" }], { scope: "all" });
    mockHub({ "POST /api/updates/apt/apply": () => ({ ...state.apt, run: (state.apt.run = apply) }) });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    renderPage();
    await screen.findByRole("link", { name: "Open the node Web1" });
    await user.click(tick("Web1"));
    state.rollout = { ...idle, candidates: [candidate("web1")] };
    await waitFor(() => expect(screen.getByRole("button", { name: "Update all" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "Update all" }));
    await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Apply to this server" }));
    await user.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Confirm" }));
    await waitFor(() => expect(calls.some((c) => c.path === "/api/updates/apt/apply" && c.method === "POST")).toBe(true));

    state.apt = { ...state.apt, run: { ...apply, state: "failed", finished_at: now, servers: [{ id: "web1", status: "failed", message: "apt.upgrade failed: exit status 100" }] } };
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2100);
    });
    const summary = await screen.findByRole("group", { name: "Update of several nodes" });
    expect(summary).toHaveTextContent("Regulus Mesh was not started: the packages step did not end well.");
    expect(within(summary).getByRole("list", { name: "Nodes that failed" })).toHaveTextContent("Web1: apt.upgrade failed: exit status 100");
    expect(calls.some((c) => c.method === "POST" && c.path === "/api/updates/rollout")).toBe(false);
  });
});

describe("in Italian", () => {
  it("has the bar, the actions and the summary in Italian", async () => {
    window.localStorage.setItem("regulus.language", "it");
    mockHub({ "POST /api/updates/apt/refresh": () => ({ ...state.apt, run: (state.apt.run = run("refresh", [{ id: "web1", status: "running" }])) }) });
    const user = userEvent.setup();
    const { LanguageProvider } = await import("./i18n");
    render(
      <LanguageProvider>
        <SessionContext.Provider value={{ user: admin, signOut: () => Promise.resolve(), expired: vi.fn() }}>
          <LiveProvider>
            <ServersPage />
          </LiveProvider>
        </SessionContext.Provider>
      </LanguageProvider>,
    );
    await screen.findByRole("link", { name: "Apri il nodo Web1" });
    await user.click(screen.getByRole("checkbox", { name: "Seleziona tutti i visibili" }));
    const bar = screen.getByRole("toolbar", { name: "Azioni sui nodi selezionati" });
    expect(within(bar).getByText("6 selezionati")).toBeInTheDocument();
    for (const name of ["Aggiorna la lista", "Aggiorna tutto", "Aggiorna la sicurezza", "Aggiorna Mesh", "Aggiorna tutto subito"]) {
      expect(within(bar).getByRole("button", { name })).toBeInTheDocument();
    }
    await user.click(within(bar).getByRole("button", { name: "Aggiorna la lista" }));
    expect(await screen.findByRole("group", { name: "Aggiornamento di più nodi" })).toHaveTextContent(/saltati/);
  });
});
