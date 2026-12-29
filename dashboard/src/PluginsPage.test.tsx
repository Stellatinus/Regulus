import userEvent from "@testing-library/user-event";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { PluginsStatus, User } from "./api";
import { FakeSocket } from "./fake-socket";
import { LanguageProvider } from "./i18n";
import { LiveProvider } from "./live";
import { PluginsPage } from "./PluginsPage";
import { SessionContext } from "./session";
import { VIEWER_PERMISSIONS } from "./test-users";

const viewer: User = { username: "eve", role: "viewer", permissions: VIEWER_PERMISSIONS, created_at: "", disabled: false, two_factor: false };

function mockPlugins(data: PluginsStatus, status = 200) {
  vi.stubGlobal(
    "fetch",
    vi.fn(() => Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data) })),
  );
}

function renderPage() {
  return render(
    <LanguageProvider>
      <SessionContext.Provider value={{ user: viewer, signOut: () => Promise.resolve(), expired: vi.fn() }}>
        <PluginsPage />
      </SessionContext.Provider>
    </LanguageProvider>,
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
  window.localStorage.clear();
});

describe("PluginsPage", () => {
  it("shows the hub's plugins with their state, and nothing about servers", async () => {
    mockPlugins({
      hub: {
        enabled: true,
        plugins: [
          { id: "example-hello", version: "0.1.0", state: "running", restarts: 0 },
          { id: "crasher", version: "1.0.0", state: "failed", restarts: 2, last_error: "exit status 1" },
        ],
      },
    });
    renderPage();
    await screen.findByText("example-hello");
    const hub = screen.getByRole("region", { name: /^Plugins/ });
    expect(screen.queryByRole("heading", { name: "Hub" })).not.toBeInTheDocument();
    expect(within(hub).getByText("example-hello")).toBeInTheDocument();
    expect(within(hub).getByText("running")).toBeInTheDocument();
    expect(within(hub).getByText("failed")).toBeInTheDocument();
    expect(within(hub).getByText("exit status 1")).toBeInTheDocument();
    expect(within(hub).getByText(/not started again until Regulus restarts/)).toBeInTheDocument();
    // One card for each plugin, with the count next to the title, like Apps (#902).
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
    expect(within(screen.getByRole("heading", { name: /^Plugins/ })).getByText("2")).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "crasher" })).toBeInTheDocument();
    // Plugins live on the hubs only (#496, #535): no section for servers.
    expect(screen.queryByRole("region", { name: "Servers" })).not.toBeInTheDocument();
    expect(screen.queryByText(/server reports plugins/i)).not.toBeInTheDocument();
  });

  it("lists a plugin that is only a page (Disks) as installed, and points an empty list to the Store", async () => {
    mockPlugins({ hub: { enabled: true, plugins: [{ id: "disks", version: "0.1.0", state: "loaded", restarts: 0 }] } });
    const { unmount } = renderPage();
    expect(await screen.findByText("disks")).toBeInTheDocument();
    expect(screen.getByText("installed")).toBeInTheDocument();
    unmount();
    mockPlugins({ hub: { enabled: true, plugins: [] } });
    renderPage();
    expect(await screen.findByText("No plugin is installed yet.")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open the Regulus Store" })).toHaveAttribute("href", "#/plugins/store");
    expect(screen.queryByText(/directory/i)).not.toBeInTheDocument();
  });

  it("says how to turn plugins on when the hub runs none", async () => {
    mockPlugins({ hub: { enabled: false, plugins: [] } });
    renderPage();
    expect(await screen.findByText(/set plugins_dir in the configuration/)).toBeInTheDocument();
  });

  it("shows an unknown state as it is, in Italian too", async () => {
    window.localStorage.setItem("regulus.language", "it");
    mockPlugins({ hub: { enabled: true, plugins: [{ id: "p", version: "1", state: "sleeping", restarts: 0 }] } });
    renderPage();
    expect(await screen.findByText("sleeping")).toBeInTheDocument();
    expect(screen.getByText(/Riavvii/)).toBeInTheDocument();
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
  });

  it("shows the memory of each process, and never 0 for what is not known (#603)", async () => {
    mockPlugins({
      hub: {
        enabled: true,
        plugins: [
          { id: "measured", version: "1", state: "running", restarts: 0, memory_bytes: 11 * 1024 * 1024 },
          { id: "unread", version: "1", state: "running", restarts: 0 },
          { id: "page", version: "1", state: "loaded", restarts: 0 },
        ],
      },
    });
    renderPage();
    const card = async (id: string) => within(await screen.findByRole("region", { name: id }));
    expect((await card("measured")).getByText(/Memory: 11\.0 MiB/)).toBeInTheDocument();
    expect((await card("unread")).getByText(/Memory: not known/)).toBeInTheDocument();
    expect((await card("page")).getByText(/Memory: no process of its own/)).toBeInTheDocument();
  });

  it("lists a directory that is not a usable plugin, with its error", async () => {
    mockPlugins({
      hub: {
        enabled: true,
        plugins: [{ id: "broken", version: "", state: "invalid", restarts: 0, last_error: "plugin.yaml: id is required" }],
      },
    });
    renderPage();
    const hub = await screen.findByRole("region", { name: /^Plugins/ });
    expect(await within(hub).findByText("broken")).toBeInTheDocument();
    expect(within(hub).getByText("broken")).toBeInTheDocument();
    expect(within(hub).getByText("invalid")).toBeInTheDocument();
    expect(within(hub).getByText("plugin.yaml: id is required")).toBeInTheDocument();
    expect(within(hub).getByText(/not a usable plugin/)).toBeInTheDocument();
  });

  it("reads the plugins again when the stream says they changed, and does not poll", async () => {
    let current: PluginsStatus = {
      hub: { enabled: true, plugins: [{ id: "p", version: "1", state: "starting", restarts: 0 }] },
    };
    const fetchMock = vi.fn((path: string) => {
      const reply = (data: unknown) => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(data) });
      if (path === "/api/agents") return reply([]);
      if (path === "/api/plugins") return reply(current);
      return Promise.resolve({ ok: false, status: 404, json: () => Promise.resolve({}) });
    });
    vi.stubGlobal("fetch", fetchMock);
    const pluginCalls = () => fetchMock.mock.calls.filter(([path]) => path === "/api/plugins").length;
    render(
      <LanguageProvider>
        <SessionContext.Provider value={{ user: viewer, signOut: () => Promise.resolve(), expired: vi.fn() }}>
          <LiveProvider>
            <PluginsPage />
          </LiveProvider>
        </SessionContext.Provider>
      </LanguageProvider>,
    );
    expect(await screen.findByText("starting")).toBeInTheDocument();
    await waitFor(() => expect(FakeSocket.last).toBeDefined());
    act(() => FakeSocket.last.open());
    act(() => FakeSocket.last.send({ type: "snapshot", stale_after_seconds: 30, agents: [] }));
    await waitFor(() => expect(pluginCalls()).toBeGreaterThanOrEqual(2));

    // Nothing changes without an event: no request after the snapshot's.
    const settled = pluginCalls();
    await new Promise((r) => setTimeout(r, 400));
    expect(pluginCalls()).toBe(settled);

    current = {
      hub: { enabled: true, plugins: [{ id: "p", version: "1", state: "failed", restarts: 5, last_error: "exit status 7" }] },
    };
    act(() => FakeSocket.last.send({ type: "plugins.changed", source: "hub" }));
    expect(await screen.findByText("exit status 7")).toBeInTheDocument();
    expect(screen.getByText("failed")).toBeInTheDocument();
  });
});

// Remove in the Installed list (#596).
describe("PluginsPage, Remove", () => {
  const manager: User = { ...viewer, username: "ana", permissions: [...VIEWER_PERMISSIONS, "plugins.manage"] };
  const list = (plugins: PluginsStatus["hub"]["plugins"]): PluginsStatus => ({ hub: { enabled: true, plugins } });

  function mockHub(removal: { status: number; data: unknown }) {
    let plugins = [{ id: "disks", version: "0.1.0", state: "loaded", restarts: 0 }];
    const calls: string[] = [];
    const fn = vi.fn((path: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      calls.push(`${method} ${path}`);
      const reply = (status: number, data: unknown) => Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data) });
      if (method === "DELETE") {
        if (removal.status < 400) plugins = [];
        return reply(removal.status, removal.data);
      }
      if (path === "/api/plugins") return reply(200, list(plugins));
      if (path === "/api/store/progress") return reply(200, { progress: null });
      return reply(200, []);
    });
    vi.stubGlobal("fetch", fn);
    return calls;
  }

  const renderAs = (u: User) =>
    render(
      <LanguageProvider>
        <SessionContext.Provider value={{ user: u, signOut: () => Promise.resolve(), expired: vi.fn() }}>
          <PluginsPage />
        </SessionContext.Provider>
      </LanguageProvider>,
    );

  it("gives no button to a person who may not manage plugins", async () => {
    mockHub({ status: 200, data: {} });
    renderAs(viewer);
    await screen.findByText("disks");
    expect(screen.queryByRole("button", { name: /^Remove/ })).not.toBeInTheDocument();
  });

  it("asks first, and removes only after the second step; the list is read again", async () => {
    const calls = mockHub({ status: 200, data: { id: "disks" } });
    const u = userEvent.setup();
    renderAs(manager);
    await u.click(await screen.findByRole("button", { name: "Remove: disks" }));
    const dialog = screen.getByRole("dialog", { name: "Remove disks?" });
    expect(calls.some((c) => c.startsWith("DELETE"))).toBe(false);
    await u.click(within(dialog).getByRole("button", { name: "Remove disks" }));
    expect(await screen.findByText("disks was removed.")).toBeInTheDocument();
    expect(calls).toContain("DELETE /api/store/plugins/disks");
    await waitFor(() => expect(screen.queryByText("loaded")).not.toBeInTheDocument());
  });

  it("changes nothing when the person cancels", async () => {
    const calls = mockHub({ status: 200, data: {} });
    const u = userEvent.setup();
    renderAs(manager);
    await u.click(await screen.findByRole("button", { name: "Remove: disks" }));
    await u.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(calls.some((c) => c.startsWith("DELETE"))).toBe(false);
    expect(screen.getByText("disks")).toBeInTheDocument();
  });

  it("shows the reason when the hub refuses the removal, and keeps the plugin", async () => {
    mockHub({ status: 409, data: { error: "another plugin needs it", code: "busy" } });
    const u = userEvent.setup();
    renderAs(manager);
    await u.click(await screen.findByRole("button", { name: "Remove: disks" }));
    await u.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Remove disks" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(/Not removed/);
    expect(screen.getByText("disks")).toBeInTheDocument();
  });

  it("shows Host API counters with last times, effects with cap, and undoes an invertible effect in English and Italian", async () => {
    const calls: string[] = [];
    let effects = [
      {
        id: "eff-1",
        plugin_id: "mira",
        op: "notify.channel.create",
        target_id: "chan-1",
        inverse_op: "notify.channel.delete",
        created_at: new Date().toISOString(),
      },
    ];
    const fn = vi.fn((path: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      calls.push(`${method} ${path}`);
      const reply = (status: number, data: unknown) => Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data) });
      if (path === "/api/plugins") return reply(200, list([{ id: "mira", version: "1.0.0", state: "running", restarts: 0 }]));
      if (path === "/api/plugins/mira/mediation") {
        return reply(200, {
          counters: [
            {
              plugin_id: "mira",
              op: "notify.send",
              calls: 3,
              denied: 1,
              last_call_at: new Date().toISOString(),
              last_denied_at: new Date().toISOString(),
            },
          ],
          effects,
          effects_cap: 200,
        });
      }
      if (path === "/api/plugins/mira/grants") {
        return reply(200, { plugin_id: "mira", version: "1.0.0", requested: [], missing: [], pending_approval: false });
      }
      if (method === "POST" && path === "/api/plugins/mira/effects/eff-1/undo") {
        effects = [];
        return reply(200, { undone: "eff-1" });
      }
      return reply(200, {});
    });
    vi.stubGlobal("fetch", fn);

    const u = userEvent.setup();
    const { unmount } = renderAs(manager);
    await u.click(await screen.findByRole("button", { name: "Activity & grants" }));
    const dialog = await screen.findByRole("dialog", { name: "mira: activity & grants" });
    expect(await within(dialog).findByText("notify.send")).toBeInTheDocument();
    expect(within(dialog).getByText(/3 calls, 1 denied/)).toBeInTheDocument();
    expect(within(dialog).getByText(/last call/)).toBeInTheDocument();
    expect(within(dialog).getByText(/last denied/)).toBeInTheDocument();
    expect(within(dialog).getByText("1 of 200 recorded")).toBeInTheDocument();
    expect(within(dialog).getByText("chan-1")).toBeInTheDocument();

    await u.click(within(dialog).getByRole("button", { name: "Undo" }));
    await waitFor(() => expect(calls).toContain("POST /api/plugins/mira/effects/eff-1/undo"));
    expect(await within(dialog).findByText("No external effects recorded.")).toBeInTheDocument();
    unmount();

    // Italian translation (UX-1).
    window.localStorage.setItem("regulus.language", "it");
    renderAs(manager);
    await u.click(await screen.findByRole("button", { name: "Attività e permessi" }));
    const itDialog = await screen.findByRole("dialog", { name: "mira: attività e permessi" });
    expect(await within(itDialog).findByText(/3 chiamate, 1 rifiutate/)).toBeInTheDocument();
    expect(within(itDialog).getByText(/ultima chiamata/)).toBeInTheDocument();
    expect(within(itDialog).getByText("0 di 200 registrati")).toBeInTheDocument();
  });

  it("lets the administrator undo invertible effects from the removal dialog before removing", async () => {
    let plugins = [{ id: "mira", version: "1.0.0", state: "running", restarts: 0 }];
    const calls: string[] = [];
    const fn = vi.fn((path: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      calls.push(`${method} ${path}`);
      const reply = (status: number, data: unknown) => Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data) });
      if (path === "/api/plugins") return reply(200, list(plugins));
      if (path === "/api/store/progress") return reply(200, { progress: null });
      if (path === "/api/plugins/mira/mediation") {
        return reply(200, {
          counters: [],
          effects: [
            { id: "eff-inv", plugin_id: "mira", op: "notify.channel.create", target_id: "chan-1", inverse_op: "notify.channel.delete", created_at: new Date().toISOString() },
            { id: "eff-man", plugin_id: "mira", op: "host.file.write", target_id: "/tmp/out", created_at: new Date().toISOString() },
          ],
          effects_cap: 200,
        });
      }
      if (method === "POST" && path === "/api/plugins/mira/effects/eff-inv/undo") {
        return reply(200, { undone: "eff-inv" });
      }
      if (method === "DELETE" && path === "/api/store/plugins/mira") {
        plugins = [];
        return reply(200, { id: "mira" });
      }
      return reply(200, {});
    });
    vi.stubGlobal("fetch", fn);

    const u = userEvent.setup();
    renderAs(manager);
    await u.click(await screen.findByRole("button", { name: "Remove: mira" }));
    const dialog = await screen.findByRole("dialog", { name: "Remove mira?" });
    const checkbox = await within(dialog).findByRole("checkbox", { name: "Undo notify.channel.create on chan-1" });
    expect(within(dialog).getByText("host.file.write")).toBeInTheDocument();
    expect(within(dialog).getByText("/tmp/out")).toBeInTheDocument();
    await u.click(checkbox);
    await u.click(within(dialog).getByRole("button", { name: "Remove mira" }));

    expect(await screen.findByText("mira was removed.")).toBeInTheDocument();
    const undoIdx = calls.indexOf("POST /api/plugins/mira/effects/eff-inv/undo");
    const delIdx = calls.indexOf("DELETE /api/store/plugins/mira");
    expect(undoIdx).toBeGreaterThanOrEqual(0);
    expect(delIdx).toBeGreaterThan(undoIdx);
  });
});
