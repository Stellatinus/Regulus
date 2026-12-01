import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { User } from "./api";
import { BackupSettings } from "./BackupPage";
import { SettingsPage } from "./SettingsPage";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS, VIEWER_PERMISSIONS } from "./test-users";

const now = new Date().toISOString();
const admin: User = { username: "ana", role: "admin", permissions: ADMIN_PERMISSIONS, created_at: now, disabled: false, two_factor: false };
const viewer: User = { username: "vic", role: "viewer", permissions: VIEWER_PERMISSIONS, created_at: now, disabled: false, two_factor: false };

interface Call {
  path: string;
  body: unknown;
}

// mockHub answers POST /api/backup with a file, or with the given refusal.
function mockHub(refusal?: { status: number; data: unknown }) {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      calls.push({ path, body: init?.body ? JSON.parse(String(init.body)) : undefined });
      if (path === "/api/backup" && !refusal) {
        return Promise.resolve({
          ok: true,
          status: 200,
          headers: new Headers({ "Content-Disposition": 'attachment; filename="regulus-backup-20260101T000000Z.rgb"', "Content-Type": "application/octet-stream" }),
          blob: () => Promise.resolve(new Blob(["encrypted"])),
        });
      }
      const r = refusal ?? { status: 404, data: { error: "not found" } };
      return Promise.resolve({ ok: false, status: r.status, headers: new Headers(), json: () => Promise.resolve(r.data) });
    }),
  );
  return calls;
}

const renderBackup = (user: User = admin) =>
  render(
    <SessionContext.Provider value={{ user, signOut: () => Promise.resolve(), expired: vi.fn() }}>
      <BackupSettings />
    </SessionContext.Provider>,
  );

let created: Blob[] = [];
beforeEach(() => {
  window.localStorage.clear();
  created = [];
  URL.createObjectURL = vi.fn((b: Blob) => {
    created.push(b);
    return "blob:backup";
  });
  URL.revokeObjectURL = vi.fn();
});
afterEach(() => vi.unstubAllGlobals());

describe("Settings → Backup (#418)", () => {
  it("downloads the file the hub makes, under the name it suggests, and clears the passphrase", async () => {
    const calls = mockHub();
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
    renderBackup();
    const user = userEvent.setup();
    await user.type(screen.getByLabelText("Passphrase"), "a long enough passphrase");
    await user.type(screen.getByLabelText("Repeat the passphrase"), "a long enough passphrase");
    await user.click(screen.getByRole("button", { name: "Download the backup" }));
    expect(await screen.findByRole("status")).toHaveTextContent("regulus-backup-20260101T000000Z.rgb");
    expect(calls).toEqual([{ path: "/api/backup", body: { passphrase: "a long enough passphrase" } }]);
    expect(click).toHaveBeenCalledOnce();
    expect(created).toHaveLength(1);
    expect(screen.getByLabelText("Passphrase")).toHaveValue("");
    click.mockRestore();
  });

  it("does not ask the hub for a short passphrase or two that differ", async () => {
    const calls = mockHub();
    renderBackup();
    const user = userEvent.setup();
    await user.type(screen.getByLabelText("Passphrase"), "short");
    await user.type(screen.getByLabelText("Repeat the passphrase"), "short");
    await user.click(screen.getByRole("button", { name: "Download the backup" }));
    expect(screen.getByRole("alert")).toHaveTextContent("at least 12 characters");
    await user.clear(screen.getByLabelText("Passphrase"));
    await user.clear(screen.getByLabelText("Repeat the passphrase"));
    await user.type(screen.getByLabelText("Passphrase"), "a long enough passphrase");
    await user.type(screen.getByLabelText("Repeat the passphrase"), "a long enough passphrasX");
    await user.click(screen.getByRole("button", { name: "Download the backup" }));
    expect(screen.getByRole("alert")).toHaveTextContent("not the same");
    expect(calls).toEqual([]);
  });

  it("shows the hub's refusal in the page's language and keeps the passphrase", async () => {
    window.localStorage.setItem("regulus.language", "it");
    mockHub({ status: 409, data: { error: "a backup is being made", code: "backup_busy" } });
    renderBackup();
    const user = userEvent.setup();
    await user.type(screen.getByLabelText("Passphrase"), "una passphrase abbastanza lunga");
    await user.type(screen.getByLabelText("Ripeti la passphrase"), "una passphrase abbastanza lunga");
    await user.click(screen.getByRole("button", { name: "Scarica il backup" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Un backup è in corso");
    expect(screen.getByLabelText("Passphrase")).toHaveValue("una passphrase abbastanza lunga");
    await waitFor(() => expect(screen.getByRole("button", { name: "Scarica il backup" })).toBeEnabled());
  });

  it("is a category of Settings only for those who may make a backup", () => {
    mockHub();
    const { unmount } = render(
      <SessionContext.Provider value={{ user: admin, signOut: () => Promise.resolve(), expired: vi.fn() }}>
        <SettingsPage category="backup" />
      </SessionContext.Provider>,
    );
    expect(screen.getByRole("link", { name: /Backup/ })).toBeInTheDocument();
    expect(screen.getByText("Hub backup")).toBeInTheDocument();
    unmount();
    render(
      <SessionContext.Provider value={{ user: viewer, signOut: () => Promise.resolve(), expired: vi.fn() }}>
        <SettingsPage category="backup" />
      </SessionContext.Provider>,
    );
    expect(screen.queryByRole("link", { name: /Backup/ })).not.toBeInTheDocument();
    expect(screen.queryByText("Hub backup")).not.toBeInTheDocument();
  });
});
