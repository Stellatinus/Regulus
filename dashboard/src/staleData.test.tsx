import { act, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Agent } from "./api";
import { AgentList } from "./AgentList";
import { StaleNotice } from "./chrome/StaleNotice";
import { FakeSocket } from "./fake-socket";
import { LONG_OUTAGE_MS } from "./chrome";
import { LiveProvider } from "./live";
import { clearSessionCache } from "./sessionCache";
import { useApiList } from "./useApiList";

// A lost connection must not wipe what the administrator was reading (#692):
// the last data stays on screen, marked as old, and is read again when the
// stream returns.

const agent = (name: string): Agent =>
  ({ id: name, name, version: "0.1.0", status: "connected", connected_at: null, last_heartbeat: null, metrics_at: null, uptime_seconds: 1 }) as Agent;

let up = true;
let fresh = ["web1"];
const json = (data: unknown) => Promise.resolve({ ok: true, status: 200, headers: new Headers({ "Content-Type": "application/json" }), json: () => Promise.resolve(data) });

const read = () => (up ? Promise.resolve(fresh) : Promise.reject(new Error("hub down")));

function Probe({ cacheKey }: { cacheKey?: string }) {
  const [list, reload] = useApiList<string>(read, cacheKey);
  return (
    <div>
      <button onClick={reload}>read</button>
      {list.kind === "ready" && <ul>{list.items.map((i) => <li key={i}>{i}</li>)}</ul>}
      {list.kind === "ready" && list.stale && <p>stale: {list.stale}</p>}
      {list.kind === "error" && <p>error: {list.message}</p>}
    </div>
  );
}

function page(cacheKey?: string) {
  return render(
    <LiveProvider createSocket={(url) => new FakeSocket(url)}>
      <StaleNotice />
      <AgentList refreshMs={5000} all />
      <Probe cacheKey={cacheKey} />
    </LiveProvider>,
  );
}

const flush = () => act(async () => void (await vi.advanceTimersByTimeAsync(0)));

beforeEach(() => {
  vi.useFakeTimers();
  FakeSocket.reset();
  clearSessionCache();
  up = true;
  fresh = ["web1"];
  window.localStorage.setItem("regulus.language", "en");
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string) => (up ? json(path.startsWith("/api/agents") ? [agent("web1")] : []) : Promise.reject(new Error("Failed to fetch")))),
  );
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  window.localStorage.clear();
  clearSessionCache();
});

describe("a lost connection keeps the last data on screen (#692)", () => {
  it("keeps the servers and the list, says they are old after more than 60 seconds, and reads them again when the hub returns", async () => {
    page();
    await flush();
    act(() => FakeSocket.last.open());
    await flush();
    expect(screen.getByText("web1", { selector: "ul li" })).toBeInTheDocument();
    expect(screen.queryByTestId("stale-notice")).not.toBeInTheDocument();

    // The hub goes away (an update restarts it): every reading fails.
    up = false;
    act(() => FakeSocket.last.drop());
    await act(async () => void (await vi.advanceTimersByTimeAsync(LONG_OUTAGE_MS + 6000)));
    act(() => screen.getByRole("button", { name: "read" }).click());
    await flush();

    // Nothing was cleared and nothing became an error screen; it is marked old.
    expect(screen.getByTestId("stale-notice")).toHaveTextContent("last data received");
    expect(screen.getAllByText("web1").length).toBeGreaterThan(1); // the list of servers and the probe's list
    expect(screen.getByText("stale: hub down")).toBeInTheDocument();
    expect(screen.queryByText(/^error:/)).not.toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();

    // The hub comes back with new content: refreshed, and the marking goes.
    up = true;
    fresh = ["web1", "db1"];
    await act(async () => void (await vi.advanceTimersByTimeAsync(20000)));
    act(() => FakeSocket.last.open());
    act(() => screen.getByRole("button", { name: "read" }).click());
    await flush();
    expect(screen.getByText("db1")).toBeInTheDocument();
    expect(screen.queryByText(/^stale:/)).not.toBeInTheDocument();
    expect(screen.queryByTestId("stale-notice")).not.toBeInTheDocument();
  });

  it("shows an error when there was nothing to keep", async () => {
    up = false;
    page();
    await flush();
    expect(screen.getByText("error: hub down")).toBeInTheDocument();
  });

  it("does not call the first connection old", async () => {
    page();
    await flush();
    expect(screen.queryByTestId("stale-notice")).not.toBeInTheDocument();
  });

  it("is said in Italian", async () => {
    window.localStorage.setItem("regulus.language", "it");
    page();
    await flush();
    act(() => FakeSocket.last.open());
    act(() => FakeSocket.last.drop());
    expect(screen.getByTestId("stale-notice")).toHaveTextContent("ultimi dati ricevuti");
  });
});

describe("reloading the page while the hub is down (#903)", () => {
  it("keeps the last nodes and activity marked as old across a reload, and drops them on sign-out", async () => {
    fresh = ["act1"];
    const first = page("activity");
    await flush();
    act(() => FakeSocket.last.open());
    await flush();
    expect(screen.getByText("act1")).toBeInTheDocument();
    first.unmount();

    // Reload while the hub is unreachable.
    up = false;
    const second = page("activity");
    await flush();
    expect(screen.getByTestId("stale-notice")).toHaveTextContent("last data received");
    expect(screen.getByText("act1")).toBeInTheDocument();
    expect(screen.getByText("web1")).toBeInTheDocument();
    expect(screen.getByText("stale: hub down")).toBeInTheDocument();
    second.unmount();

    // Sign-out drops the cached data.
    clearSessionCache();
    page("activity");
    await flush();
    expect(screen.getByText("error: hub down")).toBeInTheDocument();
    expect(screen.queryByText("act1")).not.toBeInTheDocument();
  });
});
