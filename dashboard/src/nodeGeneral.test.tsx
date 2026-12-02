import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Agent, MetricsPoint, User } from "./api";
import { FakeSocket } from "./fake-socket";
import { LanguageProvider } from "./i18n";
import { LiveProvider } from "./LiveProvider";
import { ServerPage } from "./ServerPage";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS } from "./test-users";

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
  memory_available_bytes: 6 * 2 ** 30,
  swap_total_bytes: 0,
  swap_used_bytes: 0,
  uptime_seconds: 3700,
  disks: [{ mount_point: "/", filesystem: "ext4", total_bytes: 100, used_bytes: 30 }],
  networks: [{ interface: "eth0", rx_bytes: 1, tx_bytes: 1, rx_bytes_per_sec: 2048, tx_bytes_per_sec: 1024 }],
};

function mockHub(agent: Agent) {
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string) => {
      const data = path === `/api/agents/${agent.id}` ? agent : path.endsWith("/disks") ? { agent: agent.id, disks: [] } : path.startsWith("/api/agents") ? [agent] : path === "/api/plugins/ui" ? [] : {};
      return Promise.resolve({ ok: true, status: 200, headers: new Headers(), json: () => Promise.resolve(data) });
    }),
  );
}

async function openWindow(agent: Agent, agents: Agent[] = [agent]) {
  mockHub(agent);
  render(
    <LanguageProvider>
      <SessionContext.Provider value={{ user: admin, signOut: () => Promise.resolve(), expired: vi.fn() }}>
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
  await screen.findByText("Real-time telemetry");
}

const card = (id: string) => document.querySelector(`[data-metric="${id}"]`) as HTMLElement;

afterEach(() => {
  vi.unstubAllGlobals();
  window.localStorage.clear();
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
    await u.click(screen.getByRole("button", { name: "Partial" }));
    expect(Array.from(document.querySelectorAll("[data-metric]")).map((c) => (c as HTMLElement).dataset.metric)).toEqual(["cpu", "ram"]);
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

  it("draws the identity rows in the design's order, only with what the hub knows, and the certificate in amber near its end", async () => {
    await openWindow(web);
    const rows = Array.from(document.querySelectorAll(".specs-panel .spec-key")).map((e) => e.textContent);
    expect(rows).toEqual(["Server name", "Role", "Status", "System", "Kernel", "CPUs", "Memory", "Agent version", "Load average (1m / 5m / 15m)", "Uptime", "Certificate ends", "Last contact"]);
    // Ten days left: the row is amber (a CSS variable, which jsdom does not resolve, so the attribute is read).
    expect(screen.getByText(/in (9|10) days/).closest(".spec-val")).toHaveAttribute("style", expect.stringContaining("var(--warn)"));
  });

  it("draws the services section as an empty state, since the hub has no data for it (#508)", async () => {
    await openWindow(web);
    expect(screen.getByText("Services and active containers")).toBeInTheDocument();
    expect(screen.getByText(/Not reported yet/)).toBeInTheDocument();
  });

  it("draws one update card, Regulus Mesh, and offers the update only to a node behind the hub", async () => {
    await openWindow({ ...web, compatibility: "behind" }, [hub, { ...web, compatibility: "behind" }]);
    expect(screen.getByText("Updates hub")).toBeInTheDocument();
    expect(screen.queryByText("APT packages")).not.toBeInTheDocument();
    expect(screen.getByText("0.1.0 → 0.2.0")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Update Mesh" })).toHaveAttribute("href", "#/settings/updates");
  });

  it("offers no update to a node that runs the hub's release", async () => {
    await openWindow(web);
    expect(screen.queryByRole("link", { name: "Update Mesh" })).not.toBeInTheDocument();
    expect(screen.getByText("The agent runs the release of the hub.")).toBeInTheDocument();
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
    expect(within(tabs).getAllByRole("tab").map((t) => t.textContent)).toEqual(["General", "SSH terminal", "File editor"]);
    expect(screen.getByText(/Agent 0\.1\.0 · mTLS cert: \d+d/)).toBeInTheDocument();

    within(tabs).getByRole("tab", { name: "General" }).focus();
    await u.keyboard("{ArrowRight}");
    expect(within(tabs).getByRole("tab", { name: "SSH terminal" })).toHaveAttribute("aria-selected", "true");
    expect(within(tabs).getByRole("tab", { name: "SSH terminal" })).toHaveFocus();
    await u.keyboard("{End}");
    expect(within(tabs).getByRole("tab", { name: "File editor" })).toHaveAttribute("aria-selected", "true");
    await u.keyboard("{ArrowRight}");
    expect(within(tabs).getByRole("tab", { name: "General" })).toHaveAttribute("aria-selected", "true");
  });

  it("has no Ping or Restart, which do nothing yet, and keeps the pencil and the close button", async () => {
    await openWindow(web);
    expect(screen.queryByRole("button", { name: /Ping|Restart/ })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Edit the node" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Close the node window" })).toBeInTheDocument();
  });

  it("draws the terminal and the file editor off, with a note that says why", async () => {
    const u = userEvent.setup();
    await openWindow(web);
    await u.click(screen.getByRole("tab", { name: "SSH terminal" }));
    expect(screen.getAllByRole("button", { name: /^(uname -a|uptime|df -h|free -h|systemctl|ls|clear)$/ })).toHaveLength(7);
    for (const chip of screen.getAllByRole("button", { name: /^(uname -a|uptime|df -h|free -h|systemctl|ls|clear)$/ })) expect(chip).toBeDisabled();
    expect(screen.getByRole("textbox", { name: "Command" })).toBeDisabled();
    expect(screen.getByText("web:~$")).toBeInTheDocument();

    await u.click(screen.getByRole("tab", { name: "File editor" }));
    expect(screen.getByRole("button", { name: "Upload" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Download" })).toBeDisabled();
    expect(screen.getByText("No file open")).toBeInTheDocument();
    expect(screen.getByText("0 items")).toBeInTheDocument();
  });
});

describe("several terminals on a node (#612)", () => {
  const layout = () => document.querySelector(".terminals")?.getAttribute("data-layout");
  const shells = () => screen.getAllByRole("group", { name: /^Terminal \d$/ });

  it("gives one terminal the whole part, two a half each, and three or more a bar to choose from", async () => {
    const u = userEvent.setup();
    await openWindow(web);
    await u.click(screen.getByRole("tab", { name: "SSH terminal" }));
    expect(layout()).toBe("one");
    expect(shells()).toHaveLength(1);
    expect(screen.queryByRole("tab", { name: "Terminal 1" })).not.toBeInTheDocument();

    await u.click(screen.getByRole("button", { name: "Open another terminal" }));
    expect(layout()).toBe("two");
    expect(shells()).toHaveLength(2);
    expect(document.querySelectorAll('.terminal-slot[data-active="false"]')).toHaveLength(1); // the phone shows the chosen one

    await u.click(screen.getByRole("button", { name: "Open another terminal" }));
    expect(layout()).toBe("many");
    const bar = screen.getByRole("tablist", { name: "Terminals" });
    expect(within(bar).getAllByRole("tab").map((t) => t.textContent)).toEqual(["Terminal 1", "Terminal 2", "Terminal 3"]);
    expect(within(bar).getByRole("tab", { name: "Terminal 3" })).toHaveAttribute("aria-selected", "true");
    await u.click(within(bar).getByRole("tab", { name: "Terminal 1" }));
    expect(document.querySelector('.terminal-slot[data-active="true"] [aria-label="Terminal 1"]')).not.toBeNull();
  });

  it("closes a terminal, and closing the last leaves an empty state with the add button", async () => {
    const u = userEvent.setup();
    await openWindow(web);
    await u.click(screen.getByRole("tab", { name: "SSH terminal" }));
    await u.click(screen.getByRole("button", { name: "Open another terminal" }));
    await u.click(screen.getByRole("button", { name: "Close terminal 1" }));
    expect(layout()).toBe("one");
    await u.click(screen.getByRole("button", { name: "Close terminal 1" }));
    expect(screen.getByText("No terminal is open on this node.")).toBeInTheDocument();
    await u.click(screen.getAllByRole("button", { name: "Open another terminal" })[0]);
    expect(shells()).toHaveLength(1);
  });
});

describe("what the node telemetry remembers (#614)", () => {
  it("keeps Load avg and the level off across windows and reloads, with a default in Settings", async () => {
    const u = userEvent.setup();
    await openWindow(web);
    await u.click(screen.getByRole("button", { name: "Load avg" }));
    await u.click(screen.getByRole("button", { name: "Partial" }));
    expect(window.localStorage.getItem("regulus.node.loadAvg")).toBe("off");
    expect(window.localStorage.getItem("regulus.node.level")).toBe("partial");
    cleanup();
    // Another node window, as after a reload: the choice is still there.
    await openWindow({ ...web, id: "web1" });
    expect(screen.getByRole("button", { name: "Load avg" })).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByRole("button", { name: "Partial" })).toHaveAttribute("aria-pressed", "true");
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
