import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { User } from "./api";
import { LiveProvider } from "./LiveProvider";
import { SettingsPage } from "./SettingsPage";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS } from "./test-users";

// Settings as design V4 draws it (#863): what works, and what is drawn and
// marked as not developed.
const now = new Date().toISOString();
const admin: User = { username: "ana", role: "admin", permissions: [...ADMIN_PERMISSIONS, "tokens.create"], created_at: now, disabled: false, two_factor: false };

function mockHub(extra: Record<string, unknown> = {}) {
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
        ...extra,
      };
      const data = answers[`${init?.method ?? "GET"} ${path}`];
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
        <SettingsPage />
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
  it("draws the profile head from the account, with the photo and the personal fields marked as not developed", async () => {
    renderAt("#/settings/account");
    const hero = await screen.findByRole("heading", { name: "ana" });
    expect(hero.closest(".profile-hero")).toHaveTextContent("@ana");
    expect(hero.closest(".profile-hero")).toHaveTextContent("admin");
    expect(screen.getByRole("button", { name: "Change photo" })).toBeDisabled();
    expect(screen.getByLabelText("First name")).toBeDisabled();
    expect(screen.getByLabelText("Email address")).toBeDisabled();
    expect(screen.getByLabelText("Username")).toHaveValue("ana");
    expect(screen.getByRole("button", { name: "Save profile" })).toBeDisabled();
    expect(screen.getAllByText("Not developed yet").length).toBeGreaterThan(0);
  });

  it("flags the API tokens as to redesign, because design V4 has no screen for them", async () => {
    renderAt("#/settings/account");
    const tokens = await screen.findByRole("heading", { name: /API tokens/i });
    expect(within(tokens.closest("section")!).getByText("To redesign")).toBeInTheDocument();
  });

  it("flags a category that V4 does not have", () => {
    renderAt("#/settings/backup");
    expect(screen.getAllByText("To redesign").length).toBeGreaterThan(0);
  });

  it("has a Time zone tab that says it is not developed", () => {
    renderAt("#/settings/timezone");
    expect(screen.getByText(/This whole part is not developed yet/)).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: "Time zone of your account" })).toBeDisabled();
  });

  it("draws the three themes disabled with the reason, and keeps the working mode and language", async () => {
    renderAt("#/settings/appearance");
    const regulus = screen.getByRole("button", { name: /Regulus Dark/ });
    expect(regulus).toBeDisabled();
    expect(regulus.closest("[title]")).toHaveAttribute("title", expect.stringContaining("not developed yet"));
    expect(screen.getByRole("button", { name: /Obsidian OLED/ })).toBeDisabled();
    expect(screen.getByRole("button", { name: /Slate/ })).toBeDisabled();
    const density = screen.getByRole("combobox", { name: "Layout density" });
    expect(density).toBeDisabled();
    expect(density).toHaveValue("standard");
    await userEvent.setup().click(screen.getByRole("button", { name: "Dark" }));
    expect(screen.getByRole("button", { name: "Dark" })).toHaveAttribute("aria-pressed", "true");
  });

  it("shows three cards in Mesh updates: Regulus, apt packages and the system", async () => {
    renderAt("#/settings/updates");
    expect(await screen.findByRole("heading", { name: "Automatic updates of Regulus and channel" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Automatic updates of apt packages" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Automatic updates of the system (Ubuntu)" })).toBeInTheDocument();
    // The interval of the hub's check is fixed today; Check now works.
    expect(screen.getByRole("combobox", { name: "How often to look for updates" })).toBeDisabled();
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

  it("has a Check now in Database that asks the hub whether the database answers", async () => {
    const user = userEvent.setup();
    mockHub({ "GET /api/database": { ok: true } });
    renderAt("#/settings/database");
    await user.click(await screen.findByRole("button", { name: "Check now" }));
    expect(await screen.findByText("The database answers. The hub checks it every 15 seconds.")).toBeInTheDocument();
  });

  it("says when the database does not answer", async () => {
    const user = userEvent.setup();
    mockHub({ "GET /api/database": { ok: false } });
    renderAt("#/settings/database");
    await user.click(await screen.findByRole("button", { name: "Check now" }));
    expect(await screen.findByText(/The database does not answer/)).toBeInTheDocument();
  });
});
