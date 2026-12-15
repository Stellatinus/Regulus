import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AuthGate } from "./AuthGate";
import { AgentList } from "./AgentList";
import { StaleNotice } from "./chrome/StaleNotice";
import { forgetLast, MAX_BYTES, recallLast, rememberLast } from "./lastData";
import { LiveProvider } from "./live";
import { FakeSocket } from "./fake-socket";
import { useSession } from "./session";
import { Button } from "./components";
import type { Agent, Me } from "./api";

// The last good answers survive a reload while the hub is down, marked as old,
// never hold a secret and are gone after sign-out (#903).

const SIGNED_IN: Me = {
  setup_required: false,
  user: { username: "ada", role: "admin", permissions: ["agents.read"], created_at: "2026-01-01T00:00:00Z", disabled: false, two_factor: false },
};
const agent = (name: string): Agent =>
  ({ id: name, name, version: "0.1.0", status: "connected", connected_at: null, last_heartbeat: null, metrics_at: null, uptime_seconds: 1 }) as Agent;

describe("lastData", () => {
  it("keeps an answer for the tab and gives it back", () => {
    rememberLast("agents", [agent("web1")]);
    expect(recallLast<Agent[]>("agents")?.[0].name).toBe("web1");
    expect(window.sessionStorage.getItem("regulus.last.agents")).not.toBeNull();
    expect(Object.keys(window.localStorage).filter((k) => k.includes("last"))).toEqual([]);
  });

  it("has nothing for a key never read, or for a damaged entry", () => {
    expect(recallLast("updates")).toBeUndefined();
    window.sessionStorage.setItem("regulus.last.updates", "{not json");
    expect(recallLast("updates")).toBeUndefined();
  });

  it("refuses an answer over the bound instead of evicting what it holds", () => {
    rememberLast("agents", [agent("small")]);
    rememberLast("audit", "x".repeat(MAX_BYTES + 1));
    expect(recallLast("audit")).toBeUndefined();
    expect(recallLast<Agent[]>("agents")?.[0].name).toBe("small");
  });

  it("forgets everything it kept, and only that", () => {
    window.sessionStorage.setItem("other", "kept");
    rememberLast("me", SIGNED_IN);
    rememberLast("agents-all", []);
    forgetLast();
    expect(recallLast("me")).toBeUndefined();
    expect(recallLast("agents-all")).toBeUndefined();
    expect(window.sessionStorage.getItem("other")).toBe("kept");
  });

  it("survives a storage that refuses to write", () => {
    const set = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new DOMException("full", "QuotaExceededError");
    });
    expect(() => rememberLast("agents", [])).not.toThrow();
    set.mockRestore();
  });
});

let up = true;
let me: Me = SIGNED_IN;
const json = (data: unknown, status = 200) =>
  Promise.resolve({ ok: status < 400, status, headers: new Headers({ "Content-Type": "application/json" }), json: () => Promise.resolve(data) });

function SignOut() {
  const session = useSession();
  return <Button onClick={() => void session?.signOut()}>leave</Button>;
}

function page() {
  return render(
    <AuthGate>
      {() => (
        <LiveProvider createSocket={(url) => new FakeSocket(url)}>
          <StaleNotice />
          <SignOut />
          <AgentList refreshMs={60000} all />
        </LiveProvider>
      )}
    </AuthGate>,
  );
}

beforeEach(() => {
  up = true;
  me = SIGNED_IN;
  window.localStorage.setItem("regulus.language", "en");
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      if (!up) return Promise.reject(new Error("Failed to fetch"));
      if (path.startsWith("/api/auth/me")) return json(me);
      if (path.startsWith("/api/auth/logout")) return json({}, 204);
      if (path.startsWith("/api/agents")) return json([agent("web1")]);
      void init;
      return json([]);
    }),
  );
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe("a page reloaded while the hub is down (#903)", () => {
  it("shows the last nodes marked as old, then the real ones when the hub returns", async () => {
    const first = page();
    expect(await screen.findByText("web1", { selector: "table td a, table td" })).toBeInTheDocument();
    first.unmount();

    // The reload: the hub is stopped, so nothing answers.
    up = false;
    vi.useFakeTimers({ shouldAdvanceTime: true });
    page();
    expect(await screen.findByText("web1", { selector: "table td a, table td" })).toBeInTheDocument();
    expect(screen.getByTestId("stale-notice")).toHaveTextContent(/hub is not reachable/i);
    expect(screen.queryByText(/could not be reached|unreachable/i)).not.toBeInTheDocument();

    // The hub comes back: the same asks now succeed and the notice goes.
    up = true;
    await act(async () => void (await vi.advanceTimersByTimeAsync(6000)));
    act(() => FakeSocket.last.open());
    await waitFor(() => expect(screen.queryByTestId("stale-notice")).not.toBeInTheDocument());
    expect(screen.getByText("web1", { selector: "table td a, table td" })).toBeInTheDocument();
  });

  it("says so in Italian", async () => {
    window.localStorage.setItem("regulus.language", "it");
    rememberLast("me", SIGNED_IN);
    rememberLast("agents-all", [agent("web1")]);
    up = false;
    page();
    expect(await screen.findByTestId("stale-notice")).toHaveTextContent("L'hub non è raggiungibile");
  });

  it("shows no old data once signed out, and never the error of a refusal in its place", async () => {
    const first = page();
    await screen.findByText("web1", { selector: "table td a, table td" });
    await userEvent.click(screen.getByRole("button", { name: "leave" }));
    await screen.findByRole("button", { name: /sign in/i });
    expect(window.sessionStorage.length).toBe(0);
    first.unmount();

    up = false;
    page();
    expect(await screen.findByText(/Failed to fetch|unreachable|could not/i)).toBeInTheDocument();
    expect(screen.queryByText("web1")).not.toBeInTheDocument();
  });

  it("drops the copy when the hub answers that nobody is signed in any more", async () => {
    rememberLast("me", SIGNED_IN);
    rememberLast("agents-all", [agent("web1")]);
    me = { setup_required: false, user: null };
    page();
    await screen.findByRole("button", { name: /sign in/i });
    expect(window.sessionStorage.length).toBe(0);
  });

  it("keeps no secret: only the listed answers are stored", async () => {
    page();
    await screen.findByText("web1", { selector: "table td a, table td" });
    const keys = Object.keys(window.sessionStorage).sort();
    expect(keys.every((k) => ["regulus.last.me", "regulus.last.agents", "regulus.last.agents-all"].includes(k))).toBe(true);
  });
});

describe("useApiList with a cache key (#903)", () => {
  it("shows the last good list, stale, when the first reading fails, and nothing without one", async () => {
    const { useApiList } = await import("./useApiList");
    function Probe({ keyName }: { keyName?: "audit" }) {
      const [list] = useApiList<string>(() => Promise.reject(new Error("hub down")), keyName);
      return <p>{list.kind === "ready" ? `ready ${list.items.join(",")} ${list.stale}` : list.kind === "error" ? `error ${list.message}` : "loading"}</p>;
    }
    const none = render(<Probe keyName="audit" />);
    expect(await screen.findByText("error hub down")).toBeInTheDocument();
    none.unmount();
    rememberLast("audit", ["login"]);
    render(<Probe keyName="audit" />);
    expect(await screen.findByText("ready login hub down")).toBeInTheDocument();
  });
});
