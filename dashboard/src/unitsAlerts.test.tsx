import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Alert, User } from "./api";
import { LanguageProvider } from "./i18n";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS } from "./test-users";
import { UnitsAlerts } from "./updates/UnitsAlerts";

// The units an update left behind, as the hub keeps them (#691): the same
// alert and command at every load, dismissed by one administrator, or closed
// by the hub.

const now = "2026-12-01T10:00:00Z";
const admin: User = { username: "admin", role: "admin", permissions: ADMIN_PERMISSIONS, created_at: now, disabled: false, two_factor: false };
const viewer: User = { ...admin, username: "v", role: "viewer", permissions: ["servers.read", "alerts.read"] };

const command = "sh install.sh --version 1.0.0";
const alert = (extra: Partial<Alert> = {}): Alert => ({
  id: 7,
  condition: "units_behind",
  subject: "hub:units",
  subject_name: "hub",
  state: "open",
  severity: "warning",
  args: { units: "regulus.service", command },
  opened_at: now,
  resolved_at: null,
  ...extra,
});

function stub(list: () => Alert[]) {
  const calls: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input);
      calls.push(`${init?.method ?? "GET"} ${path}`);
      const data = init?.method === "POST" ? list()[0] : list();
      return new Response(JSON.stringify(data), { status: 200, headers: { "Content-Type": "application/json" } });
    }),
  );
  return calls;
}

const show = (user: User = admin, subject?: string) =>
  render(
    <LanguageProvider>
      <SessionContext.Provider value={{ user, expired: () => undefined, signOut: async () => undefined }}>
        <UnitsAlerts subject={subject} />
      </SessionContext.Provider>
    </LanguageProvider>,
  );

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("UnitsAlerts", () => {
  it("shows the same units and command again after a reload", async () => {
    stub(() => [alert()]);
    const first = show();
    expect(await screen.findByText(command)).toBeTruthy();
    first.unmount();
    show();
    expect(await screen.findByText(command)).toBeTruthy();
    expect(screen.getByText(/regulus\.service/)).toBeTruthy();
  });

  it("dismisses on the hub and keeps the text among the closed notices", async () => {
    let dismissed = false;
    const calls = stub(() => [alert(dismissed ? { dismissed_at: now } : {})]);
    show();
    const button = await screen.findByRole("button", { name: /Dismiss/ });
    dismissed = true;
    await userEvent.click(button);
    expect(calls).toContain("POST /api/alerts/7/dismiss");
    await waitFor(() => expect(screen.queryByRole("button", { name: /Dismiss/ })).toBeNull());
    const closed = screen.getByRole("group");
    expect(within(closed).getByText(/You dismissed it/)).toBeTruthy();
    expect(within(closed).getByText(command)).toBeTruthy();
  });

  it("says when the hub closed it because the units match", async () => {
    stub(() => [alert({ state: "resolved", resolve_reason: "recovered", resolved_at: now })]);
    show();
    expect(await screen.findByText(/the units match again/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Dismiss/ })).toBeNull();
  });

  it("shows only the machine asked for", async () => {
    stub(() => [alert(), alert({ id: 8, subject: "agent:web1:units", subject_name: "web1", args: { units: "regulus-agent.service", command: "other" } })]);
    show(admin, "agent:web1:units");
    expect(await screen.findByText("other")).toBeTruthy();
    expect(screen.queryByText(command)).toBeNull();
  });

  it("asks nothing and shows nothing without core.update", async () => {
    const calls = stub(() => [alert()]);
    const { container } = show(viewer);
    expect(container.textContent).toBe("");
    expect(calls).toEqual([]);
  });
});
