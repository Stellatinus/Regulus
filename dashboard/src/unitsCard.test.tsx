import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Agent, AgentUnits, UnitProblem, UpdateStatus, User } from "./api";
import { LanguageProvider } from "./i18n";
import { NodeUpdates } from "./NodeUpdates";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS } from "./test-users";
import { UpdatesPage } from "./updates";
import { UnitsCard, unitFix, unitsView } from "./updates/UnitsCard";

// The units check of a remote agent (#643, #707, #791): the card in the node
// window and on the Updates page, the command for each case, and the Repair
// button.

const now = new Date().toISOString();
const admin: User = { username: "admin", role: "admin", permissions: ADMIN_PERMISSIONS, created_at: now, disabled: false, two_factor: false };
const viewer: User = { ...admin, username: "v", role: "viewer", permissions: ["servers.read"] };

const missingApps: UnitProblem = { id: "unit:regulus-agent-apps.path", kind: "unit", name: "regulus-agent-apps.path", status: "missing", fixable: true, feature: "apps" };
const inactiveApt: UnitProblem = { id: "unit:regulus-agent-apt.path", kind: "unit", name: "regulus-agent-apt.path", status: "inactive", fixable: false, feature: "packages" };
const differs: UnitProblem = { id: "unit:regulus-agent.service", kind: "unit", name: "regulus-agent.service", status: "differs", fixable: false, feature: "service" };

const units = (problems: UnitProblem[], extra: Partial<AgentUnits> = {}): AgentUnits => ({ managed: true, total: 9, problems, at: now, ...extra });

const agent = (extra: Partial<Agent> = {}): Agent => ({
  id: "agent-1",
  name: "web1",
  role: "agent",
  version: "0.8.0",
  status: "connected",
  connected_at: now,
  last_heartbeat: now,
  metrics_at: now,
  uptime_seconds: 100,
  ...extra,
});

type Call = { method: string; path: string; body?: unknown };

function mockHub(routes: Record<string, { status?: number; data: unknown }[]>): Call[] {
  const calls: Call[] = [];
  const seen: Record<string, number> = {};
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const key = `${method} ${path}`;
      calls.push({ method, path, body: init?.body ? (JSON.parse(init.body as string) as unknown) : undefined });
      const queue = routes[key] ?? [{ status: 404, data: { error: "not found" } }];
      const i = Math.min(seen[key] ?? 0, queue.length - 1);
      seen[key] = (seen[key] ?? 0) + 1;
      const { status = 200, data } = queue[i];
      return Promise.resolve({ ok: status < 400, status, headers: new Headers(), json: () => Promise.resolve(data), text: () => Promise.resolve(JSON.stringify(data)) });
    }),
  );
  return calls;
}

const wrap = (node: React.ReactNode, user: User = admin, language?: "it") => {
  if (language) window.localStorage.setItem("regulus.language", language);
  return render(
    <LanguageProvider>
      <SessionContext.Provider value={{ user, signOut: () => Promise.resolve(), expired: vi.fn() }}>{node}</SessionContext.Provider>
    </LanguageProvider>,
  );
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  window.localStorage.clear();
});

describe("what the units of an agent say", () => {
  it("never reads an agent that reported nothing as ok", () => {
    expect(unitsView(undefined)).toBe("not_reported");
    expect(unitsView(units([]))).toBe("ok");
    expect(unitsView(units([], { managed: false }))).toBe("unmanaged");
    expect(unitsView(units([missingApps]))).toBe("problems");
    wrap(<UnitsCard agent={agent()} canRepair />);
    expect(screen.getByText("not reported")).toBeInTheDocument();
    expect(screen.queryByText("all in place")).toBeNull();
  });

  it("says when there was nothing to check, and when everything is in place", () => {
    wrap(<UnitsCard agent={agent({ units: units([], { managed: false, total: 0 }) })} canRepair />);
    expect(screen.getByText("not checked")).toBeInTheDocument();
    cleanup();
    wrap(<UnitsCard agent={agent({ units: units([]) })} canRepair />);
    expect(screen.getByText("all in place")).toBeInTheDocument();
  });

  it("is not listed on the Updates page when everything is in place", () => {
    const { container } = wrap(<UnitsCard agent={agent({ units: units([]) })} canRepair hideOk />);
    expect(container).toBeEmptyDOMElement();
  });

  it("gives the command for each case: host-sync, systemctl, the installer at the agent's version", () => {
    expect(unitFix(missingApps, "0.8.0")).toEqual({ kind: "hostSync", command: "sudo regulus host-sync" });
    expect(unitFix(inactiveApt, "0.8.0")).toEqual({ kind: "inactive", command: "sudo systemctl enable --now regulus-agent-apt.path" });
    const re = unitFix(differs, "0.8.0");
    expect(re.kind).toBe("reinstall");
    expect(re.command).toContain("releases/download/v0.8.0/install.sh");
    expect(re.command).toContain("--version 0.8.0");
    expect(re.command).not.toContain("--role agent");
    expect(re.command).not.toContain("HOST:PORT");
    // A missing unit that host-sync does not write needs the installer too.
    expect(unitFix({ ...differs, status: "missing" }, "0.8.0").kind).toBe("reinstall");
    // A differing unit marked fixable uses host-sync.
    expect(unitFix({ ...differs, fixable: true }, "0.8.0")).toEqual({ kind: "hostSync", command: "sudo regulus host-sync" });
  });

  it("lists each unit that is not ok with what needs it and the command", () => {
    wrap(<UnitsCard agent={agent({ units: units([missingApps, inactiveApt, differs]) })} canRepair />);
    const card = within(screen.getByRole("group", { name: "Regulus units of web1" }));
    expect(card.getByText("3 units to fix")).toBeInTheDocument();
    expect(card.getByText(/missing\. Needed for: Docker and the apps\./)).toBeInTheDocument();
    expect(card.getByText(/installed but not active\. Needed for: system packages \(apt\)\./)).toBeInTheDocument();
    expect(card.getByText(/differs from the one this version ships\. Needed for: the agent itself\./)).toBeInTheDocument();
    expect(card.getByText("sudo regulus host-sync")).toBeInTheDocument();
    expect(card.getByText("sudo systemctl enable --now regulus-agent-apt.path")).toBeInTheDocument();
    expect(card.getByText(/install\.sh --version 0\.8\.0$/)).toBeInTheDocument();
    // Only the unit a repair can create gets the button.
    expect(card.getAllByRole("button")).toHaveLength(1);
    expect(card.getByRole("button", { name: "Repair regulus-agent-apps.path" })).toBeInTheDocument();
  });

  it("offers no button to a person who cannot update, and still gives the command", () => {
    wrap(<UnitsCard agent={agent({ units: units([missingApps]) })} canRepair={false} />, viewer);
    expect(screen.queryByRole("button")).toBeNull();
    expect(screen.getByText("sudo regulus host-sync")).toBeInTheDocument();
  });

  it("is in Italian", () => {
    wrap(<UnitsCard agent={agent({ units: units([inactiveApt]) })} canRepair />, admin, "it");
    expect(screen.getByRole("group", { name: "Unità Regulus di web1" })).toBeInTheDocument();
    expect(screen.getByText("1 unità da sistemare")).toBeInTheDocument();
    expect(screen.getByText(/installata ma non attiva\. Serve a: pacchetti di sistema \(apt\)\./)).toBeInTheDocument();
    expect(screen.getByText("Esegui su questo server per avviarla:")).toBeInTheDocument();
    cleanup();
    wrap(<UnitsCard agent={agent()} canRepair />, admin, "it");
    expect(screen.getByText("non comunicate")).toBeInTheDocument();
  });

  it("asks the hub to repair, with the ids the agent reported, and says it was handed over", async () => {
    const calls = mockHub({ "POST /api/agents/agent-1/units/repair": [{ status: 202, data: { items: [missingApps.id], state: "queued" } }] });
    const onRequested = vi.fn();
    wrap(<UnitsCard agent={agent({ units: units([missingApps, inactiveApt]) })} canRepair onRequested={onRequested} />);
    await userEvent.click(screen.getByRole("button", { name: "Repair regulus-agent-apps.path" }));
    await waitFor(() => expect(onRequested).toHaveBeenCalled());
    expect(calls).toEqual([{ method: "POST", path: "/api/agents/agent-1/units/repair", body: { items: [missingApps.id] } }]);
    expect(await screen.findByText(/The repair was handed to this server/)).toBeInTheDocument();
  });

  it("repairs all the units a repair can create with one button", async () => {
    const second: UnitProblem = { ...missingApps, id: "unit:regulus-agent-power.path", name: "regulus-agent-power.path", feature: "power" };
    const calls = mockHub({ "POST /api/agents/agent-1/units/repair": [{ status: 202, data: { items: [], state: "queued" } }] });
    wrap(<UnitsCard agent={agent({ units: units([missingApps, second, inactiveApt]) })} canRepair />);
    await userEvent.click(screen.getByRole("button", { name: "Repair all" }));
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0].body).toEqual({ items: [missingApps.id, second.id] });
  });

  it("shows why the hub refused", async () => {
    mockHub({ "POST /api/agents/agent-1/units/repair": [{ status: 409, data: { error: "no", code: "units_not_repairable" } }] });
    wrap(<UnitsCard agent={agent({ units: units([missingApps]) })} canRepair />);
    await userEvent.click(screen.getByRole("button", { name: "Repair regulus-agent-apps.path" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(/does not report that unit as missing/);
  });

  it("follows the helper: queued, then the changes, or the failure with the commands as the way out", () => {
    const at = new Date().toISOString();
    wrap(<UnitsCard agent={agent({ units: units([missingApps], { repair: { state: "queued", at } }) })} canRepair />);
    expect(screen.getByText(/Repairing…/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Repair regulus-agent-apps.path" })).toBeDisabled();
    cleanup();
    wrap(<UnitsCard agent={agent({ units: units([], { repair: { state: "done", changes: ["wrote /etc/systemd/system/regulus-agent-apps.path"], at } }) })} canRepair />);
    expect(screen.getByText("The repair is done.")).toBeInTheDocument();
    expect(screen.getByText(/wrote \/etc\/systemd\/system\/regulus-agent-apps\.path/)).toBeInTheDocument();
    cleanup();
    wrap(<UnitsCard agent={agent({ units: units([missingApps], { repair: { state: "failed", error: "not something that is missing", at } }) })} canRepair />);
    expect(screen.getByRole("alert")).toHaveTextContent(/The repair did not work: not something that is missing/);
    cleanup();
    // The result of a repair from long ago says nothing about now.
    const old = new Date(Date.now() - 3 * 3600_000).toISOString();
    wrap(<UnitsCard agent={agent({ units: units([], { repair: { state: "done", changes: ["x"], at: old } }) })} canRepair />);
    expect(screen.queryByText("The repair is done.")).toBeNull();
  });
});

const status: UpdateStatus = {
  current_version: "0.8.0",
  release_build: true,
  checks_enabled: true,
  mode: "manual",
  channel: "alpha",
  platform: "linux/amd64",
  checked_at: now,
  checking: false,
  latest: null,
  update_available: false,
  staged: null,
  downloading: false,
  apply_enabled: true,
  apply_available: false,
  applying: false,
  last_apply: null,
};

describe("the Updates page", () => {
  it("lists per server only the units that are not ok, and not a server where everything is", async () => {
    mockHub({
      "GET /api/updates": [{ data: status }],
      "GET /api/updates/rollout": [{ data: { state: "idle", candidates: [], waiting: [] } }],
      "GET /api/updates/apt": [{ data: { servers: [], run: null } }],
      "GET /api/agents?all=true": [
        {
          data: [
            agent({ id: "local", name: "hub-server", role: "hub" }),
            agent({ id: "a1", name: "web1", units: units([missingApps]) }),
            agent({ id: "a2", name: "db1", units: units([]) }),
            agent({ id: "a3", name: "old1" }),
          ],
        },
      ],
    });
    wrap(<UpdatesPage />);
    const web = within(await screen.findByRole("group", { name: "Regulus units of web1" }));
    expect(web.getByText("1 unit to fix")).toBeInTheDocument();
    expect(web.getByText("sudo regulus host-sync")).toBeInTheDocument();
    // Everything in place: not listed. The hub's own server: not here either.
    expect(screen.queryByRole("group", { name: "Regulus units of db1" })).toBeNull();
    expect(screen.queryByRole("group", { name: "Regulus units of hub-server" })).toBeNull();
    // An old agent says nothing, and that is not "ok".
    const old = within(screen.getByRole("group", { name: "Regulus units of old1" }));
    expect(old.getByText("not reported")).toBeInTheDocument();
    expect(old.queryByText("all in place")).toBeNull();
  });
});

describe("the node window", () => {
  const nodeHub = (a: Agent, extra: Record<string, { status?: number; data: unknown }[]> = {}) =>
    mockHub({
      "GET /api/updates": [{ data: status }],
      "GET /api/updates/rollout": [{ data: { state: "idle", candidates: [], waiting: [] } }],
      "GET /api/updates/apt": [{ data: { servers: [], run: null } }],
      [`GET /api/agents/${a.id}`]: [{ data: a }],
      ...extra,
    });

  it("shows the units of the node with a Repair button, and asks the hub to repair", async () => {
    const a = agent({ units: units([missingApps]) });
    const calls = nodeHub(a, { "POST /api/agents/agent-1/units/repair": [{ status: 202, data: { items: [missingApps.id], state: "queued" } }] });
    wrap(<NodeUpdates agent={a} online />);
    await userEvent.click(await screen.findByRole("button", { name: "Repair regulus-agent-apps.path" }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST")).toBe(true));
    expect(calls.find((c) => c.method === "POST")?.body).toEqual({ items: [missingApps.id] });
  });

  it("reads the units from the hub, not from the list the window was given", async () => {
    nodeHub(agent({ units: units([inactiveApt]) }));
    wrap(<NodeUpdates agent={agent()} online />);
    expect(await screen.findByText("1 unit to fix")).toBeInTheDocument();
  });

  it("says a node that reports nothing is not reported, and has no units card for the hub's own server or an offline node", async () => {
    nodeHub(agent());
    wrap(<NodeUpdates agent={agent()} online />);
    expect(await screen.findByText("not reported")).toBeInTheDocument();
    cleanup();
    nodeHub(agent({ id: "local", role: "hub" }));
    wrap(<NodeUpdates agent={agent({ id: "local", role: "hub" })} online />);
    await screen.findByText("Regulus Mesh");
    expect(screen.queryByText("not reported")).toBeNull();
    cleanup();
    nodeHub(agent());
    wrap(<NodeUpdates agent={agent()} online={false} />);
    await screen.findByText("Regulus Mesh");
    expect(screen.queryByText("not reported")).toBeNull();
  });

  it("shows the units without a button to a person who cannot update", () => {
    wrap(<NodeUpdates agent={agent({ units: units([missingApps]) })} online />, viewer);
    expect(screen.getByText("1 unit to fix")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Repair/ })).toBeNull();
  });
});
