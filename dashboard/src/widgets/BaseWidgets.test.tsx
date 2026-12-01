import { act, fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Agent, MetricsPoint } from "../api";
import { FakeSocket } from "../fake-socket";
import { LiveProvider, retryDelay, STABLE_MS } from "../LiveProvider";
import { CpuWidget, DiskWidget, MemoryWidget, NetworkWidget, SystemWidget, UptimeWidget } from "./BaseWidgets";
import { registry } from "./index";
import type { WidgetProps } from "./registry";
import { ADMIN_PERMISSIONS } from "../test-users";

const GIB = 1024 ** 3;
const T0 = Date.parse("2026-01-01T12:00:00Z");

function agent(id: string, over: Partial<Agent> = {}): Agent {
  return {
    id,
    version: "0.1.0",
    status: "connected",
    hostname: `host-${id}`,
    os: "linux",
    os_version: "Ubuntu 24.04",
    kernel: "6.8.0",
    arch: "amd64",
    cpu_count: 4,
    memory_total_bytes: 16 * GIB,
    connected_at: new Date(T0).toISOString(),
    last_heartbeat: new Date(T0).toISOString(),
    metrics_at: new Date(T0).toISOString(),
    uptime_seconds: 90061,
    ...over,
  };
}

function point(offsetSeconds: number, over: Partial<MetricsPoint> = {}): MetricsPoint {
  return {
    at: new Date(T0 + offsetSeconds * 1000).toISOString(),
    cpu_percent: 42,
    load_1: 0.5,
    load_5: 0.4,
    load_15: 0.3,
    memory_total_bytes: 16 * GIB,
    memory_used_bytes: 4 * GIB,
    memory_available_bytes: 12 * GIB,
    swap_total_bytes: 2 * GIB,
    swap_used_bytes: GIB / 2,
    uptime_seconds: 90061,
    disks: [
      { mount_point: "/", filesystem: "ext4", total_bytes: 100 * GIB, used_bytes: 95 * GIB },
      { mount_point: "/data", filesystem: "xfs", total_bytes: 200 * GIB, used_bytes: 50 * GIB },
    ],
    networks: [{ interface: "eth0", rx_bytes: 1, tx_bytes: 1, rx_bytes_per_sec: 2048, tx_bytes_per_sec: 512 }],
    ...over,
  };
}

interface Hub {
  agents: Agent[];
  history: Record<string, MetricsPoint[]>;
  agentsStatus: number;
  // What the hub says about a stored range (from=, #416).
  retentionSeconds: number;
  // Every request path the dashboard made, query included.
  paths: string[];
}

function mockHub(init: Partial<Hub> = {}): Hub {
  const hub: Hub = { agents: [agent("local")], history: { local: [point(-10), point(0)] }, agentsStatus: 200, retentionSeconds: 90 * 86400, paths: [], ...init };
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string) => {
      hub.paths.push(path);
      const reply = (status: number, data?: unknown) =>
        Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data) });
      if (path === "/api/agents") return hub.agentsStatus >= 400 ? reply(hub.agentsStatus, { error: "no" }) : reply(200, hub.agents);
      const m = /^\/api\/agents\/([^/]+)\/metrics/.exec(path);
      if (m && path.includes("from=")) {
        return reply(200, { agent: m[1], points: hub.history[m[1]] ?? [], source: "15m", step_seconds: 1800, retention_seconds: hub.retentionSeconds });
      }
      if (m) return reply(200, { agent: m[1], points: hub.history[m[1]] ?? [] });
      return reply(404, { error: "not found" });
    }),
  );
  return hub;
}

const noop = () => undefined;
const props = (over: Partial<WidgetProps> = {}): WidgetProps => ({ instanceId: "w", config: {}, setConfig: noop, ...over });

// show renders a widget inside a provider with a fake stream, and lets the
// first HTTP answers arrive.
async function show(ui: React.ReactElement, retryMs = 1000) {
  render(<LiveProvider retryMs={retryMs}>{ui}</LiveProvider>);
  await act(async () => undefined);
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe("built-in widgets", () => {
  it("are registered, and the default dashboard has the useful ones", () => {
    const ids = registry.list().map((w) => w.id);
    expect(ids).toEqual(expect.arrayContaining(["system", "cpu", "memory", "network", "disk", "uptime", "agents"]));
    const inDefault = registry.list().filter((w) => w.inDefaultLayout).map((w) => w.id);
    expect(inDefault).toEqual(["system", "cpu", "memory", "network", "disk", "agents"]);
  });

  it("system shows the host and its load", async () => {
    mockHub();
    await show(<SystemWidget {...props()} />);
    expect(screen.getByText("host-local (local)")).toBeInTheDocument();
    expect(screen.getByText("Ubuntu 24.04 amd64")).toBeInTheDocument();
    expect(screen.getByText("16.0 GiB")).toBeInTheDocument();
    expect(screen.getByText("0.50 · 0.40 · 0.30")).toBeInTheDocument();
    expect(screen.getByText("1d 1h")).toBeInTheDocument();
  });

  // #340: the hub sends null for a CPU share the agent could not read; it is
  // not shown as 0%, in the number or in the chart.
  it("a null CPU share says it is not available instead of 0%", async () => {
    mockHub({
      agents: [agent("local")],
      history: { local: [point(-10, { cpu_percent: null }), point(0, { cpu_percent: null })] },
    });
    await show(<CpuWidget {...props()} />);
    expect(screen.getByText("Not available on this server: the agent cannot read the CPU usage here.")).toBeInTheDocument();
    expect(screen.queryByText("0%")).not.toBeInTheDocument();
  });

  // An agent that cannot read part of its server says so (#230): the widgets
  // say "not available" instead of showing zeros or an empty chart.
  it("a basic-collector agent shows what is not available instead of zeros", async () => {
    const limited = { unavailable: ["cpu", "load", "memory", "disks", "network"] };
    mockHub({
      agents: [agent("local", { collector: "basic", container: "lxc", ...limited })],
      history: { local: [point(-10, limited), point(0, limited)] },
    });
    await show(
      <>
        <CpuWidget {...props()} />
        <MemoryWidget {...props()} />
        <DiskWidget {...props()} />
        <NetworkWidget {...props()} />
        <UptimeWidget {...props()} />
        <SystemWidget {...props()} />
      </>,
    );
    for (const part of ["the CPU usage", "the memory", "the disks", "the network traffic"]) {
      expect(screen.getByText(`Not available on this server: the agent cannot read ${part} here.`)).toBeInTheDocument();
    }
    expect(screen.queryByText("42%")).not.toBeInTheDocument();
    expect(screen.queryByText("No disks reported.")).not.toBeInTheDocument();
    // Uptime is read, so it is shown (in the Uptime and System widgets).
    expect(screen.getAllByText("1d 1h")).toHaveLength(2);
    expect(screen.getByText(/only the time and the uptime are reported/)).toBeInTheDocument();
    expect(screen.getByText("not available")).toBeInTheDocument(); // the load average row
    expect(screen.getByText(/This server is a container \(lxc\)/)).toBeInTheDocument();
  });

  it("an agent that cannot read only the load still shows the CPU", async () => {
    mockHub({ history: { local: [point(-10, { unavailable: ["load"] }), point(0, { unavailable: ["load"] })] } });
    await show(<CpuWidget {...props()} />);
    expect(screen.getByText("42%")).toBeInTheDocument();
    expect(screen.queryByText(/^load /)).not.toBeInTheDocument();
  });

  it("cpu shows usage, load and a chart", async () => {
    mockHub();
    await show(<CpuWidget {...props()} />);
    expect(screen.getByText("42%")).toBeInTheDocument();
    expect(screen.getByText("load 0.50 · 0.40 · 0.30 on 4 cores")).toBeInTheDocument();
    expect(screen.getByRole("img", { name: /CPU usage/ })).toBeInTheDocument();
  });

  it("memory shows use and swap", async () => {
    mockHub();
    await show(<MemoryWidget {...props()} />);
    expect(screen.getByText("25%")).toBeInTheDocument();
    expect(screen.getByText("4.0 GiB of 16.0 GiB used · swap 512 MiB of 2.0 GiB")).toBeInTheDocument();
  });

  it("disk shows each mount and warns when nearly full", async () => {
    mockHub();
    await show(<DiskWidget {...props()} />);
    const root = screen.getByRole("meter", { name: "/ used" });
    expect(root).toHaveAttribute("aria-valuenow", "95");
    expect(root).toHaveClass("full");
    expect(screen.getByRole("meter", { name: "/data used" })).toHaveAttribute("aria-valuenow", "25");
    expect(screen.getByText("95.0 GiB of 100 GiB (95%)")).toBeInTheDocument();
  });

  it("network shows the totals and a row per interface", async () => {
    mockHub();
    await show(<NetworkWidget {...props()} />);
    expect(screen.getByText("↓ 2.0 KiB/s")).toBeInTheDocument();
    expect(screen.getByText("↑ 512 B/s")).toBeInTheDocument();
    const row = screen.getByRole("row", { name: /eth0/ });
    expect(within(row).getByText("2.0 KiB/s")).toBeInTheDocument();
  });

  it("network total does not count bridges and container ports twice", async () => {
    const nic = (name: string, rate: number) => ({ interface: name, rx_bytes: 1, tx_bytes: 1, rx_bytes_per_sec: rate, tx_bytes_per_sec: rate });
    // 1 KiB/s really crosses eth0; the same bytes also show on docker0 and the veth port.
    mockHub({ history: { local: [point(0, { networks: [nic("eth0", 1024), nic("docker0", 1024), nic("veth1a2b", 1024)] })] } });
    await show(<NetworkWidget {...props()} />);
    expect(screen.getByText("↓ 1.0 KiB/s")).toBeInTheDocument();
    // The table still lists every interface.
    expect(screen.getByRole("row", { name: /docker0/ })).toBeInTheDocument();
    expect(screen.getByRole("row", { name: /veth1a2b/ })).toBeInTheDocument();
  });

  it("network shows dashes while rates are not known yet", async () => {
    mockHub({
      history: { local: [point(0, { networks: [{ interface: "eth0", rx_bytes: 1, tx_bytes: 1, rx_bytes_per_sec: null, tx_bytes_per_sec: null }] })] },
    });
    await show(<NetworkWidget {...props()} />);
    expect(screen.getAllByText("-")).toHaveLength(2);
    expect(screen.getByText("↓ 0 B/s")).toBeInTheDocument();
  });

  it("uptime shows how long the server has been up", async () => {
    mockHub();
    await show(<UptimeWidget {...props()} />);
    expect(screen.getByText("1d 1h")).toBeInTheDocument();
    expect(screen.getByText(/^since /)).toBeInTheDocument();
  });

  it("waits for the first report when there is none", async () => {
    mockHub({ history: {} });
    await show(<CpuWidget {...props()} />);
    expect(screen.getByText("Waiting for the first report…")).toBeInTheDocument();
  });

  it("says so when no agent is connected", async () => {
    mockHub({ agents: [] });
    await show(<CpuWidget {...props()} />);
    expect(screen.getByText("No agents connected.")).toBeInTheDocument();
  });

  it("shows loading before the hub has answered", () => {
    mockHub();
    render(
      <LiveProvider>
        <CpuWidget {...props()} />
      </LiveProvider>,
    );
    expect(screen.getByText("Loading…")).toBeInTheDocument();
  });
});

describe("choosing the server", () => {
  it("shows a selector with several agents and saves the choice", async () => {
    mockHub({ agents: [agent("local"), agent("web")], history: { local: [point(0)], web: [point(0, { cpu_percent: 77 })] } });
    const setConfig = vi.fn();
    await show(<CpuWidget {...props({ setConfig })} />);
    expect(screen.getByText("42%")).toBeInTheDocument(); // the built-in agent by default

    await userEvent.selectOptions(screen.getByRole("combobox", { name: "Server" }), "web");
    expect(setConfig).toHaveBeenCalledWith({ agentId: "web" });
  });

  it("shows the agent saved in the settings", async () => {
    mockHub({ agents: [agent("local"), agent("web")], history: { local: [point(0)], web: [point(0, { cpu_percent: 77 })] } });
    await show(<CpuWidget {...props({ config: { agentId: "web" } })} />);
    expect(screen.getByText("77%")).toBeInTheDocument();
  });

  it("has no server selector with a single agent", async () => {
    mockHub();
    await show(<CpuWidget {...props()} />);
    expect(screen.queryByRole("combobox", { name: "Server" })).not.toBeInTheDocument();
  });

  // #330: a chart longer than 10 minutes asks the hub for averaged buckets
  // (about 450 of them) instead of drawing every report, and does not mix
  // the live reports into them.
  it("a one-hour chart asks for buckets with ?step= and the 10-minute one does not", async () => {
    const hub = mockHub({ history: { local: [point(-3000), point(-1500), point(-10), point(0)] } });
    await show(<CpuWidget {...props()} />);
    const metrics = () => hub.paths.filter((p) => p.includes("/metrics"));
    expect(metrics().every((p) => !p.includes("step="))).toBe(true);
    expect(screen.getByText("last 10 min")).toBeInTheDocument();

    await act(async () => {
      fireEvent.change(screen.getByRole("combobox", { name: "Time range" }), { target: { value: "60" } });
    });
    const bucketed = metrics().filter((p) => p.includes("step="));
    expect(bucketed).toHaveLength(1);
    expect(bucketed[0]).toMatch(/step=8s/); // 60 minutes in about 450 buckets
    expect(screen.getByText("last 60 min")).toBeInTheDocument();

    // A live report changes the numbers, not the bucketed series: no new request, no mixing.
    act(() => FakeSocket.last.send({ type: "agent.metrics", id: "local", point: point(5, { cpu_percent: 99 }) }));
    expect(metrics().filter((p) => p.includes("step="))).toHaveLength(1);
    expect(screen.getByText("last 60 min")).toBeInTheDocument();

    // Back to 10 minutes: the live window again.
    await act(async () => {
      fireEvent.change(screen.getByRole("combobox", { name: "Time range" }), { target: { value: "10" } });
    });
    expect(screen.getByText("last 10 min")).toBeInTheDocument();
  });
});

describe("stored ranges (#416)", () => {
  const pick = async (minutes: string) => {
    await act(async () => {
      fireEvent.change(screen.getByRole("combobox", { name: "Time range" }), { target: { value: minutes } });
    });
  };

  it("offers 24 hours, 7 days and 90 days, and asks the hub for them with from, to and a step", async () => {
    const hub = mockHub({ history: { local: [point(-3000), point(-1500), point(-10), point(0)] } });
    await show(<CpuWidget {...props()} />);
    const select = screen.getByRole("combobox", { name: "Time range" });
    expect(within(select).getAllByRole("option").map((o) => o.textContent)).toEqual(["10 minutes", "1 hour", "24 hours", "7 days", "90 days"]);
    await pick("10080");
    const stored = hub.paths.filter((p) => p.includes("from="));
    expect(stored).toHaveLength(1);
    const q = new URL(stored[0], "http://hub").searchParams;
    expect(Date.parse(q.get("to") ?? "") - Date.parse(q.get("from") ?? "")).toBe(7 * 86400 * 1000);
    expect(q.get("step")).toBe("1344s"); // 7 days in about 450 points
    expect(screen.getByText("last 7 days")).toBeInTheDocument();
    expect(screen.queryByText(/keeps this range/)).not.toBeInTheDocument();
  });

  it("says when the range is longer than what the hub keeps", async () => {
    mockHub({ retentionSeconds: 3 * 86400, history: { local: [point(-3000), point(-1500), point(-10), point(0)] } });
    await show(<CpuWidget {...props()} />);
    await pick("10080");
    expect(screen.getByText("The hub keeps this range for 3 d only, so the older part is empty.")).toBeInTheDocument();
  });
});

describe("live updates", () => {
  it("opens the stream and follows its events", async () => {
    mockHub();
    await show(<CpuWidget {...props()} />);
    expect(FakeSocket.last.url).toMatch(/^wss?:\/\/.*\/api\/stream$/);

    act(() => FakeSocket.last.open());
    act(() => FakeSocket.last.send({ type: "agent.metrics", id: "local", point: point(5, { cpu_percent: 88 }) }));
    expect(screen.getByText("88%")).toBeInTheDocument();

    // an event for a report that was already in the history changes nothing
    act(() => FakeSocket.last.send({ type: "agent.metrics", id: "local", point: point(0, { cpu_percent: 1 }) }));
    expect(screen.getByText("88%")).toBeInTheDocument();
  });

  it("shows when the connection to the hub is lost, then reconnects and fills the gap", async () => {
    vi.useFakeTimers();
    mockHub();
    await show(<CpuWidget {...props()} />, 1000);
    act(() => FakeSocket.last.open());
    expect(screen.queryByText(/reconnecting/)).not.toBeInTheDocument();

    act(() => FakeSocket.last.drop());
    expect(screen.getByText(/reconnecting/)).toBeInTheDocument();
    expect(FakeSocket.instances).toHaveLength(1);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1000);
    });
    expect(FakeSocket.instances).toHaveLength(2);
    act(() => FakeSocket.last.open());
    expect(screen.queryByText(/reconnecting/)).not.toBeInTheDocument();
    // the history was asked again, only for what is newer than what we have
    const urls = vi.mocked(fetch).mock.calls.map((c) => String(c[0]));
    expect(urls.some((u) => u.includes("?since="))).toBe(true);
  });

  it("calls an agent stale when it falls silent", async () => {
    vi.useFakeTimers({ now: T0 + 5000 });
    mockHub({ agents: [agent("local")] });
    await show(<CpuWidget {...props()} />);
    act(() => FakeSocket.last.open());
    act(() => FakeSocket.last.send({ type: "snapshot", stale_after_seconds: 10, agents: [agent("local")] }));
    expect(screen.queryByText(/No news from this server/)).not.toBeInTheDocument();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(30000);
    });
    expect(screen.getByText(/No news from this server/)).toBeInTheDocument();
  });

  it("goes back to the login when the session ended", async () => {
    mockHub({ agentsStatus: 401 });
    const expired = vi.fn();
    const { SessionContext } = await import("../session");
    render(
      <SessionContext.Provider value={{ user: { username: "a", role: "admin", permissions: ADMIN_PERMISSIONS, created_at: "", disabled: false, two_factor: false }, signOut: () => Promise.resolve(), expired }}>
        <LiveProvider>
          <CpuWidget {...props()} />
        </LiveProvider>
      </SessionContext.Provider>,
    );
    await act(async () => undefined);
    expect(expired).toHaveBeenCalled();
    expect(FakeSocket.instances).toHaveLength(0);
  });

  it("drops a malformed report and keeps drawing; fills in missing lists", async () => {
    mockHub();
    await show(
      <>
        <CpuWidget {...props()} />
        <NetworkWidget {...props()} />
      </>,
    );
    act(() => FakeSocket.last.open());
    // A number is missing, then a string where a number goes, then no time.
    const bad = { ...point(5), cpu_percent: undefined };
    act(() => FakeSocket.last.send({ type: "agent.metrics", id: "local", point: bad }));
    act(() => FakeSocket.last.send({ type: "agent.metrics", id: "local", point: { ...point(6), cpu_percent: "99" } }));
    act(() => FakeSocket.last.send({ type: "agent.metrics", id: "local", point: { ...point(7), at: "yesterday" } }));
    expect(screen.getByText("42%")).toBeInTheDocument();

    // No network list at all (or null, as Go writes an empty one): no crash.
    const noNetworks: Partial<MetricsPoint> = point(8, { cpu_percent: 64 });
    delete noNetworks.networks;
    act(() => FakeSocket.last.send({ type: "agent.metrics", id: "local", point: noNetworks }));
    expect(screen.getByText("64%")).toBeInTheDocument();
    expect(screen.getByText("↓ 0 B/s")).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("backs off longer each time the hub accepts and closes at once", async () => {
    vi.useFakeTimers();
    vi.spyOn(Math, "random").mockReturnValue(1); // no jitter, to read the delays
    mockHub();
    await show(<CpuWidget {...props()} />, 100);

    // nextDelay drops the open socket and measures the wait for the next one.
    const nextDelay = async (code?: number, reason?: string) => {
      const before = FakeSocket.instances.length;
      act(() => FakeSocket.last.drop(code, reason));
      let waited = 0;
      while (FakeSocket.instances.length === before && waited < 20000) {
        await act(async () => {
          await vi.advanceTimersByTimeAsync(10);
        });
        waited += 10;
      }
      act(() => FakeSocket.last.open());
      return waited;
    };

    act(() => FakeSocket.last.open());
    const delays = [await nextDelay(), await nextDelay(), await nextDelay(), await nextDelay()];
    expect(delays).toEqual([100, 200, 400, 800]);

    // Once a connection stays up for a while, the next wait is short again.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(STABLE_MS + 10);
    });
    expect(await nextDelay()).toBe(100);

    // "too slow" from the hub: wait at least a few seconds.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(STABLE_MS + 10);
    });
    expect(await nextDelay(1008, "too slow")).toBeGreaterThanOrEqual(5000);
    vi.mocked(Math.random).mockRestore();
  });

  it("retries while the hub cannot be reached", async () => {
    vi.useFakeTimers();
    const hub = mockHub({ agentsStatus: 503 });
    await show(<CpuWidget {...props()} />, 1000);
    expect(screen.getByText("Loading…")).toBeInTheDocument();

    hub.agentsStatus = 200;
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1000);
    });
    expect(screen.getByText("42%")).toBeInTheDocument();
  });
});

describe("retryDelay", () => {
  it("doubles up to a ceiling and leaves out a random part of up to half", () => {
    expect([0, 1, 2, 3].map((n) => retryDelay(1000, n, () => 1))).toEqual([1000, 2000, 4000, 8000]);
    expect(retryDelay(1000, 10, () => 1)).toBe(15000);
    expect(retryDelay(1000, 2, () => 0)).toBe(2000);
    for (let i = 0; i < 50; i++) {
      const d = retryDelay(1000, 3);
      expect(d).toBeGreaterThanOrEqual(4000);
      expect(d).toBeLessThanOrEqual(8000);
    }
  });
});
