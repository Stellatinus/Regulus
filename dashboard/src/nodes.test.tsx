import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Agent, User } from "./api";
import { LiveProvider } from "./live";
import { Shell } from "./chrome";
import { ServersPage } from "./nodes";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS } from "./test-users";
import { AgentList } from "./AgentList";
import { naturalType } from "./nodeTypes";
import { FakeSocket } from "./fake-socket";

const now = new Date().toISOString();
const admin: User = { username: "ana", role: "admin", permissions: ADMIN_PERMISSIONS, created_at: now, disabled: false, two_factor: false };

const base: Agent = {
  id: "web1",
  name: "Web",
  version: "0.1.0",
  status: "connected",
  hostname: "web1.lan",
  os: "linux",
  os_version: "Ubuntu 24.04",
  arch: "amd64",
  connected_at: now,
  last_heartbeat: now,
  metrics_at: now,
  uptime_seconds: 3700,
};
const hub: Agent = { ...base, id: "local", name: "Hub", role: "hub", hostname: "hub.lan" };
const db: Agent = { ...base, id: "db1", name: "Database", hostname: "db1.lan", status: "offline", last_heartbeat: null, uptime_seconds: null };
const behind: Agent = { ...base, id: "old", name: "Behind", hostname: "old.lan", compatibility: "behind" };

type Handler = (body?: unknown) => { status?: number; data?: unknown };

function mockHub(agents: Agent[], extra: Record<string, Handler> = {}) {
  const calls: { method: string; path: string; body?: unknown }[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = init?.body ? JSON.parse(init.body as string) : undefined;
      calls.push({ method, path, body });
      const handlers: Record<string, Handler> = {
        "GET /api/agents?all=true": () => ({ data: agents }),
        "GET /api/agents": () => ({ data: agents.filter((a) => a.status === "connected") }),
        "GET /api/agents/listener": () => ({ data: { enabled: true, editable: true } }),
        "GET /api/layout": () => ({ data: { layout: null, updated_at: null } }),
        ...Object.fromEntries(agents.map((a) => [`GET /api/agents/${a.id}`, () => ({ data: a })])),
        ...extra,
      };
      const { status = 200, data } = handlers[`${method} ${path}`]?.(body) ?? { status: 404, data: { error: "not found" } };
      return Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data) });
    }),
  );
  return calls;
}

function renderPage(page: React.ReactNode, user: User = admin) {
  return render(
    <SessionContext.Provider value={{ user, signOut: () => Promise.resolve(), expired: vi.fn() }}>
      <LiveProvider>{page}</LiveProvider>
    </SessionContext.Provider>,
  );
}

beforeEach(() => {
  FakeSocket.reset();
  window.localStorage.clear();
  window.location.hash = "#/servers";
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  window.location.hash = "";
});

describe("the Nodes page", () => {
  it("searches by name, host and type, and says how many nodes are shown", async () => {
    mockHub([hub, base, db]);
    const user = userEvent.setup();
    renderPage(<ServersPage />);

    await screen.findByRole("link", { name: "Open the node Web" });
    await user.type(screen.getByRole("searchbox"), "db1");
    expect(screen.getByRole("status", { name: "1 of 3 nodes shown" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Open the node Web" })).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open the node Database" })).toBeInTheDocument();

    await user.clear(screen.getByRole("searchbox"));
    await user.type(screen.getByRole("searchbox"), "primary hub");
    expect(screen.getByRole("link", { name: "Open the node Hub" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Open the node Web" })).not.toBeInTheDocument();

    await user.clear(screen.getByRole("searchbox"));
    await user.type(screen.getByRole("searchbox"), "nothing like this");
    expect(await screen.findByText("No node found")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Reset the filters" }));
    expect(screen.getAllByRole("link", { name: /Open the node/ })).toHaveLength(3);
  });

  it("filters by state, by update and by type from the filter popover", async () => {
    mockHub([hub, base, db, behind]);
    const user = userEvent.setup();
    renderPage(<ServersPage />);
    await screen.findByRole("link", { name: "Open the node Web" });

    // The popover is closed, so its chips are not on the page yet.
    expect(screen.queryByRole("button", { name: "Update available" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /Filter/ }));
    await user.click(screen.getByRole("button", { name: "offline" }));
    expect(screen.getAllByRole("link", { name: /Open the node/ })).toHaveLength(1);
    expect(screen.getByRole("link", { name: "Open the node Database" })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Update available" }));
    expect(screen.getByRole("link", { name: "Open the node Behind" })).toBeInTheDocument();
    expect(screen.getAllByRole("link", { name: /Open the node/ })).toHaveLength(1);

    await user.click(screen.getByRole("button", { name: "All" }));
    await user.click(screen.getByRole("button", { name: /Primary hub/ }));
    expect(screen.getAllByRole("link", { name: /Open the node/ })).toHaveLength(1);
    expect(screen.getByRole("link", { name: "Open the node Hub" })).toBeInTheDocument();
    // Two filters on at once: the button counts them.
    await user.click(screen.getByRole("button", { name: "offline" }));
    expect(await screen.findByText("No node found")).toBeInTheDocument();
  });

  it("switches between the grid, the list and the map, and remembers the choice", async () => {
    mockHub([hub, base, db]);
    const user = userEvent.setup();
    const first = renderPage(<ServersPage />);
    await screen.findByRole("link", { name: "Open the node Web" });
    expect(document.querySelector(".servers-grid")).not.toBeNull();

    await user.click(screen.getByRole("button", { name: "Compact view (list)" }));
    expect(document.querySelector(".servers-list")).not.toBeNull();
    expect(document.querySelector(".servers-grid")).toBeNull();

    await user.click(screen.getByRole("button", { name: "Topology view (map of the mesh)" }));
    expect(document.querySelector(".topology-wrapper")).not.toBeNull();
    // Every node is on the map and opens the same window.
    expect(screen.getAllByRole("link", { name: /Open the node/ })).toHaveLength(3);
    first.unmount();

    renderPage(<ServersPage />);
    await screen.findByRole("link", { name: "Open the node Web" });
    expect(document.querySelector(".topology-wrapper")).not.toBeNull();
    expect(screen.getByRole("button", { name: "Topology view (map of the mesh)" })).toHaveAttribute("aria-pressed", "true");
  });

  it("draws no empty line under a name with nothing to add, in the cards and in the list (#577)", async () => {
    // The hub has no alias and its host name is its name: nothing goes under it.
    const plainHub: Agent = { ...hub, name: "hub.lan" };
    mockHub([plainHub, { ...base, name: "renamed", hostname: "real-host" }]);
    const user = userEvent.setup();
    renderPage(<ServersPage />);
    await screen.findByRole("link", { name: "Open the node renamed" });
    for (const view of ["Cards view", "Compact view (list)"]) {
      if (view !== "Cards view") await user.click(screen.getByRole("button", { name: view }));
      const plain = screen.getByRole("link", { name: "Open the node hub.lan" });
      const aliased = screen.getByRole("link", { name: "Open the node renamed" });
      expect(plain.querySelector(".card-sub")).toBeNull();
      expect(aliased.querySelector(".card-sub")).toHaveTextContent("real-host");
    }
  });

  it("shows the node type from the hub registry in the Dashboard's Nodes list, or Not known when unset (#494, #1014)", async () => {
    mockHub([hub, { ...base, node_type: "compute" }, { ...base, id: "db1", name: "DB" }]);
    renderPage(<AgentList heading={false} />);
    const table = await screen.findByRole("table");
    expect(within(table).getByRole("columnheader", { name: "Type" })).toBeInTheDocument();
    expect(within(table).getByRole("columnheader", { name: "Node" })).toBeInTheDocument();
    expect(within(table).queryByRole("columnheader", { name: "Role" })).not.toBeInTheDocument();
    const row = (name: string) => within(table).getByRole("link", { name }).closest("tr") as HTMLElement;
    expect(within(row("Web")).getByText("Compute node")).toBeInTheDocument();
    expect(within(row("DB")).getByText("Not known")).toBeInTheDocument();
    expect(within(row("Web")).queryByText("agent")).not.toBeInTheDocument();
    expect(within(row("Hub")).getByText("Primary hub")).toBeInTheDocument();
  });

  it("opens a node in a window over the page, with the three parts of the node", async () => {
    mockHub([hub, base]);
    window.location.hash = "#/servers/web1";
    const user = userEvent.setup();
    renderPage(<ServersPage />);

    const dialog = await screen.findByRole("dialog", { name: /Web/ });
    // The list stays behind the window.
    expect(screen.getByRole("link", { name: "Open the node Hub" })).toBeInTheDocument();
    const parts = within(dialog).getByRole("tablist", { name: "What to show of the node" });
    expect(within(parts).getByRole("tab", { name: "General" })).toHaveAttribute("aria-selected", "true");

    // The states of the terminal itself are in nodeGeneral.test.tsx.
    expect(within(parts).getByRole("tab", { name: "SSH terminal" })).toBeInTheDocument();

    await user.click(within(parts).getByRole("tab", { name: "File editor" }));
    expect(within(dialog).getByText(/designed \(#237\) but not built yet/)).toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: "Download" })).toBeDisabled();

    await user.click(within(parts).getByRole("tab", { name: "General" }));
    expect(within(dialog).getByText("Real-time telemetry")).toBeInTheDocument();
  });

  it("draws neither the terminal nor the file editor without terminal.open (UX-3)", async () => {
    mockHub([hub, base]);
    window.location.hash = "#/servers/web1/terminal";
    renderPage(<ServersPage />, { ...admin, permissions: ADMIN_PERMISSIONS.filter((p) => p !== "terminal.open") });

    const dialog = await screen.findByRole("dialog", { name: /Web/ });
    const parts = within(dialog).getByRole("tablist", { name: "What to show of the node" });
    expect(within(parts).queryByRole("tab", { name: "SSH terminal" })).not.toBeInTheDocument();
    expect(within(parts).queryByRole("tab", { name: "File editor" })).not.toBeInTheDocument();
    expect(within(parts).getByRole("tab", { name: "General" })).toHaveAttribute("aria-selected", "true");
  });

  it("makes the page behind the node window inert while it is open, and gives it back when it closes (#611)", async () => {
    mockHub([hub, base]);
    window.location.hash = "#/servers/web1";
    const view = renderPage(<ServersPage />);
    await screen.findByRole("dialog", { name: /Web/ });
    expect(view.container).toHaveAttribute("inert");
    expect(document.querySelector(".node-backdrop")?.parentElement).not.toHaveAttribute("inert");
    view.unmount();
    expect(view.container).not.toHaveAttribute("inert");
    expect(document.querySelector(".node-backdrop")).toBeNull();
  });

  it("closes the node window with the button, with Escape and with a click outside", async () => {
    mockHub([hub, base]);
    const user = userEvent.setup();
    for (const how of ["button", "escape", "outside"]) {
      window.location.hash = "#/servers/web1";
      const view = renderPage(<ServersPage />);
      await screen.findByRole("dialog", { name: /Web/ });
      if (how === "button") await user.click(screen.getByRole("button", { name: "Close the node window" }));
      else if (how === "escape") await user.keyboard("{Escape}");
      else await user.click(document.querySelector(".node-backdrop") as HTMLElement);
      await waitFor(() => expect(window.location.hash).toBe("#/servers"));
      view.unmount();
    }
  });

  it("edits the name and node type in the hub registry (#1014)", async () => {
    const agents = [hub, base];
    const calls = mockHub(agents, {
      "PATCH /api/agents/web1": () => ({ status: 204 }),
      "PUT /api/agents/web1/node-type": (body) => {
        const nt = (body as { node_type: string }).node_type;
        agents[1] = { ...agents[1], node_type: nt || undefined };
        return { status: 200, body: { id: "web1", node_type: nt } };
      },
    });
    window.location.hash = "#/servers/web1";
    const user = userEvent.setup();
    renderPage(<ServersPage />);

    await screen.findByRole("dialog", { name: /Web/ });
    await user.click(screen.getByRole("button", { name: "Edit the node" }));
    const edit = screen.getByRole("dialog", { name: "Edit Web" });
    const name = within(edit).getByLabelText("Name");
    await user.clear(name);
    await user.type(name, "Frontend");
    await user.click(within(edit).getByRole("button", { name: /Storage/ }));
    await user.click(within(edit).getByRole("button", { name: "Save" }));

    await waitFor(() => expect(calls.find((c) => c.method === "PATCH")?.body).toEqual({ name: "Frontend" }));
    await waitFor(() => expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ node_type: "storage" }));
    expect(window.localStorage.getItem("regulus.nodeTypes")).toBeNull();
    // The window shows the new type from the hub registry.
    expect(await within(screen.getByRole("dialog", { name: /Web/ })).findByText("Storage / NAS")).toBeInTheDocument();
  });

  it("does not let the type of the hub change, nor the name of the built-in server", async () => {
    mockHub([hub, base]);
    window.location.hash = "#/servers/local";
    const user = userEvent.setup();
    renderPage(<ServersPage />);
    await screen.findByRole("dialog", { name: /Hub/ });
    await user.click(screen.getByRole("button", { name: "Edit the node" }));
    const edit = screen.getByRole("dialog", { name: "Edit Hub" });
    expect(within(edit).getByLabelText("Name")).toBeDisabled();
    expect(within(edit).getByText("The hub keeps its own type.")).toBeInTheDocument();
    expect(within(edit).queryByRole("button", { name: /Storage/ })).not.toBeInTheDocument();
  });
});

describe("naturalType", () => {
  it("gives the hub its look, and Not known when node_type is unset (#1014)", () => {
    expect(naturalType({ id: "local" })).toBe("hub");
    expect(naturalType({ id: "x", role: "hub" })).toBe("hub");
    expect(naturalType({ id: "x", role: "hub-redundant" })).toBe("hub-backup");
    expect(naturalType({ id: "x", role: "agent", node_type: "compute" })).toBe("compute");
    expect(naturalType({ id: "x", role: "agent" })).toBe("unknown");
    expect(naturalType({ id: "x", role: "something new" })).toBe("unknown");
  });
});

describe("the shell", () => {
  function renderShell(user: User = admin) {
    return render(
      <SessionContext.Provider value={{ user, signOut: () => Promise.resolve(), expired: vi.fn() }}>
        <LiveProvider createSocket={(url) => new FakeSocket(url)}>
          <Shell user={user} signOut={() => Promise.resolve()} expired={vi.fn()} />
        </LiveProvider>
      </SessionContext.Provider>,
    );
  }

  it("has the notch on top with the count of online servers, and the dock below", async () => {
    mockHub([hub, base, db]);
    renderShell();
    // While the stream is not up the pill says so, in the warning colour.
    expect(await screen.findByText("Connecting…")).toBeInTheDocument();
    await waitFor(() => expect(FakeSocket.last).toBeDefined());
    act(() => FakeSocket.last.open());
    expect(await screen.findByText("2/3 Online")).toBeInTheDocument();
    const dock = screen.getByRole("navigation", { name: "Main" });
    expect(within(dock).getAllByRole("link").map((l) => l.textContent)).toEqual(["Dashboard", "Nodes", "Disks", "Services", "Admin"]);
    expect(within(dock).getByRole("link", { name: "Nodes" })).toHaveAttribute("aria-current", "page");
  });

  it("shows only the dock sections the user may use", async () => {
    mockHub([hub]);
    renderShell({ ...admin, role: "viewer", permissions: ["servers.read"] });
    const dock = await screen.findByRole("navigation", { name: "Main" });
    expect(within(dock).queryByRole("link", { name: "Admin" })).not.toBeInTheDocument();
    // The plugin store is for those who manage plugins (#621).
    expect(within(dock).queryByRole("link", { name: "Services" })).not.toBeInTheDocument();
    mockHub([hub]);
    renderShell({ ...admin, role: "none", permissions: [] });
    expect(screen.getAllByRole("navigation", { name: "Main" }).at(-1)).not.toHaveTextContent("Services");
  });

  it("shows Automations in the dock only after the setting is switched on", async () => {
    mockHub([hub]);
    const user = userEvent.setup();
    window.location.hash = "#/settings/features";
    renderShell();
    const dock = await screen.findByRole("navigation", { name: "Main" });
    expect(within(dock).queryByRole("link", { name: "Automations" })).not.toBeInTheDocument();

    // The page of Settings is loaded when it is opened (#602).
    await user.click(await screen.findByRole("switch", { name: "Automations" }));
    expect(within(dock).getByRole("link", { name: "Automations" })).toHaveAttribute("href", "#/automations");
    expect(window.localStorage.getItem("regulus.feature.automations")).toBe("on");

    await user.click(within(dock).getByRole("link", { name: "Automations" }));
    expect(await screen.findByRole("heading", { name: /Mesh automations/ })).toBeInTheDocument();

    window.location.hash = "#/settings/features";
    await user.click(await screen.findByRole("switch", { name: "Automations" }));
    expect(within(dock).queryByRole("link", { name: "Automations" })).not.toBeInTheDocument();
  });

  it("offers the pages of Admin as tabs, one for each permission", async () => {
    mockHub([hub], {
      "GET /api/users": () => ({ data: [] }),
      "GET /api/roles": () => ({ data: { roles: [], permissions: [] } }),
      "GET /api/audit?limit=100": () => ({ data: [] }),
    });
    window.location.hash = "#/users/roles";
    renderShell();
    const tabs = await screen.findByRole("navigation", { name: "Admin", hidden: false });
    expect(within(tabs).getByRole("link", { name: "Roles and permissions" })).toHaveAttribute("aria-current", "page");
    expect(within(tabs).getByRole("link", { name: "Accounts" })).toHaveAttribute("href", "#/users");
    expect(within(tabs).getByRole("link", { name: "Recent activity" })).toHaveAttribute("href", "#/users/activity");
    // The Admin item of the dock stays lit on every tab, and Updates is not a tab any more.
    expect(within(screen.getByRole("navigation", { name: "Main" })).getByRole("link", { name: "Admin" })).toHaveAttribute("aria-current", "page");
    expect(within(tabs).queryByRole("link", { name: "Updates" })).not.toBeInTheDocument();
  });

  it("opens the account menu with Settings and sign out", async () => {
    mockHub([hub]);
    const user = userEvent.setup();
    renderShell();
    await user.click(await screen.findByRole("button", { name: /Account: ana/ }));
    expect(screen.queryByRole("menuitem", { name: "Account" })).not.toBeInTheDocument();
    expect(screen.getByRole("menuitem", { name: "Settings" })).toHaveAttribute("href", "#/settings");
    expect(screen.getByRole("menuitem", { name: "Sign out" })).toBeInTheDocument();
  });
});
