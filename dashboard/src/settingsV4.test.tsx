import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { User } from "./api";
import { LiveProvider } from "./live";
import { SettingsPage } from "./SettingsPage";
import { SessionContext } from "./session";
import { ThemeProvider } from "./theme";
import { ADMIN_PERMISSIONS } from "./test-users";

// Settings as design V4 draws it (#863): what works, and what is drawn and
// marked as not developed.
const now = new Date().toISOString();
const admin: User = { username: "ana", role: "admin", permissions: [...ADMIN_PERMISSIONS, "tokens.create"], created_at: now, disabled: false, two_factor: false };

function mockHub(extra: Record<string, unknown | ((init?: RequestInit) => unknown)> = {}) {
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      const answers: Record<string, unknown> = {
        "GET /api/agents?all=true": [],
        "GET /api/account/two-factor": { enabled: false, mandatory: false, policy: "off", recovery_codes_left: 0 },
        "GET /api/account/sessions": [],
        "GET /api/updates": {
          current_version: "1.0.0",
          release_build: true,
          checks_enabled: true,
          mode: "download",
          channel: "stable",
          platform: "linux/amd64",
          checked_at: null,
          checking: false,
          latest: null,
          update_available: false,
          staged: null,
          apply_enabled: true,
          apply_available: true,
        },
        "GET /api/updates/rollout": { target: "1.0.0", state: "idle", candidates: [], agents: [], started_at: null, finished_at: null },
        "GET /api/updates/apt": { servers: [], run: null },
        "GET /api/tokens": [],
        "GET /api/account/profile": { first_name: "", last_name: "", email: "", has_picture: false },
        ...extra,
      };
      const entry = answers[`${init?.method ?? "GET"} ${path}`];
      const data = typeof entry === "function" ? (entry as (i?: RequestInit) => unknown)(init) : entry;
      const status = data === undefined ? 404 : 200;
      return Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data ?? { error: "not found" }) });
    }),
  );
}

function renderAt(hash: string) {
  window.location.hash = hash;
  return render(
    <SessionContext.Provider value={{ user: admin, signOut: () => Promise.resolve(), expired: vi.fn() }}>
      <LiveProvider>
        <ThemeProvider>
          <SettingsPage />
        </ThemeProvider>
      </LiveProvider>
    </SessionContext.Provider>,
  );
}

beforeEach(() => {
  window.localStorage.clear();
  mockHub();
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  window.location.hash = "";
});

describe("Settings of design V4", () => {
  // #864: the profile is real.
  it("draws the profile head and saves the first name, last name and email", async () => {
    let saved: unknown = null;
    mockHub({
      "GET /api/account/profile": { first_name: "Ada", last_name: "", email: "", has_picture: false },
      "PATCH /api/account/profile": (init?: RequestInit) => {
        saved = JSON.parse(String(init?.body));
        return { ...(saved as object), has_picture: false };
      },
    });
    renderAt("#/settings/account");
    const hero = await screen.findByRole("heading", { name: "Ada" });
    expect(hero.closest(".profile-hero")).toHaveTextContent("@ana");
    expect(hero.closest(".profile-hero")).toHaveTextContent("admin");
    expect(screen.getByRole("button", { name: "Change photo" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Remove photo" })).not.toBeInTheDocument();
    const user = userEvent.setup();
    expect(screen.getByLabelText("First name")).toHaveValue("Ada");
    expect(screen.getByLabelText("Username")).toHaveValue("ana");
    expect(screen.getByLabelText("Username")).toHaveAttribute("readonly");
    await user.type(screen.getByLabelText("Last name"), "Lovelace");
    await user.type(screen.getByLabelText("Email address"), "ada@example.org");
    await user.click(screen.getByRole("button", { name: "Save profile" }));
    expect(await screen.findByText("Profile saved.")).toBeInTheDocument();
    expect(saved).toEqual({ first_name: "Ada", last_name: "Lovelace", email: "ada@example.org" });
    expect(screen.getByRole("heading", { name: "Ada Lovelace" })).toBeInTheDocument();
  });

  it("shows what the hub refuses in the language of the page", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn((path: string, init?: RequestInit) => {
        const bad = init?.method === "PATCH";
        const body = bad ? { error: "x", code: "profile_email_invalid" } : path === "/api/account/profile" ? { first_name: "", last_name: "", email: "", has_picture: false } : [];
        return Promise.resolve({ ok: !bad, status: bad ? 400 : 200, headers: new Headers(), json: () => Promise.resolve(body) });
      }),
    );
    renderAt("#/settings/account");
    const user = userEvent.setup();
    await user.type(await screen.findByLabelText("Email address"), "ada@localhost");
    await user.click(screen.getByRole("button", { name: "Save profile" }));
    expect(await screen.findByText("This is not an email address.")).toBeInTheDocument();
  });

  // #864: a new email address needs a recent proof of the password (step-up).
  // The card asks for it in a window of its own that stays open, like every
  // other confirmation of the dashboard.
  it("asks for the password in a window that stays open, and saves once it is confirmed", async () => {
    const calls: string[] = [];
    let proved = false;
    vi.stubGlobal(
      "fetch",
      vi.fn((path: string, init?: RequestInit) => {
        const method = init?.method ?? "GET";
        calls.push(`${method} ${path}`);
        const answer = (status: number, body: unknown) =>
          Promise.resolve({ ok: status < 400, status, headers: new Headers(), json: () => Promise.resolve(body) });
        if (path === "/api/account/reauth") {
          proved = true;
          return answer(200, { reauth_until: "" });
        }
        if (path === "/api/account/profile" && method === "PATCH")
          return proved
            ? answer(200, { first_name: "", last_name: "", email: "ada@example.org", has_picture: false })
            : answer(403, { error: "confirm your password to do this", code: "reauth_required" });
        if (path === "/api/account/profile")
          return answer(200, { first_name: "", last_name: "", email: "", has_picture: false });
        return answer(200, []);
      }),
    );
    renderAt("#/settings/account");
    const user = userEvent.setup();
    await user.type(await screen.findByLabelText("Email address"), "ada@example.org");
    expect(screen.getByText(/A new email address needs your password/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Save profile" }));
    // The window opens and waits: nothing is saved and no password is asked
    // in the background.
    const dialog = await screen.findByRole("dialog", { name: "Confirm it is you" });
    expect(calls).not.toContain("POST /api/account/reauth");
    await new Promise((r) => setTimeout(r, 100));
    expect(screen.getByRole("dialog", { name: "Confirm it is you" })).toBeInTheDocument();
    // Cancel closes it and says the address is not saved.
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(await screen.findByText(/The email address is not saved/)).toBeInTheDocument();
    expect(screen.queryByRole("dialog")).toBeNull();
    // Save again, confirm the password, and the change goes through.
    await user.click(screen.getByRole("button", { name: "Save profile" }));
    const again = await screen.findByRole("dialog", { name: "Confirm it is you" });
    await user.type(within(again).getByLabelText("Password"), "a long password");
    await user.click(within(again).getByRole("button", { name: "Confirm" }));
    expect(await screen.findByText("Profile saved.")).toBeInTheDocument();
    expect(calls).toContain("POST /api/account/reauth");
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("changes and removes the picture, and refuses a file that is too large before sending it", async () => {
    const sent: unknown[] = [];
    let has = false;
    mockHub({
      "GET /api/account/profile": () => ({ first_name: "", last_name: "", email: "", has_picture: has, picture_version: 1 }),
      "PUT /api/account/picture": (init?: RequestInit) => {
        sent.push(JSON.parse(String(init?.body)));
        has = true;
        return { first_name: "", last_name: "", email: "", has_picture: true, picture_version: 2 };
      },
      "DELETE /api/account/picture": () => {
        has = false;
        return {};
      },
    });
    const { container } = renderAt("#/settings/account");
    const user = userEvent.setup();
    const input = await waitFor(() => {
      const el = container.querySelector('input[type="file"]');
      expect(el).not.toBeNull();
      return el as HTMLInputElement;
    });
    // Too large: nothing is sent.
    await user.upload(input, new File([new Uint8Array(300 * 1024)], "big.png", { type: "image/png" }));
    expect(await screen.findByText(/at most 256 KiB/)).toBeInTheDocument();
    expect(sent).toEqual([]);
    // A file within the limit goes as base64 inside JSON.
    await user.upload(input, new File([new Uint8Array([1, 2, 3])], "me.png", { type: "image/png" }));
    expect(await screen.findByText("Profile picture changed.")).toBeInTheDocument();
    expect(sent).toEqual([{ data: "AQID" }]);
    const img = container.querySelector(".avatar-xl img");
    expect(img).toHaveAttribute("src", "/api/account/picture?v=2");
    await user.click(screen.getByRole("button", { name: "Remove photo" }));
    expect(await screen.findByText("Profile picture removed.")).toBeInTheDocument();
    expect(container.querySelector(".avatar-xl img")).toBeNull();
  });

  it("does not flag the API tokens as to redesign any more (#776)", async () => {
    renderAt("#/settings/account");
    const tokens = await screen.findByRole("heading", { name: /API tokens/i });
    expect(within(tokens.closest("section")!).queryByText("To redesign")).not.toBeInTheDocument();
  });

  it("flags a category that V4 does not have", () => {
    renderAt("#/settings/backup");
    expect(screen.getAllByText("To redesign").length).toBeGreaterThan(0);
  });

  it("has a Time zone tab with the zone choice and quiet hours locked", () => {
    renderAt("#/settings/timezone");
    expect(screen.getByRole("combobox", { name: "Time zone of your account" })).toBeInTheDocument();
    expect(screen.getByLabelText("Quiet hours start")).toBeDisabled();
    expect(screen.getByLabelText("Quiet hours end")).toBeDisabled();
    expect(screen.getByText(/Quiet hours are not developed yet/)).toBeInTheDocument();
  });

  // #865: the saved zone is shown, and only the zone is sent.
  it("saves the time zone of the account", async () => {
    const sent: unknown[] = [];
    const profile = { first_name: "", last_name: "", email: "", timezone: "Europe/Rome", quiet_start: "", quiet_end: "", has_picture: false };
    mockHub({
      "GET /api/account/profile": profile,
      "PATCH /api/account/profile": (init?: RequestInit) => {
        const body = JSON.parse(String(init?.body)) as { timezone: string };
        sent.push(body);
        return { ...profile, ...body };
      },
    });
    renderAt("#/settings/timezone");
    const zone = screen.getByRole("combobox", { name: "Time zone of your account" });
    await waitFor(() => expect(zone).toHaveValue("Europe/Rome"));
    await userEvent.selectOptions(zone, "Asia/Tokyo");
    await userEvent.click(screen.getByRole("button", { name: "Save time zone" }));
    await waitFor(() => expect(sent).toEqual([{ timezone: "Asia/Tokyo" }]));
  });

  it("does not offer to save when the saved zone could not be read", async () => {
    mockHub({ "GET /api/account/profile": undefined });
    renderAt("#/settings/timezone");
    expect(await screen.findByText(/not found/i)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save time zone" })).toBeDisabled();
  });

  // #866: the three dark themes and the density work, and are kept in this browser.
  it("applies the theme and the density, keeps them, and makes the mode dark for a dark style", async () => {
    window.localStorage.clear();
    const user = userEvent.setup();
    renderAt("#/settings/appearance");
    const root = document.documentElement;
    expect(screen.getByRole("button", { name: /Regulus Dark/ })).toBeEnabled();
    expect(screen.getByRole("button", { name: /Regulus Dark/ })).toHaveAttribute("aria-pressed", "true");
    // Light mode, then a dark style: the mode becomes dark and the style applies.
    await user.click(screen.getByRole("button", { name: "Light" }));
    expect(root.getAttribute("data-theme")).toBe("light");
    await user.click(screen.getByRole("button", { name: /Obsidian OLED/ }));
    expect(screen.getByRole("button", { name: /Obsidian OLED/ })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: "Dark" })).toHaveAttribute("aria-pressed", "true");
    expect(root.getAttribute("data-theme")).toBe("dark");
    expect(root.getAttribute("data-style")).toBe("obsidian");
    expect(window.localStorage.getItem("regulus.style")).toBe("obsidian");
    await user.click(screen.getByRole("button", { name: /Slate/ }));
    expect(root.getAttribute("data-style")).toBe("slate");
    await user.click(screen.getByRole("button", { name: /Regulus Dark/ }));
    expect(root.hasAttribute("data-style")).toBe(false);
    // The density is a token: compact and relaxed set it, standard leaves it out.
    const density = screen.getByRole("combobox", { name: "Layout density" });
    expect(density).toHaveValue("standard");
    await user.selectOptions(density, "compact");
    expect(root.getAttribute("data-density")).toBe("compact");
    expect(window.localStorage.getItem("regulus.density")).toBe("compact");
    await user.selectOptions(density, "standard");
    expect(root.hasAttribute("data-density")).toBe(false);
    window.localStorage.clear();
  });

  it("shows three cards in Mesh updates: Regulus, apt packages and the system", async () => {
    renderAt("#/settings/updates");
    expect(await screen.findByRole("heading", { name: "Automatic updates of Regulus and channel" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Automatic updates of apt packages" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Automatic updates of the system (Ubuntu)" })).toBeInTheDocument();
    // The interval of the hub's check is written as hours and minutes (#686); Check now works.
    expect(screen.getByRole("spinbutton", { name: "hours" })).toBeEnabled();
    expect(screen.getByRole("spinbutton", { name: "minutes" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Check now" })).toBeEnabled();
    // The two new cards are drawn and disabled, and have no channel.
    expect(screen.getByRole("switch", { name: "Apply apt updates automatically" })).toBeDisabled();
    expect(screen.getByRole("switch", { name: "Apply system updates automatically" })).toBeDisabled();
    expect(screen.getAllByRole("button", { name: /^Stable/ })).toHaveLength(1);
  });

  it("puts the installation check in Regulus system", async () => {
    renderAt("#/settings/install");
    expect(await screen.findByRole("heading", { name: "Installation check" })).toBeInTheDocument();
    expect(await screen.findByText("Everything this version needs is installed.")).toBeInTheDocument();
  });

  it("has a Check now in the installation check that reads the hub again", async () => {
    const user = userEvent.setup();
    renderAt("#/settings/install");
    await screen.findByText("Everything this version needs is installed.");
    const before = vi.mocked(fetch).mock.calls.filter(([p]) => p === "/api/updates").length;
    await user.click(screen.getByRole("button", { name: "Check now" }));
    expect(await screen.findByText(/^Checked at /)).toBeInTheDocument();
    expect(vi.mocked(fetch).mock.calls.filter(([p]) => p === "/api/updates").length).toBeGreaterThan(before);
  });

  it("has a Check now in Database that runs the checks of regulus db check and lists them", async () => {
    const user = userEvent.setup();
    mockHub({
      "POST /api/database/check": {
        engine: "postgres",
        ok: true,
        checked_at: "2026-12-09T10:00:00Z",
        checks: [
          { id: "engine", status: "ok", value: "PostgreSQL" },
          { id: "reachable", status: "ok" },
          { id: "version", status: "ok", value: "16.2", args: { min: "14" } },
          { id: "privileges", status: "ok" },
          { id: "migrations", status: "ok", value: "20", args: { applied: "20", known: "20" } },
          { id: "tls", status: "ok", value: "verify-full", args: { encrypted: "true" } },
        ],
      },
    });
    renderAt("#/settings/database");
    await user.click(await screen.findByRole("button", { name: "Check now" }));
    expect(await screen.findByText("Every check passed.")).toBeInTheDocument();
    const list = within(screen.getByRole("group", { name: "Results of the database check" }));
    for (const name of ["Engine", "Reachable", "Version supported", "Privileges", "Migrations", "TLS mode"]) {
      expect(list.getByText(name)).toBeInTheDocument();
    }
    expect(list.getByText(/Version 16\.2 \(PostgreSQL 14 or newer is needed\)/)).toBeInTheDocument();
    expect(list.getByText(/Level 20 of 20/)).toBeInTheDocument();
    expect(list.getByText(/sslmode verify-full; the connection is encrypted/)).toBeInTheDocument();
    // It asks the hub for a fresh check, with an empty JSON body.
    const call = vi.mocked(fetch).mock.calls.find(([p]) => p === "/api/database/check");
    expect(call?.[1]?.method).toBe("POST");
    expect(call?.[1]?.body).toBe("{}");
  });

  it("says what is wrong from the code, and skips what could not run", async () => {
    const user = userEvent.setup();
    mockHub({
      "POST /api/database/check": {
        engine: "postgres",
        ok: false,
        checked_at: "2026-12-09T10:00:00Z",
        checks: [
          { id: "engine", status: "ok", value: "PostgreSQL" },
          { id: "reachable", status: "failed", code: "auth_failed" },
          { id: "version", status: "skipped" },
          { id: "privileges", status: "skipped" },
          { id: "migrations", status: "skipped" },
          { id: "tls", status: "skipped", value: "prefer" },
        ],
      },
    });
    renderAt("#/settings/database");
    await user.click(await screen.findByRole("button", { name: "Check now" }));
    expect(await screen.findByText(/A check failed\./)).toBeInTheDocument();
    expect(screen.getByText("Authentication failed: wrong password for this user.")).toBeInTheDocument();
    expect(screen.getAllByText("Not checked")).toHaveLength(4);
  });

  it("lists the checks in Italian", async () => {
    window.localStorage.setItem("regulus.language", "it");
    const user = userEvent.setup();
    mockHub({
      "POST /api/database/check": {
        engine: "sqlite",
        ok: true,
        checked_at: "2026-12-09T10:00:00Z",
        checks: [
          { id: "engine", status: "ok", value: "SQLite" },
          { id: "reachable", status: "ok" },
          { id: "version", status: "ok", value: "3.46.0" },
          { id: "privileges", status: "not_applicable" },
          { id: "migrations", status: "ok", value: "20", args: { applied: "20", known: "20" } },
          { id: "tls", status: "not_applicable" },
        ],
      },
    });
    renderAt("#/settings/database");
    await user.click(await screen.findByRole("button", { name: "Controlla ora" }));
    expect(await screen.findByText("Tutti i controlli sono riusciti.")).toBeInTheDocument();
    expect(screen.getByText("Il file del database si legge.")).toBeInTheDocument();
    expect(screen.getAllByText("Non applicabile")).toHaveLength(2);
  });

  it("says so when the hub does not answer", async () => {
    const user = userEvent.setup();
    vi.stubGlobal("fetch", vi.fn(() => Promise.reject(new TypeError("network"))));
    renderAt("#/settings/database");
    await user.click(await screen.findByRole("button", { name: "Check now" }));
    expect(await screen.findByText(/No answer from the hub to POST \/api\/database\/check/)).toBeInTheDocument();
  });
});
