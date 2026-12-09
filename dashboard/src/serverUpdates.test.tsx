import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type {
  Agent,
  AptRun,
  AptServer,
  AptStatus,
  RolloutStatus,
  UpdateStatus,
  User,
} from "./api";
import { LanguageProvider } from "./i18n";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS } from "./test-users";
import { UpdatesPage } from "./updates";

// The per-server stack of the Updates page (#451): the operating system's
// packages (apt) and Regulus Mesh of every server, with the servers to act on
// ticked.

const now = new Date().toISOString();
const admin: User = {
  username: "admin",
  role: "admin",
  permissions: ADMIN_PERMISSIONS,
  created_at: now,
  disabled: false,
  two_factor: false,
};

const status: UpdateStatus = {
  current_version: "0.5.0-alpha.1",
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

const agent = (id: string, name: string, extra: Partial<Agent> = {}): Agent =>
  ({
    id,
    name,
    version: "0.5.0-alpha.1",
    status: "connected",
    connected_at: now,
    last_heartbeat: now,
    metrics_at: now,
    uptime_seconds: 100,
    ...extra,
  }) as Agent;

const server = (id: string, extra: Partial<AptServer> = {}): AptServer => ({
  id,
  hostname: id,
  reporting: true,
  supported: true,
  refreshed_at: new Date(Date.now() - 600_000).toISOString(),
  upgradable: 3,
  security: 2,
  held: 1,
  reboot_required: false,
  fresh: true,
  packages: [
    { name: "libssl3", old_version: "3.0.2-1", new_version: "3.0.2-2", security: true },
    { name: "openssh-server", old_version: "1:8.9-1", new_version: "1:8.9-2", security: true },
    { name: "tzdata", old_version: "2024a", new_version: "2024b", security: false },
  ],
  ...extra,
});

const idleRollout: RolloutStatus = {
  target: "0.5.0-alpha.1",
  state: "idle",
  candidates: [],
  agents: [],
  started_at: null,
  finished_at: null,
};

interface Call {
  method: string;
  path: string;
  body: unknown;
}

function mockHub(given: Record<string, { status?: number; data: unknown }[]>): Call[] {
  const responses: Record<string, { status?: number; data: unknown }[]> = {
    "GET /api/updates": [{ data: status }],
    "GET /api/updates/rollout": [{ data: idleRollout }],
    ...given,
  };
  const calls: Call[] = [];
  const index: Record<string, number> = {};
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const key = `${method} ${path}`;
      calls.push({ method, path, body: init?.body ? (JSON.parse(init.body as string) as unknown) : undefined });
      const queue = responses[key] ?? [{ status: 404, data: { error: "not found" } }];
      const i = Math.min(index[key] ?? 0, queue.length - 1);
      index[key] = (index[key] ?? 0) + 1;
      const { status: code = 200, data } = queue[i];
      return Promise.resolve({ ok: code < 400, status: code, json: () => Promise.resolve(data) });
    }),
  );
  return calls;
}

function renderPage(language?: "it") {
  if (language) window.localStorage.setItem("regulus.language", language);
  return render(
    <LanguageProvider>
      <SessionContext.Provider value={{ user: admin, signOut: () => Promise.resolve(), expired: vi.fn() }}>
        <UpdatesPage />
      </SessionContext.Provider>
    </LanguageProvider>,
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  window.localStorage.clear();
});

const fleet = [
  agent("local", "hub-server", { role: "hub" }),
  agent("agent-1", "web1"),
  agent("agent-2", "db1", { status: "offline", version: "0.5.0-alpha.1" }),
];

function stack(name: string) {
  return screen.findByRole("group", { name: `Updates of ${name}` });
}

describe("the per-server stack of the Updates page", () => {
  it("draws apt and Regulus Mesh cards for each server, as the design does", async () => {
    mockHub({
      "GET /api/agents?all=true": [{ data: fleet }],
      "GET /api/updates/apt": [
        { data: { servers: [server("local"), server("agent-1", { reporting: false, packages: [] })], run: null } satisfies AptStatus },
      ],
    });
    renderPage();
    const hub = within(await stack("hub-server"));
    expect(hub.getByText("System packages (apt)")).toBeInTheDocument();
    expect(hub.getByText("Regulus Mesh")).toBeInTheDocument();
    expect(hub.getByText("3 packages")).toBeInTheDocument();
    expect(hub.getByText("2 security")).toBeInTheDocument();
    expect(hub.getByText("1 held")).toBeInTheDocument();
    expect(hub.getByText("0.5.0-alpha.1")).toBeInTheDocument();
    expect(hub.getByText(/Package lists refreshed .+ ago/)).toBeInTheDocument();
    const tags = within(hub.getByRole("list", { name: "Upgradable packages of hub-server" }));
    expect(tags.getAllByRole("listitem").map((e) => e.textContent)).toEqual(["libssl3", "openssh-server", "tzdata"]);
    expect(tags.getByTitle("libssl3: security update, 3.0.2-1 to 3.0.2-2")).toBeInTheDocument();

    // An agent that sends no packages is said to, and gets no buttons for them.
    const web = within(await stack("web1"));
    expect(web.getByText("Unknown")).toBeInTheDocument();
    expect(web.getByText(/does not report its packages/)).toBeInTheDocument();
    expect(web.queryByRole("button", { name: "Refresh list" })).not.toBeInTheDocument();

    // A server that is offline says so, as in the design, and cannot be ticked.
    expect(await screen.findByText(/Server offline: remote updates are paused/)).toBeInTheDocument();
    expect(screen.getByRole("checkbox", { name: "Select db1" })).toBeDisabled();
  });

  it("shows nothing about packages on a hub that does not have them yet", async () => {
    mockHub({ "GET /api/agents?all=true": [{ data: fleet }] });
    renderPage();
    await screen.findByRole("heading", { name: "Regulus Mesh on this hub" });
    expect(screen.queryByText("System packages (apt)")).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Updates by server" })).not.toBeInTheDocument();
  });

  it("says a machine without apt has nothing to manage", async () => {
    mockHub({
      "GET /api/agents?all=true": [{ data: [fleet[1]] }],
      "GET /api/updates/apt": [{ data: { servers: [server("agent-1", { supported: false, packages: [], upgradable: 0, security: 0, held: 0 })], run: null } }],
    });
    renderPage();
    const web = within(await stack("web1"));
    expect(await web.findByText("No apt")).toBeInTheDocument();
    expect(web.getByText(/nothing to manage here/)).toBeInTheDocument();
    expect(web.queryByRole("button", { name: "Refresh list" })).not.toBeInTheDocument();
  });

  it("refreshes the list of one server as a step of its own", async () => {
    const calls = mockHub({
      "GET /api/agents?all=true": [{ data: [fleet[1]] }],
      "GET /api/updates/apt": [{ data: { servers: [server("agent-1", { fresh: false })], run: null } }],
      "POST /api/updates/apt/refresh": [
        { status: 202, data: { servers: [server("agent-1", { fresh: false })], run: { kind: "refresh", state: "running", servers: [{ id: "agent-1", status: "running" }], started_at: now, finished_at: null } satisfies AptRun } },
      ],
    });
    renderPage();
    const web = within(await stack("web1"));
    // Before the refresh the lists are old: refreshing is offered, upgrading is not.
    expect(web.getByText(/Refresh the list before applying/)).toBeInTheDocument();
    expect(web.queryByRole("button", { name: /^Upgrade/ })).not.toBeInTheDocument();
    await userEvent.click(web.getByRole("button", { name: "Refresh list" }));
    await waitFor(() =>
      expect(calls).toContainEqual({ method: "POST", path: "/api/updates/apt/refresh", body: { agents: ["agent-1"] } }),
    );
    expect(await screen.findByRole("group", { name: "Package run" })).toHaveTextContent("Refreshing package lists: in progress");
  });

  it("applies after a confirmation that lists the packages, for the servers ticked", async () => {
    const calls = mockHub({
      "GET /api/agents?all=true": [{ data: [fleet[0], fleet[1]] }],
      "GET /api/updates/apt": [
        { data: { servers: [server("local"), server("agent-1", { upgradable: 1, security: 0, packages: [{ name: "tzdata", old_version: "2024a", new_version: "2024b", security: false }] })], run: null } },
      ],
      "POST /api/updates/apt/apply": [{ status: 202, data: { servers: [], run: { kind: "apply", scope: "security", state: "running", servers: [{ id: "local", status: "running" }], started_at: now, finished_at: null } } }],
    });
    renderPage();
    await stack("hub-server");
    const bar = screen.getByRole("group", { name: "Package updates of the selected servers" });
    // Nothing is ticked: nothing can be applied.
    expect(within(bar).getByRole("button", { name: "Apply security updates" })).toBeDisabled();
    await userEvent.click(screen.getByRole("checkbox", { name: "Select hub-server" }));
    await userEvent.click(screen.getByRole("checkbox", { name: "Select web1" }));
    await userEvent.click(within(bar).getByRole("button", { name: "Apply security updates" }));

    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("Apply security updates");
    expect(dialog).toHaveTextContent("already installed on this server");
    expect(dialog).toHaveTextContent("does not install new programs, remove any");
    expect(dialog).toHaveTextContent("libssl3: 3.0.2-1 → 3.0.2-2 (security)");
    // The packages that are not security updates are not part of this choice.
    expect(dialog).not.toHaveTextContent("tzdata");
    // web1 has no security update: it is named and left out of the run.
    expect(dialog).toHaveTextContent("web1: nothing to upgrade for this choice.");
    expect(dialog).toHaveTextContent("Dry run (apt-get -s upgrade)");
    await userEvent.click(within(dialog).getByRole("button", { name: "Apply to this server" }));
    await waitFor(() =>
      expect(calls).toContainEqual({ method: "POST", path: "/api/updates/apt/apply", body: { agents: ["local"], scope: "security", confirm: true } }),
    );
    expect(await screen.findByRole("group", { name: "Package run" })).toHaveTextContent("Applying security updates: in progress");
    expect(screen.getByRole("button", { name: "Stop after this server" })).toBeInTheDocument();
  });

  it("does not apply while a server's lists are old", async () => {
    const calls = mockHub({
      "GET /api/agents?all=true": [{ data: [fleet[1]] }],
      "GET /api/updates/apt": [{ data: { servers: [server("agent-1", { fresh: false })], run: null } }],
    });
    renderPage();
    await stack("web1");
    await userEvent.click(screen.getByRole("checkbox", { name: "Select web1" }));
    await userEvent.click(screen.getByRole("button", { name: "Apply all updates" }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("were not refreshed in the last hour");
    expect(within(dialog).getByRole("button", { name: "Apply to this server" })).toBeDisabled();
    await userEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(calls.some((c) => c.path === "/api/updates/apt/apply")).toBe(false);
  });

  it("warns outside the maintenance window and still lets the administrator apply", async () => {
    mockHub({
      "GET /api/agents?all=true": [{ data: [fleet[1]] }],
      "GET /api/updates/apt": [
        { data: { window: { start: "03:00", end: "05:00", open: false }, servers: [server("agent-1")], run: null } satisfies AptStatus },
      ],
    });
    renderPage();
    await stack("web1");
    await userEvent.click(screen.getByRole("checkbox", { name: "Select web1" }));
    await userEvent.click(screen.getByRole("button", { name: "Apply all updates" }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("outside the maintenance window you set (03:00 to 05:00, hub time)");
    expect(within(dialog).getByRole("button", { name: "Apply to this server" })).toBeEnabled();
  });

  it("names every server in the confirmation when several are ticked", async () => {
    mockHub({
      "GET /api/agents?all=true": [{ data: [fleet[0], fleet[1]] }],
      "GET /api/updates/apt": [{ data: { servers: [server("local"), server("agent-1")], run: null } }],
    });
    renderPage();
    await stack("web1");
    await userEvent.click(screen.getByRole("checkbox", { name: "Select all servers" }));
    await userEvent.click(screen.getByRole("button", { name: "Apply all updates" }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("on 2 servers, one at a time, and stops at the first failure");
    expect(dialog).toHaveTextContent("hub-server");
    expect(dialog).toHaveTextContent("web1");
    expect(dialog).toHaveTextContent("tzdata: 2024a → 2024b");
    expect(within(dialog).getByRole("button", { name: "Apply to 2 servers" })).toBeEnabled();
  });

  it("refreshes the lists of every ticked server at once", async () => {
    const calls = mockHub({
      "GET /api/agents?all=true": [{ data: [fleet[0], fleet[1]] }],
      "GET /api/updates/apt": [{ data: { servers: [server("local"), server("agent-1")], run: null } }],
      "POST /api/updates/apt/refresh": [{ status: 202, data: { servers: [], run: null } }],
    });
    renderPage();
    await stack("web1");
    await userEvent.click(screen.getByRole("checkbox", { name: "Select all servers" }));
    expect(screen.getByText("2 selected")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Refresh package lists" }));
    await waitFor(() =>
      expect(calls).toContainEqual({ method: "POST", path: "/api/updates/apt/refresh", body: { agents: ["local", "agent-1"] } }),
    );
  });

  it("shows what a run did, server by server, and what stopped it", async () => {
    mockHub({
      "GET /api/agents?all=true": [{ data: [fleet[0], fleet[1]] }],
      "GET /api/updates/apt": [
        {
          data: {
            servers: [server("local"), server("agent-1")],
            run: {
              kind: "apply",
              scope: "all",
              state: "failed",
              started_at: now,
              finished_at: now,
              servers: [
                { id: "local", status: "failed", message: "apt.upgrade failed: exit status 100: E: Could not get lock" },
                { id: "agent-1", status: "skipped", code: "apt_stopped", message: "not reached: the run stopped" },
              ],
            },
          } satisfies AptStatus,
        },
      ],
    });
    renderPage();
    const run = await screen.findByRole("group", { name: "Package run" });
    expect(run).toHaveTextContent("Applying all updates: stopped by a failure");
    expect(run).toHaveTextContent("hub-server: failed — apt.upgrade failed: exit status 100: E: Could not get lock");
    expect(run).toHaveTextContent("web1: not tried — not reached: the run stopped");
    expect(within(run).queryByRole("button", { name: "Stop after this server" })).not.toBeInTheDocument();
  });

  it("updates Regulus Mesh on one server, and asks first when that lowers its level", async () => {
    const behind: RolloutStatus = {
      ...idleRollout,
      target: "0.6.0-alpha.1",
      target_level: "alpha",
      lowers_level: 1,
      candidates: [{ id: "agent-1", hostname: "web1", from: "0.5.0", status: "pending", lowers_level: true }],
    };
    const calls = mockHub({
      "GET /api/agents?all=true": [{ data: [fleet[1]] }],
      "GET /api/updates/apt": [{ data: { servers: [server("agent-1")], run: null } }],
      "GET /api/updates/rollout": [{ data: behind }],
      "POST /api/updates/rollout": [{ status: 202, data: { ...behind, state: "running", agents: [{ id: "agent-1", from: "0.5.0", status: "offered" }] } }],
    });
    renderPage();
    const web = within(await stack("web1"));
    expect(await web.findByText("0.5.0 → 0.6.0-alpha.1")).toBeInTheDocument();
    const button = web.getByRole("button", { name: "Update Mesh" });
    // The level goes down (stable to alpha): the warning stays on the card, and
    // the yes is asked once, in the dialog the button opens (#693).
    expect(web.getByText(/a less stable level than the one it runs now/)).toBeInTheDocument();
    await userEvent.click(button);
    const dialog = within(screen.getByRole("alertdialog", { name: "Update web1 to 0.6.0-alpha.1" }));
    expect(dialog.getByRole("button", { name: "Confirm" })).toBeDisabled();
    await userEvent.click(dialog.getByRole("checkbox", { name: "Move web1 to alpha" }));
    await userEvent.click(dialog.getByRole("button", { name: "Confirm" }));
    await waitFor(() =>
      expect(calls).toContainEqual({ method: "POST", path: "/api/updates/rollout", body: { wave_size: 1, confirm_lower_level: true, agents: ["agent-1"] } }),
    );
  });

  // #695: right after a hub update the page shows what each server reported.
  describe("the state shown after a hub update (#695)", () => {
    const hubNew = { ...status, current_version: "0.6.0-alpha.1" };
    const target = { ...idleRollout, target: "0.6.0-alpha.1" };
    const apt = (id: string) => ({ servers: [server(id)], run: null }) satisfies AptStatus;

    it("says a server is on the old version while the hub is on the new, as a mixed pair, and a reload says the same", async () => {
      const behind = { ...target, candidates: [{ id: "agent-1", hostname: "web1", from: "0.5.0-alpha.1", status: "pending" as const }] };
      const given = {
        "GET /api/updates": [{ data: hubNew }],
        "GET /api/agents?all=true": [{ data: [agent("agent-1", "web1", { version: "0.5.0-alpha.1" })] }],
        "GET /api/updates/apt": [{ data: apt("agent-1") }],
        "GET /api/updates/rollout": [{ data: behind }],
      };
      mockHub(given);
      const first = renderPage();
      let web = within(await stack("web1"));
      expect(await web.findByText("0.5.0-alpha.1 → 0.6.0-alpha.1")).toBeInTheDocument();
      expect(web.getByText(/Runs an older release than the hub \(0\.6\.0-alpha\.1\)/)).toBeInTheDocument();
      expect(web.getByText(/Reported .+ ago/)).toBeInTheDocument();
      expect(web.getByText(/run different releases/)).toBeInTheDocument();
      expect(web.queryByText("updated")).not.toBeInTheDocument();
      first.unmount();
      // A reload reads the same state and shows the same.
      mockHub(given);
      renderPage();
      web = within(await stack("web1"));
      expect(await web.findByText("0.5.0-alpha.1 → 0.6.0-alpha.1")).toBeInTheDocument();
      expect(web.getByText(/run different releases/)).toBeInTheDocument();
    });

    it("shows no warning when both run the new version", async () => {
      mockHub({
        "GET /api/updates": [{ data: hubNew }],
        "GET /api/agents?all=true": [{ data: [agent("agent-1", "web1", { version: "0.6.0-alpha.1" })] }],
        "GET /api/updates/apt": [{ data: apt("agent-1") }],
        "GET /api/updates/rollout": [{ data: target }],
      });
      renderPage();
      const web = within(await stack("web1"));
      expect(await web.findByText(/^Runs the same release as the hub\. Reported .+ ago\.$/)).toBeInTheDocument();
      expect(web.queryByText(/run different releases/)).not.toBeInTheDocument();
    });

    it("shows a server that has not reported as unknown, never as updated or current", async () => {
      mockHub({
        "GET /api/updates": [{ data: hubNew }],
        "GET /api/agents?all=true": [{ data: [agent("agent-1", "web1", { version: "" })] }],
        "GET /api/agents": [{ data: [agent("agent-1", "web1", { version: "" })] }],
        "GET /api/updates/apt": [{ data: apt("agent-1") }],
        "GET /api/updates/rollout": [{ data: target }],
      });
      renderPage();
      const web = within(await stack("web1"));
      expect(await web.findByText("Has not reported its version yet.")).toBeInTheDocument();
      expect(web.queryByText(/Runs the same release as the hub/)).not.toBeInTheDocument();
      expect(web.queryByText("updated")).not.toBeInTheDocument();
      // Nor does the rollout section call everything up to date.
      expect(await screen.findByText(/has not reported its version: web1/)).toBeInTheDocument();
      expect(screen.queryByText(/All servers are up to date/)).not.toBeInTheDocument();
    });

    it("does not show the 'updated' of an older rollout against a server on another version", async () => {
      const old = {
        ...target,
        state: "done" as const,
        started_at: now,
        finished_at: now,
        agents: [{ id: "agent-1", hostname: "web1", from: "0.4.0-alpha.1", status: "updated" as const }],
      };
      mockHub({
        "GET /api/updates": [{ data: hubNew }],
        "GET /api/agents?all=true": [{ data: [agent("agent-1", "web1", { version: "0.5.0-alpha.1" })] }],
        "GET /api/updates/apt": [{ data: apt("agent-1") }],
        "GET /api/updates/rollout": [{ data: old }],
      });
      renderPage();
      const web = within(await stack("web1"));
      expect(await web.findByText(/Runs 0\.5\.0-alpha\.1 while the hub runs 0\.6\.0-alpha\.1/)).toBeInTheDocument();
      expect(web.queryByRole("status", { name: "Progress of the Regulus update of this server" })).not.toBeInTheDocument();
    });

    it("shows 'updated' when the server reports the version of the hub", async () => {
      const done = {
        ...target,
        state: "done" as const,
        started_at: now,
        finished_at: now,
        agents: [{ id: "agent-1", hostname: "web1", from: "0.5.0-alpha.1", status: "updated" as const }],
      };
      mockHub({
        "GET /api/updates": [{ data: hubNew }],
        "GET /api/agents?all=true": [{ data: [agent("agent-1", "web1", { version: "0.6.0-alpha.1" })] }],
        "GET /api/updates/apt": [{ data: apt("agent-1") }],
        "GET /api/updates/rollout": [{ data: done }],
      });
      renderPage();
      const web = within(await stack("web1"));
      expect(await web.findByRole("status", { name: "Progress of the Regulus update of this server" })).toHaveTextContent("updated");
    });
  });

  it("points the hub's Mesh card at the hub's own update", async () => {
    mockHub({
      "GET /api/agents?all=true": [{ data: [fleet[0]] }],
      "GET /api/updates": [
        {
          data: {
            ...status,
            update_available: true,
            latest: { version: "0.6.0", tag: "v0.6.0", prerelease: false, channel: "stable", url: "https://github.com/x", notes: "", published_at: now },
          },
        },
      ],
      "GET /api/updates/apt": [{ data: { servers: [server("local", { upgradable: 0, security: 0, held: 0, packages: [] })], run: null } }],
    });
    renderPage();
    const hub = within(await stack("hub-server"));
    expect(await hub.findByText("0.5.0-alpha.1 → 0.6.0")).toBeInTheDocument();
    expect(hub.getByText("Up to date")).toBeInTheDocument();
    expect(hub.getByRole("button", { name: "Update Mesh" })).toBeEnabled();
  });

  it("says a restart is required and that Regulus does not do it", async () => {
    mockHub({
      "GET /api/agents?all=true": [{ data: [fleet[1]] }],
      "GET /api/updates/apt": [{ data: { servers: [server("agent-1", { reboot_required: true })], run: null } }],
    });
    renderPage();
    const web = within(await stack("web1"));
    expect(web.getByText("Restart required")).toBeInTheDocument();
    expect(web.getByText(/Regulus does not restart servers/)).toBeInTheDocument();
  });

  it("is in Italian", async () => {
    mockHub({
      "GET /api/agents?all=true": [{ data: [fleet[1]] }],
      "GET /api/updates/apt": [{ data: { servers: [server("agent-1")], run: null } }],
    });
    renderPage("it");
    const web = within(await screen.findByRole("group", { name: "Aggiornamenti di web1" }));
    expect(web.getByText("Pacchetti di sistema (apt)")).toBeInTheDocument();
    expect(web.getByText("3 pacchetti")).toBeInTheDocument();
    expect(web.getByText("2 di sicurezza")).toBeInTheDocument();
    expect(web.getByRole("button", { name: "Aggiorna lista" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Applica gli aggiornamenti di sicurezza" })).toBeInTheDocument();
  });
});
