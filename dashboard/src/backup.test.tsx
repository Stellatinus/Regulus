import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { BackupStatus, User } from "./api";
import { BackupSettings, RestoreDialog } from "./BackupPage";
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

const status: BackupStatus = {
  schedule: { enabled: false, time: "03:30", keep: 7 },
  passphrase_set: true,
  postgres: false,
  files: [{ name: "regulus-backup-pre-update-20260101T000000Z.rgb", kind: "pre-update", size: 2048, created_at: "2026-01-01T00:00:00Z" }],
  restore_pending: false,
};

// mockHub answers GET /api/backup/schedule with status, and POST /api/backup with a file, or with the given refusal.
function mockHub(refusal?: { status: number; data: unknown }) {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      if (path !== "/api/backup/schedule") calls.push({ path, body: init?.body ? JSON.parse(String(init.body)) : undefined });
      if (path === "/api/backup/schedule" && (!init?.method || init.method === "GET")) {
        return Promise.resolve({ ok: true, status: 200, headers: new Headers({ "Content-Type": "application/json" }), json: () => Promise.resolve(status) });
      }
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

describe("Settings → Backup: kept backups and the restore (#651)", () => {
  it("lists the kept backups and checks a new passphrase before saving the schedule", async () => {
    const calls = mockHub();
    renderBackup();
    expect(await screen.findByText("Before an update")).toBeInTheDocument();
    const user = userEvent.setup();
    await user.click(screen.getByRole("switch", { name: "Scheduled backups" }));
    await user.type(screen.getByLabelText(/^New passphrase/), "short");
    await user.type(screen.getByLabelText("Repeat the passphrase of the hub's backups"), "short");
    await user.click(screen.getByRole("button", { name: "Save the schedule" }));
    expect(screen.getByRole("alert")).toHaveTextContent("at least 12 characters");
    expect(calls).toEqual([]);
  });

  it("asks for the typed word before a restore, then says the hub restarts", async () => {
    const restored: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn((path: string, init?: RequestInit) => {
        restored.push(path + " " + String(init?.body));
        return Promise.resolve({
          ok: true,
          status: 202,
          headers: new Headers({ "Content-Type": "application/json" }),
          json: () => Promise.resolve({ state: "restarting", backup_created_at: "2026-01-01T00:00:00Z", backup_version: "1.0.0" }),
        });
      }),
    );
    const wait = vi.fn(() => Promise.resolve());
    render(
      <SessionContext.Provider value={{ user: admin, signOut: () => Promise.resolve(), expired: vi.fn() }}>
        <RestoreDialog file={status.files[0]} onClose={vi.fn()} wait={wait} />
      </SessionContext.Provider>,
    );
    const user = userEvent.setup();
    const go = screen.getByRole("button", { name: "Restore and restart the hub" });
    expect(go).toBeDisabled();
    await user.type(screen.getByLabelText("Type restore to confirm"), "restore");
    expect(go).toBeEnabled();
    await user.click(go);
    expect(await screen.findByText(/The hub is restarting/)).toBeInTheDocument();
    expect(restored).toEqual([`/api/backups/${status.files[0].name}/restore {"passphrase":""}`]);
    expect(wait).toHaveBeenCalledOnce();
  });

  it("does not offer Restore without backup.restore", async () => {
    mockHub();
    const creator: User = { ...admin, permissions: ADMIN_PERMISSIONS.filter((p) => p !== "backup.restore") };
    renderBackup(creator);
    expect(await screen.findByRole("button", { name: /^Download regulus-backup-pre-update/ })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Restore regulus-backup/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Restore from a file" })).not.toBeInTheDocument();
  });

  it("uploads an .rgb file and asks for confirmation before restoring (#937)", async () => {
    let called = "";
    let sentForm: FormData | null = null;
    vi.stubGlobal(
      "fetch",
      vi.fn((path: string, init?: RequestInit) => {
        called = path;
        sentForm = init?.body instanceof FormData ? init.body : null;
        return Promise.resolve({
          ok: true,
          status: 202,
          headers: new Headers({ "Content-Type": "application/json" }),
          json: () => Promise.resolve({ state: "restarting", backup_created_at: "2026-01-01T00:00:00Z", backup_version: "1.0.0" }),
        });
      }),
    );
    const wait = vi.fn(() => Promise.resolve());
    render(
      <SessionContext.Provider value={{ user: admin, signOut: () => Promise.resolve(), expired: vi.fn() }}>
        <RestoreDialog file={null} onClose={vi.fn()} wait={wait} />
      </SessionContext.Provider>,
    );
    const user = userEvent.setup();
    const go = screen.getByRole("button", { name: "Restore and restart the hub" });
    expect(go).toBeDisabled();

    await user.type(screen.getByLabelText("Type restore to confirm"), "restore");
    // Still disabled until a file is chosen.
    expect(go).toBeDisabled();

    const rgb = new File(["backup-bytes"], "offsite.rgb", { type: "application/octet-stream" });
    await user.upload(screen.getByLabelText("Backup file (.rgb)"), rgb);
    await user.type(screen.getByLabelText("Passphrase of this file"), "secret-passphrase");
    expect(go).toBeEnabled();

    await user.click(go);
    expect(await screen.findByText(/The hub is restarting/)).toBeInTheDocument();
    expect(called).toBe("/api/backups/restore");
    expect(sentForm).not.toBeNull();
    expect(sentForm!.get("passphrase")).toBe("secret-passphrase");
    expect((sentForm!.get("file") as File).name).toBe("offsite.rgb");
    expect(wait).toHaveBeenCalledOnce();
  });
});
