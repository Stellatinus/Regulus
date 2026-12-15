import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { AuditEntry, Profile, RoleInfo, User } from "./api";
import { AccountMenu } from "./chrome/AccountMenu";
import { SessionContext } from "./session";
import { UsersPage } from "./users";
import { ADMIN_PERMISSIONS, CATALOGUE, VIEWER_PERMISSIONS } from "./test-users";

// The name and the picture of an account in the account menu, in Admin,
// Accounts, and the dialog that edits another account's profile (#900).

const now = new Date().toISOString();
const admin: User = { username: "admin", role: "admin", permissions: ADMIN_PERMISSIONS, created_at: now, disabled: false, two_factor: false };
const eve: User = { username: "eve", role: "viewer", permissions: VIEWER_PERMISSIONS, created_at: now, disabled: false, two_factor: false };
const roles: RoleInfo[] = [{ name: "admin", description: "", builtin: true, permissions: ADMIN_PERMISSIONS, users: 1 }];

interface Call {
  method: string;
  path: string;
  body: unknown;
}

let profiles: Record<string, Profile>;
let refuse: { status: number; error: string; code?: string } | null;
let calls: Call[];

const answer = (status: number, data: unknown) =>
  Promise.resolve({ ok: status < 400, status, headers: new Headers({ "Content-Type": "application/json" }), json: () => Promise.resolve(data) });

beforeEach(() => {
  calls = [];
  refuse = null;
  profiles = {
    admin: { first_name: "Ada", last_name: "Admin", email: "ada@example.com", has_picture: true, picture_version: 3 },
    eve: { first_name: "Eve", last_name: "Adams", email: "eve@example.com", has_picture: true, picture_version: 2 },
  };
  const audit: AuditEntry[] = [{ id: 1, at: now, actor: "admin", event: "user_created", target: "eve", remote: "10.0.0.2", detail: "" }];
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = init?.body ? (JSON.parse(init.body as string) as Record<string, string>) : undefined;
      calls.push({ method, path, body });
      if (path === "/api/users") return answer(200, [admin, eve]);
      if (path === "/api/roles") return answer(200, { roles, permissions: CATALOGUE });
      if (path.startsWith("/api/audit")) return answer(200, audit);
      if (path === "/api/settings/security") return answer(200, { two_factor_policy: "off", two_factor_available: true });
      if (path === "/api/account/profile") return answer(200, profiles.admin);
      const who = /^\/api\/users\/(\w+)\/(profile|picture)/.exec(path);
      if (who) {
        if (method !== "GET" && refuse) return answer(refuse.status, { error: refuse.error, code: refuse.code });
        const name = who[1];
        if (who[2] === "picture") {
          profiles[name] = { ...profiles[name], has_picture: false };
          return answer(200, undefined);
        }
        if (method === "PATCH") profiles[name] = { ...profiles[name], ...body };
        return answer(200, profiles[name]);
      }
      return answer(404, { error: "not found" });
    }),
  );
  window.localStorage.setItem("regulus.language", "en");
});

afterEach(() => vi.unstubAllGlobals());

const renderAs = (user: User, page: React.ReactNode) =>
  render(<SessionContext.Provider value={{ user, signOut: () => Promise.resolve(), expired: vi.fn() }}>{page}</SessionContext.Provider>);

describe("the account menu", () => {
  it("shows the name and the picture of the profile, with the username as the handle", async () => {
    renderAs(admin, <AccountMenu user={admin} signOut={() => Promise.resolve()} />);
    expect(await screen.findByRole("button", { name: "Account: Ada Admin (admin)" })).toBeInTheDocument();
    expect(screen.getAllByText("Ada Admin").length).toBeGreaterThan(0);
    expect(screen.getByText("@admin")).toBeInTheDocument();
    const pictures = document.querySelectorAll<HTMLImageElement>(".account-avatar img");
    expect(pictures.length).toBeGreaterThan(0);
    pictures.forEach((img) => expect(img.getAttribute("src")).toBe("/api/account/picture?v=3"));
  });

  it("shows the username and the initials when the profile has no name or picture, or cannot be read", async () => {
    profiles.admin = { first_name: "", last_name: "", email: "", has_picture: false };
    renderAs(admin, <AccountMenu user={admin} signOut={() => Promise.resolve()} />);
    await waitFor(() => expect(calls.some((c) => c.path === "/api/account/profile")).toBe(true));
    expect(screen.getByRole("button", { name: "Account: admin (admin)" })).toBeInTheDocument();
    expect(screen.queryByText("@admin")).not.toBeInTheDocument();
    expect(document.querySelector(".account-avatar img")).toBeNull();
    expect(document.querySelector(".account-avatar")).toHaveTextContent("ad");
  });
});

describe("Admin, Accounts", () => {
  it("shows the name, the picture and the email of every account, with the username under the name", async () => {
    renderAs(admin, <UsersPage />);
    const row = (await screen.findByText("@eve")).closest("tr")!;
    expect(within(row).getByText("Eve Adams")).toBeInTheDocument();
    expect(await within(row).findByText("eve@example.com")).toBeInTheDocument();
    expect(row.querySelector("img")?.getAttribute("src")).toBe("/api/users/eve/picture?v=2");
    expect(screen.getByRole("columnheader", { name: "Email" })).toBeInTheDocument();
  });

  it("keeps the username, never the name, in the audit log", async () => {
    renderAs(admin, <UsersPage />);
    await screen.findByText("@eve");
    const entry = (await screen.findAllByText("admin")).find((el) => el.closest("tr")?.textContent?.includes("10.0.0.2"));
    expect(entry).toBeDefined();
    expect(within(entry!.closest("tr")!).queryByText("Ada Admin")).not.toBeInTheDocument();
  });
});

describe("Edit profile of another account", () => {
  async function open() {
    renderAs(admin, <UsersPage />);
    const row = (await screen.findByText("@eve")).closest("tr")!;
    const user = userEvent.setup();
    await user.click(within(row).getByRole("button", { name: "Actions for eve" }));
    await user.click(within(row).getByRole("button", { name: "Edit profile" }));
    const dialog = await screen.findByRole("dialog", { name: "Edit profile of eve" });
    return { user, row, dialog };
  }

  it("sends only the fields that changed and shows the new name in the row", async () => {
    const { user, row, dialog } = await open();
    const save = await within(dialog).findByRole("button", { name: "Save profile" });
    expect(save).toBeDisabled();
    const first = within(dialog).getByLabelText("First name");
    expect(first).toHaveValue("Eve");
    await user.clear(first);
    await user.type(first, "Evelyn");
    expect(save).toBeEnabled();
    await user.click(save);
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    const patch = calls.find((c) => c.method === "PATCH");
    expect(patch).toEqual({ method: "PATCH", path: "/api/users/eve/profile", body: { first_name: "Evelyn" } });
    expect(await screen.findByText("Profile of eve saved.")).toBeInTheDocument();
    expect(within(row).getByText("Evelyn Adams")).toBeInTheDocument();
  });

  it("removes the picture", async () => {
    const { user, row, dialog } = await open();
    await user.click(await within(dialog).findByRole("button", { name: "Remove picture" }));
    expect(calls.some((c) => c.method === "DELETE" && c.path === "/api/users/eve/picture")).toBe(true);
    expect(await within(dialog).findByText("Picture removed.")).toBeInTheDocument();
    expect(within(dialog).queryByRole("button", { name: "Remove picture" })).not.toBeInTheDocument();
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(row.querySelector("img")).toBeNull());
  });

  it("shows the refusal of the hub in the page's language and keeps the dialog open", async () => {
    window.localStorage.setItem("regulus.language", "it");
    refuse = { status: 400, error: "email is not valid", code: "profile_email_invalid" };
    renderAs(admin, <UsersPage />);
    const row = (await screen.findByText("@eve")).closest("tr")!;
    const user = userEvent.setup();
    await user.click(within(row).getByRole("button", { name: "Azioni per eve" }));
    await user.click(within(row).getByRole("button", { name: "Modifica profilo" }));
    const dialog = await screen.findByRole("dialog", { name: "Modifica il profilo di eve" });
    const email = await within(dialog).findByLabelText("Indirizzo email");
    await user.clear(email);
    await user.type(email, "not-an-address");
    await user.click(within(dialog).getByRole("button", { name: "Salva profilo" }));
    expect(await within(dialog).findByRole("alert")).toBeInTheDocument();
    expect(screen.getByRole("dialog", { name: "Modifica il profilo di eve" })).toBeInTheDocument();
  });
});
