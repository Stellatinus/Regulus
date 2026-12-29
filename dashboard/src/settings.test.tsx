import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Agent, User } from "./api";
import { AutomationsPage, loadAutomations } from "./AutomationsPage";
import type { Automation } from "./automations/model";
import { FakeSocket } from "./fake-socket";
import { LiveProvider } from "./live";
import { ServicesPage } from "./ServicesPage";
import { SettingsPage } from "./SettingsPage";
import { clampSeconds, welcomeMinMs } from "./lab";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS } from "./test-users";

const now = new Date().toISOString();
const admin: User = { username: "ana", role: "admin", permissions: ADMIN_PERMISSIONS, created_at: now, disabled: false, two_factor: false };

type Handler = (req: { path: string; body: unknown }) => { status?: number; data?: unknown };

function mockHub(extra: Record<string, Handler> = {}) {
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      const handlers: Record<string, Handler> = {
        "GET /api/agents?all=true": () => ({ data: [] as Agent[] }),
        "GET /api/account/two-factor": () => ({ data: { enabled: false, mandatory: false, policy: "off", recovery_codes_left: 0 } }),
        "GET /api/account/sessions": () => ({ data: [] }),
        "GET /api/plugins": () => ({ data: { hub: { enabled: false, plugins: [] } } }),
        "GET /api/store": () => ({ data: { sources: [], plugins: [] } }),
        ...extra,
      };
      const key = `${init?.method ?? "GET"} ${path}`;
      const match =
        handlers[key] ??
        Object.entries(handlers).find(([k]) => (k.endsWith("/") && key.startsWith(k)) || (k.includes("*") && new RegExp(`^${k.replace(/\*/g, "[^/]+")}$`).test(key)))?.[1];
      const body = init?.body ? JSON.parse(String(init.body)) : undefined;
      const { status = 200, data } = match?.({ path, body }) ?? { status: 404, data: { error: "not found" } };
      return Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data) });
    }),
  );
}

function renderAs(page: React.ReactNode, user: User = admin) {
  return render(
    <SessionContext.Provider value={{ user, signOut: () => Promise.resolve(), expired: vi.fn() }}>
      <LiveProvider>{page}</LiveProvider>
    </SessionContext.Provider>,
  );
}

beforeEach(() => {
  window.localStorage.clear();
  window.location.hash = "";
  mockHub();
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  window.location.hash = "";
});

describe("Settings, Security", () => {
  it("keeps the terminal over HTTP off, asks twice and then turns it on", async () => {
    window.location.hash = "#/settings/security";
    let on = false;
    const put = vi.fn();
    mockHub({
      "GET /api/settings/terminal-http": () => ({ data: { terminal_over_http: on } }),
      "PUT /api/settings/terminal-http": () => {
        put();
        on = true;
        return { data: { terminal_over_http: on } };
      },
    });
    const user = userEvent.setup();
    renderAs(<SettingsPage />);
    expect(await screen.findByText("Off: the terminal needs HTTPS.")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /Enable terminal over HTTP/ }));
    // First confirmation: a warning.
    expect(screen.getByRole("dialog", { name: "Enable the terminal over HTTP?" })).toBeInTheDocument();
    expect(put).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "I understand, continue" }));
    // Second: a word to type; the button stays off until it is right.
    const enable = screen.getByRole("button", { name: "Enable it" });
    expect(enable).toBeDisabled();
    await user.type(screen.getByRole("textbox"), "HTTP");
    expect(enable).toBeEnabled();
    await user.click(enable);

    expect(put).toHaveBeenCalledTimes(1);
    expect(await screen.findByText("On: the terminal works over plain HTTP.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Disable terminal over HTTP" })).toBeInTheDocument();
  });

  it("does not turn it on when the first confirmation is cancelled", async () => {
    window.location.hash = "#/settings/security";
    const put = vi.fn();
    mockHub({
      "GET /api/settings/terminal-http": () => ({ data: { terminal_over_http: false } }),
      "PUT /api/settings/terminal-http": () => {
        put();
        return { data: { terminal_over_http: true } };
      },
    });
    const user = userEvent.setup();
    renderAs(<SettingsPage />);
    await user.click(await screen.findByRole("button", { name: /Enable terminal over HTTP/ }));
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(put).not.toHaveBeenCalled();
    expect(screen.getByText("Off: the terminal needs HTTPS.")).toBeInTheDocument();
  });

  it("turns it off with one click", async () => {
    window.location.hash = "#/settings/security";
    const put = vi.fn();
    mockHub({
      "GET /api/settings/terminal-http": () => ({ data: { terminal_over_http: true } }),
      "PUT /api/settings/terminal-http": () => {
        put();
        return { data: { terminal_over_http: false } };
      },
    });
    const user = userEvent.setup();
    renderAs(<SettingsPage />);
    await user.click(await screen.findByRole("button", { name: "Disable terminal over HTTP" }));
    expect(put).toHaveBeenCalledTimes(1);
    expect(await screen.findByText("Off: the terminal needs HTTPS.")).toBeInTheDocument();
  });

  it("is read only for someone without users.manage", async () => {
    window.location.hash = "#/settings/security";
    mockHub({ "GET /api/settings/terminal-http": () => ({ data: { terminal_over_http: false } }) });
    const viewer: User = { ...admin, role: "operator", permissions: ["settings.view"] };
    renderAs(<SettingsPage />, viewer);
    expect(await screen.findByText("Off: the terminal needs HTTPS.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Enable terminal over HTTP/ })).not.toBeInTheDocument();
  });
});

describe("Settings", () => {
  it("lists the categories in two groups and opens the one in the address", async () => {
    window.location.hash = "#/settings/appearance";
    renderAs(<SettingsPage />, { ...admin, permissions: [...ADMIN_PERMISSIONS, "tokens.create"] });
    const nav = screen.getByRole("navigation", { name: "Categories of settings" });
    expect(within(nav).getAllByRole("link").map((l) => l.textContent)).toEqual([
      "Account and security",
      "Time zone",
      "Appearance and language",
      "Lab",
      "Plugins, apps, automations",
      "Network and core",
      "Security",
      "Notifications",
      "Database",
      "Metrics and telemetry",
      "Backup",
      "Mesh updates",
      "Installation check",
    ]);
    expect(within(nav).getByRole("link", { name: "Appearance and language" })).toHaveAttribute("aria-current", "page");
    expect(screen.getByLabelText("Language")).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: "Layout density" })).toBeEnabled();
  });

  it("opens Account and security first, and hides Mesh updates from those who may not update", () => {
    renderAs(<SettingsPage />, { ...admin, role: "viewer", permissions: ["servers.read"] });
    const nav = screen.getByRole("navigation", { name: "Categories of settings" });
    expect(within(nav).getByRole("link", { name: "Account and security" })).toHaveAttribute("aria-current", "page");
    expect(within(nav).queryByRole("link", { name: "Mesh updates" })).not.toBeInTheDocument();
  });

  it("shows a viewer and an operator only Account and Appearance (#621)", () => {
    for (const perms of [["servers.read", "layout.edit"], ["servers.read", "servers.manage", "inventory.read"]]) {
      const { unmount } = renderAs(<SettingsPage />, { ...admin, role: "viewer", permissions: perms });
      const nav = screen.getByRole("navigation", { name: "Categories of settings" });
      expect(within(nav).getAllByRole("link").map((l) => l.textContent)).toEqual(["Account and security", "Time zone", "Appearance and language", "Lab"]);
      unmount();
    }
  });

  it("does not open a system category by its address for a viewer, and offers no switch (#621)", () => {
    window.location.hash = "#/settings/features";
    renderAs(<SettingsPage />, { ...admin, role: "viewer", permissions: ["servers.read"] });
    expect(screen.queryByRole("switch", { name: "Apps" })).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Account and security" })).toHaveAttribute("aria-current", "page");
  });

  it("says what the configuration file holds for the categories the dashboard cannot edit yet", () => {
    window.location.hash = "#/settings/metrics";
    renderAs(<SettingsPage />);
    expect(screen.getByText("metrics_interval")).toBeInTheDocument();
    expect(screen.getByText(/read-only here for now/)).toBeInTheDocument();
  });

  it("switches the three features, which start with Plugins and Apps on", async () => {
    window.location.hash = "#/settings/features";
    const user = userEvent.setup();
    renderAs(<SettingsPage />);
    expect(screen.getByRole("switch", { name: "Plugins" })).toBeChecked();
    expect(screen.getByRole("switch", { name: "Apps" })).toBeChecked();
    expect(screen.getByRole("switch", { name: "Automations" })).not.toBeChecked();
    await user.click(screen.getByRole("switch", { name: "Apps" }));
    await user.click(screen.getByRole("switch", { name: "Plugins" }));
    expect(window.localStorage.getItem("regulus.feature.apps")).toBe("off");
    expect(window.localStorage.getItem("regulus.feature.plugins")).toBe("off");
  });
});

describe("Services", () => {
  it("shows the installed plugins and a store tab that reads the catalog", async () => {
    window.location.hash = "#/plugins";
    const user = userEvent.setup();
    renderAs(<ServicesPage />);
    expect(await screen.findByRole("heading", { name: "Plugins" })).toBeInTheDocument();
    window.location.hash = "#/plugins/store";
    await user.click(screen.getByRole("link", { name: "Regulus Store" }));
    expect(await screen.findByText("No source is configured")).toBeInTheDocument();
  });

  it("says when plugins are switched off", () => {
    window.localStorage.setItem("regulus.feature.plugins", "off");
    renderAs(<ServicesPage />);
    expect(screen.getByText("Plugins are switched off in Settings.")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open the settings" })).toHaveAttribute("href", "#/settings/features");
  });
});

describe("the automation designer", () => {
  // The hub leaves empty fields out of what it returns (Go's omitempty).
  const asHub = (def: Automation) =>
    JSON.parse(JSON.stringify(def, (key, value: unknown) => (value === "" || (key === "requires" && Array.isArray(value) && value.length === 0) ? undefined : value))) as Automation;

  function setupHub(initial: Automation[] = [], extra: Record<string, Handler> = {}) {
    let items = initial.map((d) => ({ definition: d, owner: "admin", created_at: "2026-12-24T00:00:00Z", updated_at: "2026-12-24T00:00:00Z" }));
    mockHub({
      "GET /api/automations": () => ({ data: { automations: items.map((x) => ({ ...x, definition: asHub(x.definition) })) } }),
      "POST /api/automations": ({ body }) => {
        const def = { ...(body as Automation), enabled: false };
        items = [{ definition: def, owner: "admin", created_at: "2026-12-24T00:00:00Z", updated_at: "2026-12-24T00:00:00Z" }, ...items];
        return { data: items[0] };
      },
      "PUT /api/automations/": ({ path, body }) => {
        const id = path.split("/").pop()!;
        const def = { ...(body as Automation), id, enabled: false };
        items = items.map((x) => (x.definition.id === id ? { ...x, definition: def } : x));
        return { data: items.find((x) => x.definition.id === id) };
      },
      "DELETE /api/automations/": ({ path }) => {
        const id = path.split("/").pop()!;
        items = items.filter((x) => x.definition.id !== id);
        return { data: { deleted: id } };
      },
      "POST /api/automations/*/enable": ({ path }) => {
        const id = path.split("/")[3];
        items = items.map((x) => (x.definition.id === id ? { ...x, definition: { ...x.definition, enabled: true } } : x));
        return { data: items.find((x) => x.definition.id === id) };
      },
      "POST /api/automations/*/disable": ({ path }) => {
        const id = path.split("/")[3];
        items = items.map((x) => (x.definition.id === id ? { ...x, definition: { ...x.definition, enabled: false } } : x));
        return { data: items.find((x) => x.definition.id === id) };
      },
      "POST /api/automations/*/dry-run": () => ({
        data: {
          checks: [{ status: "ok", key: "automations.dry.daily", args: { time: "03:00" } }],
          plan: [{ status: "ok", key: "automations.plan.notify", args: { detail: "done" } }],
          runnable: true,
        },
      }),
      "GET /api/automations/*/runs": () => ({
        data: { runs: [] },
      }),
      ...extra,
    });
  }

  it("loads from the hub API and starts empty", async () => {
    setupHub();
    renderAs(<AutomationsPage />);
    expect(screen.getByRole("heading", { name: /Mesh automations/ })).toBeInTheDocument();
    expect(await screen.findByText("No automation yet")).toBeInTheDocument();
  });

  it("creates, edits, enables, disables, and deletes an automation through the hub API", async () => {
    setupHub();
    const user = userEvent.setup();
    renderAs(<AutomationsPage />);
    await screen.findByText("No automation yet");

    await user.click(screen.getByRole("button", { name: /New automation/ }));
    const name = screen.getByLabelText("Automation name");
    await user.clear(name);
    await user.type(name, "Offline alert");
    await user.selectOptions(screen.getByLabelText("Trigger (when it happens)"), "An alert opens");
    await user.selectOptions(screen.getByLabelText("Which alert"), "A node is offline");
    await user.click(screen.getByRole("button", { name: /Add an action/ }));
    await user.selectOptions(screen.getByLabelText("Action 2"), "Start an app");
    await user.type(screen.getByLabelText("App name 2"), "indexer");
    await user.type(screen.getByLabelText("Parameters of action 1"), "node is offline");
    await user.selectOptions(screen.getByLabelText("On node 2"), "all");
    await user.click(screen.getByRole("button", { name: "Save the draft" }));

    const card = await screen.findByRole("article", { name: "Offline alert" });
    expect(within(card).getByText(/An alert opens · A node is offline/)).toBeInTheDocument();
    expect(within(card).getByText(/Start an app · indexer/)).toBeInTheDocument();
    expect(within(card).getByText("Last run: never")).toBeInTheDocument();

    // Enable with confirmation dialog.
    const sw = within(card).getByRole("switch", { name: "Enable Offline alert" });
    expect(sw).not.toBeDisabled();
    expect(sw).not.toBeChecked();
    await user.click(sw);
    // The approval shows what it does and whose rights it runs with.
    expect(screen.getByRole("dialog")).toHaveTextContent("permissions of admin, who saved it last");
    expect(screen.getByRole("dialog")).toHaveTextContent("Start the app indexer");
    await user.click(screen.getByRole("button", { name: "Enable automation" }));
    expect(await within(card).findByRole("switch", { name: "Enable Offline alert" })).toBeChecked();

    // Edit and save.
    await user.click(within(card).getByRole("button", { name: "Edit Offline alert" }));
    const again = screen.getByLabelText("Automation name");
    await user.clear(again);
    await user.type(again, "Alert");
    await user.click(screen.getByRole("button", { name: "Save the draft" }));
    expect(await screen.findByRole("article", { name: "Alert" })).toBeInTheDocument();

    // Delete.
    await user.click(screen.getByRole("button", { name: "Delete Alert" }));
    await user.click(screen.getByRole("button", { name: "Delete the automation" }));
    expect(await screen.findByText("No automation yet")).toBeInTheDocument();
  });

  it("does not save an incomplete draft and says what is missing", async () => {
    setupHub();
    const user = userEvent.setup();
    renderAs(<AutomationsPage />);
    await screen.findByText("No automation yet");
    await user.click(screen.getByRole("button", { name: /New automation/ }));
    await user.clear(screen.getByLabelText("Automation name"));
    await user.selectOptions(screen.getByLabelText("Trigger (when it happens)"), "On a cron schedule");
    await user.clear(screen.getByLabelText("Cron expression"));
    await user.type(screen.getByLabelText("Cron expression"), "nonsense");
    await user.click(screen.getByRole("button", { name: "Save the draft" }));
    expect(screen.getByText("Give the automation a name.")).toBeInTheDocument();
    expect(screen.getByText("Not a cron expression: it needs five fields.")).toBeInTheDocument();
  });

  it("keeps the last action: it cannot be removed", async () => {
    setupHub();
    const user = userEvent.setup();
    renderAs(<AutomationsPage />);
    await screen.findByText("No automation yet");
    await user.click(screen.getByRole("button", { name: /New automation/ }));
    expect(screen.queryByRole("button", { name: "Remove step 1" })).toBeNull();
    await user.click(screen.getByRole("button", { name: /Add an action/ }));
    expect(screen.getByRole("button", { name: "Remove step 1" })).toBeInTheDocument();
  });

  const stored = (over: Partial<Automation>): Automation => ({ version: 1, id: "a1", name: "Nightly", enabled: false, node: "all", trigger: { kind: "schedule.daily", param: "03:00" }, condition: { kind: "always" }, requires: [], actions: [{ kind: "notify", node: "", name: "", detail: "done" }], ...over });

  it("shows why the hub refused a save, in the editor", async () => {
    setupHub([], { "POST /api/automations": () => ({ status: 409, data: { code: "too_many_automations", error: "maximum number of automations reached" } }) });
    const user = userEvent.setup();
    renderAs(<AutomationsPage />);
    await screen.findByText("No automation yet");
    await user.click(screen.getByRole("button", { name: /New automation/ }));
    await user.type(screen.getByLabelText("Parameters of action 1"), "hello");
    await user.click(screen.getByRole("button", { name: "Save the draft" }));
    expect(await screen.findByText(/as many automations as it can/)).toBeInTheDocument();
  });

  it("warns that saving an enabled automation switches it off, and hides a stale dry run", async () => {
    setupHub([stored({ enabled: true })]);
    const user = userEvent.setup();
    renderAs(<AutomationsPage />);
    await user.click(await screen.findByRole("button", { name: "Edit Nightly" }));
    expect(screen.getByText(/switches it off/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Simulate" }));
    expect(await screen.findByText("Checked by the hub.")).toBeInTheDocument();
    await user.type(screen.getByLabelText("Automation name"), "!");
    expect(screen.queryByText("Checked by the hub.")).toBeNull();
  });

  it("says when a dry run is only the browser's, and shows the steps of a run", async () => {
    setupHub([stored({})], {
      "POST /api/automations/*/dry-run": () => ({ status: 500, data: { error: "boom" } }),
      "GET /api/automations/*/runs": () => ({ data: { runs: [{ id: "r1", automation_id: "a1", version: 1, owner: "ana", trigger_kind: "alert.opened", outcome: "refused", steps: [{ kind: "node.updates", target: "n1", result: "refused", code: "permission_denied" }], started_at: now, ended_at: now }] } }),
    });
    const user = userEvent.setup();
    renderAs(<AutomationsPage />);
    await user.click(await screen.findByRole("button", { name: "Dry run of Nightly" }));
    expect(await screen.findByText(/The hub could not run the dry run \(boom\)/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Close" }));
    await user.click(screen.getByRole("button", { name: "Run history of Nightly" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText(/An alert opens/)).toBeInTheDocument();
    expect(within(dialog).getByText(/Apply package updates on a node · n1 · refused · missing permission/)).toBeInTheDocument();
  });

  it("sends the record it showed, and says when it changed meanwhile", async () => {
    const bodies: unknown[] = [];
    setupHub([stored({})], {
      "POST /api/automations/*/enable": ({ body }) => {
        bodies.push(body);
        return { status: 409, data: { code: "automation_changed", error: "changed" } };
      },
    });
    const user = userEvent.setup();
    renderAs(<AutomationsPage />);
    await user.click(await screen.findByRole("switch", { name: "Enable Nightly" }));
    await user.click(screen.getByRole("button", { name: "Enable automation" }));
    expect(await screen.findByText(/saved again after you looked at it/)).toBeInTheDocument();
    expect(bodies).toEqual([{ updated_at: "2026-12-24T00:00:00Z" }]);
  });

  it("does not offer to enable a trigger the hub has no source for", async () => {
    setupHub([stored({ trigger: { kind: "event.app_update_available", param: "any" } })]);
    renderAs(<AutomationsPage />);
    expect(await screen.findByRole("switch", { name: "Enable Nightly" })).toBeDisabled();
    expect(screen.getByText(/no source for this trigger yet/)).toBeInTheDocument();
  });

  it("does not claim there is no automation when the list cannot be read", async () => {
    setupHub([], { "GET /api/automations": () => ({ status: 500, data: { error: "boom" } }) });
    renderAs(<AutomationsPage />);
    expect(await screen.findByText("boom")).toBeInTheDocument();
    expect(screen.queryByText("No automation yet")).toBeNull();
  });

  it("imports each draft on its own, keeps the refused ones and asks before forgetting them", async () => {
    window.localStorage.setItem("regulus.automations.v1", JSON.stringify([stored({ id: "has", name: "Has" }), stored({ id: "bad", name: "Bad" }), stored({ id: "new", name: "Fresh" })]));
    const sent: string[] = [];
    setupHub([], {
      "POST /api/automations": ({ body }) => {
        const id = (body as Automation).id;
        sent.push(id);
        if (id === "has") return { status: 409, data: { code: "automation_exists", error: "exists" } };
        if (id === "bad") return { status: 400, data: { code: "missing_detail", error: "x" } };
        return { data: {} };
      },
    });
    const user = userEvent.setup();
    renderAs(<AutomationsPage />);
    await user.click(await screen.findByRole("button", { name: "Import to hub" }));
    expect(await screen.findByText(/1 draft\(s\) were not imported/)).toBeInTheDocument();
    expect(sent).toEqual(["has", "bad", "new"]);
    expect(loadAutomations().map((a) => a.id)).toEqual(["bad"]);
    expect(screen.getByRole("button", { name: "Review Bad" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Forget local drafts" }));
    expect(loadAutomations()).toHaveLength(1);
    await user.click(screen.getByRole("button", { name: "Delete the local drafts" }));
    expect(loadAutomations()).toEqual([]);
  });

  it("opens a hub dry run and imports local drafts", async () => {
    window.localStorage.setItem(
      "regulus.automations.v1",
      JSON.stringify([{ version: 1, id: "a1", name: "Nightly", enabled: false, node: "all", trigger: { kind: "schedule.daily", param: "03:00" }, condition: { kind: "always" }, requires: [], actions: [{ kind: "notify", node: "", name: "", detail: "done" }] }]),
    );
    setupHub();
    const user = userEvent.setup();
    renderAs(<AutomationsPage />);
    expect(await screen.findByText(/1 draft\(s\) kept in this browser/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Import to hub" }));
    expect(await screen.findByRole("article", { name: "Nightly" })).toBeInTheDocument();
    expect(loadAutomations()).toEqual([]);

    await user.click(screen.getByRole("button", { name: "Dry run of Nightly" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("It would fire every day at 03:00.")).toBeInTheDocument();
    expect(within(dialog).getByText(/Send the message "done"/)).toBeInTheDocument();
  });

  it("leaves out stored drafts it does not recognise", () => {
    window.localStorage.setItem("regulus.automations.v1", JSON.stringify([{ version: 2, id: "x", name: "future" }, { version: 1, id: "y" }, "junk"]));
    expect(loadAutomations()).toEqual([]);
  });
});

describe("Mesh updates in Settings (#578)", () => {
  it("draws its parts as Settings cards, one under the other, like the other categories", async () => {
    mockHub({
      "GET /api/agents": () => ({ data: [] }),
      "GET /api/updates": () => ({
        data: { current_version: "0.1.0", platform: "linux/amd64", channel: "stable", mode: "manual", checks_enabled: true, release_build: true, update_available: false, latest: null, staged: null },
      }),
      "GET /api/updates/rollout": () => ({ data: { target: "0.1.0", state: "idle", candidates: [], agents: [], started_at: null, finished_at: null } }),
    });
    window.location.hash = "#/settings/updates";
    renderAs(<SettingsPage />);
    expect(await screen.findByRole("heading", { name: "Regulus Mesh on this hub" })).toBeInTheDocument();
    const cards = Array.from(document.querySelectorAll(".settings-content > .settings-card"));
    expect(cards.length).toBeGreaterThanOrEqual(2);
    // No card of the old page style, and every card has the head of the others.
    expect(document.querySelector(".settings-content .panel")).toBeNull();
    for (const card of cards) expect(card.querySelector(".settings-card-head .settings-card-title")).not.toBeNull();
  });
});

describe("Lab in Settings (#598)", () => {
  it("saves the minimum time of the welcome animation in this browser, with bounds, and 0 is off", async () => {
    window.location.hash = "#/settings/lab";
    const user = userEvent.setup();
    renderAs(<SettingsPage />, { ...admin, role: "viewer", permissions: ["servers.read"] });
    expect(screen.getByText(/Subject to change/)).toBeInTheDocument();
    const box = screen.getByLabelText("Welcome animation: minimum time (seconds)");
    expect(box).toHaveValue("0");
    await user.selectOptions(box, "3");
    expect(window.localStorage.getItem("regulus.lab.welcomeMinSeconds")).toBe("3");
    await user.selectOptions(box, "0");
    expect(window.localStorage.getItem("regulus.lab.welcomeMinSeconds")).toBe("0");
    expect(screen.queryByRole("heading", { name: "API reference" })).toBeNull();
  });

  it("shows the API reference inside Lab for users with tokens.create", async () => {
    window.location.hash = "#/settings/lab";
    renderAs(<SettingsPage />, { ...admin, permissions: [...ADMIN_PERMISSIONS, "tokens.create"] });
    expect(await screen.findByRole("heading", { name: "API reference" })).toBeInTheDocument();
  });
});

describe("welcomeMinMs", () => {
  it("clamps what is stored, is 0 when off or when reduced motion is asked", () => {
    expect(clampSeconds(-4)).toBe(0);
    expect(clampSeconds("abc")).toBe(0);
    expect(clampSeconds(99)).toBe(10);
    expect(clampSeconds(2.3)).toBe(2.5);
    window.localStorage.setItem("regulus.lab.welcomeMinSeconds", "2");
    expect(welcomeMinMs()).toBe(2000);
    window.localStorage.setItem("regulus.lab.welcomeMinSeconds", "500");
    expect(welcomeMinMs()).toBe(10000);
    vi.stubGlobal("matchMedia", () => ({ matches: true }));
    try {
      expect(welcomeMinMs()).toBe(0);
    } finally {
      vi.unstubAllGlobals();
    }
  });
});

describe("Account and security in Settings (#638)", () => {
  it("draws its sections as cards with the head of the other categories, and no .panel is left", async () => {
    window.location.hash = "#/settings/account";
    renderAs(<SettingsPage />);
    expect(await screen.findByRole("heading", { name: "Sessions and connected devices" })).toBeInTheDocument();
    const cards = Array.from(document.querySelectorAll(".settings-content > .settings-card"));
    expect(cards.length).toBeGreaterThanOrEqual(3);
    expect(document.querySelector(".settings-content .panel")).toBeNull();
    for (const card of cards) expect(card.querySelector(".settings-card-head .settings-card-title")).not.toBeNull();
  });
});

describe("Metrics and telemetry in Settings (#614)", () => {
  it("sets the default of Load avg and of the telemetry level for every node, and clears the own choice", async () => {
    mockHub();
    window.localStorage.setItem("regulus.node.loadAvg", "on");
    window.location.hash = "#/settings/metrics";
    const user = userEvent.setup();
    renderAs(<SettingsPage />);
    await user.click(await screen.findByRole("switch", { name: "Load avg" }));
    expect(window.localStorage.getItem("regulus.node.loadAvg.default")).toBe("off");
    expect(window.localStorage.getItem("regulus.node.loadAvg")).toBeNull();
    await user.selectOptions(screen.getByRole("combobox", { name: "Telemetry level" }), "urgent");
    expect(window.localStorage.getItem("regulus.node.level.default")).toBe("urgent");
  });

  it("turns remote agents off from Network and core after naming the servers that will be disconnected (#459, #713)", async () => {
    const online = { id: "web", name: "Web", hostname: "web", status: "connected" } as unknown as Agent;
    let listener: Record<string, unknown> = { enabled: true, port: 8443, source: "dashboard", ca_fingerprint: "sha256:f", editable: false };
    let deleted = false;
    mockHub({
      "GET /api/agents": () => ({ data: [online] }),
      "GET /api/agents?all=true": () => ({ data: [online] }),
      "GET /api/agents/listener": () => ({ data: listener }),
      "DELETE /api/agents/listener": () => {
        deleted = true;
        listener = { enabled: false, ca_fingerprint: "sha256:f", editable: true };
        return { data: listener };
      },
    });
    window.location.hash = "#/settings/network";
    const user = userEvent.setup();
    renderAs(<SettingsPage />);
    expect(await screen.findByText("Remote agents are on")).toBeInTheDocument();
    await waitFor(() => expect(FakeSocket.last).toBeDefined());
    act(() => FakeSocket.last.open());
    act(() => FakeSocket.last.send({ type: "snapshot", stale_after_seconds: 30, agents: [online] }));
    expect(screen.getByText("Servers can connect on port 8443.")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Turn off remote agents" }));
    expect(screen.getByText(/These servers will be disconnected: Web\./)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Yes, turn off" }));

    expect(await screen.findByText("Remote agents are off")).toBeInTheDocument();
    expect(deleted).toBe(true);
  });

  it("does not offer to turn off remote agents that the configuration sets", async () => {
    mockHub({
      "GET /api/agents/listener": () => ({ data: { enabled: true, port: 8443, source: "config", ca_fingerprint: "sha256:f", editable: false } }),
    });
    window.location.hash = "#/settings/network";
    renderAs(<SettingsPage />);
    expect(await screen.findByText(/set in the configuration file/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Turn off remote agents" })).not.toBeInTheDocument();
  });
});
