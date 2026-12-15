import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AccountPage } from "./AccountPage";
import { App } from "./App";
import type { AuditEntry, RoleInfo, SessionInfo, User } from "./api";
import { ResetPage } from "./ResetPage";
import { SessionContext } from "./session";
import { UsersPage } from "./users";
import { ADMIN_PERMISSIONS, CATALOGUE, VIEWER_PERMISSIONS } from "./test-users";

const now = new Date().toISOString();
const admin: User = { username: "admin", role: "admin", permissions: ADMIN_PERMISSIONS, created_at: now, disabled: false, two_factor: false };
const viewer: User = { username: "eve", role: "viewer", permissions: VIEWER_PERMISSIONS, created_at: now, disabled: false, two_factor: false };

const builtinRoles: RoleInfo[] = [
  { name: "admin", description: "", builtin: true, permissions: ADMIN_PERMISSIONS, users: 1 },
  { name: "operator", description: "", builtin: true, permissions: ["servers.read", "servers.manage", "layout.edit"], users: 0 },
  { name: "viewer", description: "", builtin: true, permissions: VIEWER_PERMISSIONS, users: 1 },
];
const helpdesk: RoleInfo = { name: "helpdesk", description: "Answers users", builtin: false, permissions: ["servers.read", "users.manage"], users: 0 };

interface Call {
  method: string;
  path: string;
  body: unknown;
}

// mockHub answers the account endpoints from handlers keyed by "METHOD path";
// status 4xx answers carry the error text.
function mockHub(given: Record<string, () => { status?: number; data?: unknown }>): Call[] {
  const calls: Call[] = [];
  // Parts of the pages these tests do not look at.
  const handlers: Record<string, () => { status?: number; data?: unknown }> = {
    "GET /api/roles": () => ({ data: { roles: builtinRoles, permissions: CATALOGUE } }),
    "GET /api/settings/security": () => ({ data: { two_factor_policy: "off", two_factor_available: true } }),
    "GET /api/account/two-factor": () => ({ data: { enabled: false, mandatory: false, policy: "off", recovery_codes_left: 0 } }),
    "GET /api/account/passkeys": () => ({ data: { available: false, policy: "off", passkeys: [], requires_passkey: false } }),
    ...given,
  };
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      calls.push({ method, path, body: init?.body ? (JSON.parse(init.body as string) as unknown) : undefined });
      const h = handlers[`${method} ${path}`];
      const { status = 200, data } = h ? h() : { status: 404, data: { error: "not found" } };
      return Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data) });
    }),
  );
  return calls;
}

function renderAs(user: User, page: React.ReactNode, expired = vi.fn()) {
  return render(
    <SessionContext.Provider value={{ user, signOut: () => Promise.resolve(), expired }}>{page}</SessionContext.Provider>,
  );
}

beforeEach(() => {
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("UsersPage", () => {
  it("is closed to viewers without asking the hub", () => {
    const calls = mockHub({});
    renderAs(viewer, <UsersPage />);
    expect(screen.getByRole("alert")).toHaveTextContent("not allowed");
    expect(calls).toHaveLength(0);
  });

  it("shows each part to those who hold its permission", async () => {
    const auditor: User = { ...viewer, username: "ada", role: "auditor", permissions: ["audit.read"] };
    const audit: AuditEntry[] = [{ id: 1, at: now, actor: "admin", event: "user_created", target: "eve", remote: "10.0.0.2", detail: "" }];
    const calls = mockHub({ "GET /api/audit?limit=100": () => ({ data: audit }) });
    renderAs(auditor, <UsersPage />);
    expect(await screen.findByText("user created")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Add user" })).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Roles" })).not.toBeInTheDocument();
    expect(calls.map((c) => c.path)).toEqual(["/api/audit?limit=100"]);
  });

  it("offers the roles of the hub in the role selects", async () => {
    mockHub({
      "GET /api/users": () => ({ data: [admin, { ...viewer, role: "helpdesk" }] }),
      "GET /api/audit?limit=100": () => ({ data: [] }),
      "GET /api/roles": () => ({ data: { roles: [...builtinRoles, helpdesk], permissions: CATALOGUE } }),
    });
    renderAs(admin, <UsersPage />);
    const select = await screen.findByRole("combobox", { name: "Role of eve" });
    await waitFor(() => expect(within(select).getAllByRole("option").map((o) => o.textContent)).toEqual(["admin", "operator", "viewer", "helpdesk"]));
    expect(select).toHaveValue("helpdesk");
  });

  it("makes, edits and deletes a role", async () => {
    let roles = builtinRoles;
    const calls = mockHub({
      "GET /api/users": () => ({ data: [admin] }),
      "GET /api/audit?limit=100": () => ({ data: [] }),
      "GET /api/roles": () => ({ data: { roles, permissions: CATALOGUE } }),
      "POST /api/roles": () => {
        roles = [...builtinRoles, helpdesk];
        return { status: 201, data: helpdesk };
      },
      "PATCH /api/roles/helpdesk": () => ({ data: helpdesk }),
      "DELETE /api/roles/helpdesk": () => {
        roles = builtinRoles;
        return { status: 204 };
      },
    });
    renderAs(admin, <UsersPage />);
    const user = userEvent.setup();
    expect(await screen.findByRole("heading", { name: "Roles" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Edit (admin|viewer)/ })).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Add a role" }));
    await user.type(screen.getByLabelText("Role name"), "helpdesk");
    await user.type(screen.getByLabelText("Description"), "Answers users");
    await user.click(screen.getByRole("checkbox", { name: /^users.manage/ }));
    await user.click(screen.getByRole("checkbox", { name: /^servers.read/ }));
    await user.click(screen.getByRole("button", { name: "Save role" }));
    expect(await screen.findByRole("button", { name: "Edit helpdesk" })).toBeInTheDocument();
    expect(calls.find((c) => c.method === "POST" && c.path === "/api/roles")?.body).toEqual({
      name: "helpdesk",
      description: "Answers users",
      permissions: ["servers.read", "users.manage"],
    });

    await user.click(screen.getByRole("button", { name: "Edit helpdesk" }));
    expect(screen.getByRole("checkbox", { name: /^users.manage/ })).toBeChecked();
    await user.click(screen.getByRole("checkbox", { name: /^users.manage/ }));
    await user.click(screen.getByRole("button", { name: "Save role" }));
    await waitFor(() =>
      expect(calls.find((c) => c.method === "PATCH")?.body).toEqual({ name: "helpdesk", description: "Answers users", permissions: ["servers.read"] }),
    );

    await user.click(await screen.findByRole("button", { name: "Delete role helpdesk" }));
    await user.click(screen.getByRole("button", { name: "Delete the role" }));
    await waitFor(() => expect(calls).toContainEqual({ method: "DELETE", path: "/api/roles/helpdesk", body: {} }));
    await waitFor(() => expect(screen.queryByRole("button", { name: "Edit helpdesk" })).not.toBeInTheDocument());
  });

  it("adds a role from a popup opened by the + of the Roles row, and edits it on the page (#514)", async () => {
    mockHub({
      "GET /api/users": () => ({ data: [admin] }),
      "GET /api/audit?limit=100": () => ({ data: [] }),
      "POST /api/roles": () => ({ status: 201, data: helpdesk }),
    });
    renderAs(admin, <UsersPage />);
    const user = userEvent.setup();
    const plus = await screen.findByRole("button", { name: "Add a role" });
    expect(screen.queryByLabelText("Role name")).not.toBeInTheDocument();
    await user.click(plus);
    const dialog = screen.getByRole("dialog", { name: "Add a role" });
    expect(within(dialog).getByLabelText("Role name")).toHaveFocus();
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await waitFor(() => expect(plus).toHaveFocus());
    await user.click(plus);
    await user.type(screen.getByLabelText("Role name"), "helpdesk");
    await user.click(screen.getByRole("button", { name: "Save role" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("shows the hub's refusal when a role asks for too much", async () => {
    mockHub({
      "GET /api/users": () => ({ data: [admin] }),
      "GET /api/audit?limit=100": () => ({ data: [] }),
      "POST /api/roles": () => ({ status: 403, data: { error: "you are not allowed to do this: the role has permissions you do not have" } }),
    });
    renderAs(admin, <UsersPage />);
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: "Add a role" }));
    await user.type(screen.getByLabelText("Role name"), "boss");
    await user.click(screen.getByRole("button", { name: "Save role" }));
    expect(await screen.findByText(/permissions you do not have/)).toBeInTheDocument();
  });

  describe("Recent activity toolbar (#514)", () => {
    const entry = (id: number, actor: string, event: string, target: string): AuditEntry => ({ id, at: now, actor, event, target, remote: "10.0.0.2", detail: "" });
    const audit = [
      entry(1, "admin", "login", ""),
      entry(2, "admin", "user_created", "eve"),
      entry(3, "eve", "login_failed", ""),
      entry(4, "admin", "update_downloaded", ""),
      entry(5, "ada", "plugin_installed", "disks"),
    ];
    const open = async () => {
      const calls = mockHub({ "GET /api/audit?limit=100": () => ({ data: audit }) });
      renderAs({ ...viewer, username: "ada", role: "auditor", permissions: ["audit.read"] }, <UsersPage part="activity" />);
      await screen.findByText("user created");
      return calls;
    };

    it("has a search bar, a square refresh icon with a name and a tooltip, and a filter button", async () => {
      await open();
      expect(screen.getByRole("searchbox", { name: "Search the activity" })).toBeInTheDocument();
      const refresh = screen.getByRole("button", { name: "Refresh" });
      expect(refresh).toHaveAttribute("title", "Refresh");
      expect(refresh).toHaveTextContent(""); // an icon, no text
      expect(screen.getByRole("button", { name: /Filter/ })).toHaveAttribute("aria-expanded", "false");
      expect(screen.queryByRole("textbox", { name: /Filter by user/ })).not.toBeInTheDocument();
    });

    it("sends the search to the hub, which looks at every entry it keeps (#565)", async () => {
      const calls = mockHub({
        "GET /api/audit?limit=100": () => ({ data: audit }),
        "GET /api/audit?limit=100&q=disks": () => ({ data: [audit[4]] }),
      });
      renderAs({ ...viewer, username: "ada", role: "auditor", permissions: ["audit.read"] }, <UsersPage part="activity" />);
      await screen.findByText("user created");
      const user = userEvent.setup();
      await user.type(screen.getByRole("searchbox", { name: "Search the activity" }), "disks");
      await waitFor(() => expect(screen.queryByText("user created")).not.toBeInTheDocument());
      expect(screen.getByText("plugin installed")).toBeInTheDocument();
      expect(calls.some((c) => c.path === "/api/audit?limit=100&q=disks")).toBe(true);
    });

    it("sends the events whose text in the page's language contains the search, next to the text (#654)", async () => {
      window.localStorage.setItem("regulus.language", "it");
      const calls = mockHub({
        "GET /api/audit?limit=100": () => ({ data: audit }),
        "GET /api/audit?limit=100&q=accesso+non+riuscito&event=login_failed": () => ({ data: [audit[4]] }),
      });
      renderAs({ ...viewer, username: "ada", role: "auditor", permissions: ["audit.read"] }, <UsersPage part="activity" />);
      const box = await screen.findByRole("searchbox", { name: "Cerca nelle attività" });
      await userEvent.setup().type(box, "accesso non riuscito");
      await waitFor(() => expect(calls.some((c) => c.path.includes("event=login_failed"))).toBe(true));
      window.localStorage.removeItem("regulus.language");
    });

    it("refreshes by asking the hub again", async () => {
      const calls = await open();
      await userEvent.setup().click(screen.getByRole("button", { name: "Refresh" }));
      await waitFor(() => expect(calls.filter((c) => c.path === "/api/audit?limit=100")).toHaveLength(2));
    });

    it("filters by account and by event group on the hub, shows that a filter is on, and clears it", async () => {
      const calls = mockHub({
        "GET /api/audit?limit=100": () => ({ data: audit }),
        "GET /api/audit?limit=100&actor=admin": () => ({ data: [audit[0], audit[1], audit[3]] }),
        "GET /api/audit?limit=100&actor=admin&group=nodes": () => ({ data: [audit[3]] }),
      });
      renderAs({ ...viewer, username: "ada", role: "auditor", permissions: ["audit.read"] }, <UsersPage part="activity" />);
      await screen.findByText("user created");
      const user = userEvent.setup();
      const button = screen.getByRole("button", { name: /Filter/ });
      await user.click(button);
      expect(button).toHaveAttribute("aria-expanded", "true");
      const panel = screen.getByRole("group", { name: "Filter the activity" });
      // The accounts come from the entries seen; the groups are all of them.
      expect(within(panel).getAllByRole("option").map((o) => o.textContent)).toEqual([
        "All accounts", "ada", "admin", "eve",
        "All activity", "Sign-in and security", "Servers and updates", "Accounts and roles", "Plugins, apps and automations", "Other",
      ]);
      await user.selectOptions(within(panel).getByLabelText("Account"), "admin");
      await waitFor(() => expect(screen.queryByText("sign-in failed")).not.toBeInTheDocument());
      expect(screen.getByText("user created")).toBeInTheDocument();
      await user.selectOptions(within(panel).getByLabelText("Event group"), "nodes");
      await waitFor(() => expect(screen.queryByText("user created")).not.toBeInTheDocument());
      expect(screen.getByText("update downloaded")).toBeInTheDocument();
      expect(screen.getByLabelText("2 filters active")).toBeInTheDocument();
      expect(calls.map((c) => c.path)).toContain("/api/audit?limit=100&actor=admin&group=nodes");
      await user.click(within(panel).getByRole("button", { name: "Clear filters" }));
      expect(await screen.findByText("sign-in failed")).toBeInTheDocument();
      expect(screen.queryByLabelText(/filters active/)).not.toBeInTheDocument();
      // Escape closes the panel and gives the focus back to its button.
      await user.keyboard("{Escape}");
      expect(screen.queryByRole("group", { name: "Filter the activity" })).not.toBeInTheDocument();
      expect(button).toHaveFocus();
    });

    it("has a chip for each group, and the chip is the group filter", async () => {
      mockHub({
        "GET /api/audit?limit=100": () => ({ data: audit }),
        "GET /api/audit?limit=100&group=accounts": () => ({ data: [audit[1]] }),
      });
      renderAs({ ...viewer, username: "ada", role: "auditor", permissions: ["audit.read"] }, <UsersPage part="activity" />);
      await screen.findByText("user created");
      const user = userEvent.setup();
      const chips = screen.getByRole("group", { name: "Event group" });
      expect(within(chips).getAllByRole("button").map((b) => b.textContent)).toEqual([
        "All activity", "Sign-in and security", "Servers and updates", "Accounts and roles", "Plugins, apps and automations", "Other",
      ]);
      await user.click(within(chips).getByRole("button", { name: "Accounts and roles" }));
      await waitFor(() => expect(screen.queryByText("sign-in failed")).not.toBeInTheDocument());
      expect(screen.getByText("user created")).toBeInTheDocument();
      expect(within(chips).getByRole("button", { name: "Accounts and roles" })).toHaveAttribute("aria-pressed", "true");
    });

    it("loads older entries with Load more, from the id of the last one, until the hub has no more", async () => {
      const page = (from: number, n: number) => Array.from({ length: n }, (_, i) => entry(from - i, "admin", "login", `t${from - i}`));
      const calls = mockHub({
        "GET /api/audit?limit=100": () => ({ data: page(250, 100) }),
        "GET /api/audit?limit=100&before=151": () => ({ data: page(150, 100) }),
        "GET /api/audit?limit=100&before=51": () => ({ data: page(50, 30) }),
      });
      renderAs({ ...viewer, username: "ada", role: "auditor", permissions: ["audit.read"] }, <UsersPage part="activity" />);
      await screen.findByText("t250");
      const user = userEvent.setup();
      await user.click(screen.getByRole("button", { name: "Load more" }));
      expect(await screen.findByText("t150")).toBeInTheDocument();
      await user.click(screen.getByRole("button", { name: "Load more" }));
      expect(await screen.findByText("t21")).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Load more" })).not.toBeInTheDocument();
      expect(calls.map((c) => c.path)).toEqual([
        "/api/audit?limit=100", "/api/audit?limit=100&before=151", "/api/audit?limit=100&before=51",
      ]);
    });
  });

  it("lists accounts and activity, and protects the own account", async () => {
    const audit: AuditEntry[] = [{ id: 1, at: now, actor: "admin", event: "user_created", target: "eve", remote: "10.0.0.2", detail: "role viewer" }];
    mockHub({
      "GET /api/users": () => ({ data: [admin, viewer] }),
      "GET /api/audit?limit=100": () => ({ data: audit }),
    });
    renderAs(admin, <UsersPage />);

    expect(await screen.findByRole("combobox", { name: "Role of eve" })).toBeInTheDocument();
    expect(screen.getByText("admin (you)")).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: "Role of admin" })).toBeDisabled();
    const adminRow = screen.getByText("admin (you)").closest("tr")!;
    await userEvent.setup().click(within(adminRow).getByRole("button", { name: "Actions for admin" }));
    expect(within(adminRow).getByRole("button", { name: "Deactivate account" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Delete account admin" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Delete account eve" })).toBeEnabled();
    expect(await screen.findByText("user created")).toBeInTheDocument();
    expect(screen.getByText("role viewer")).toBeInTheDocument();
  });

  it("keeps the row actions in a menu behind three dots, with the delete as one icon (#915)", async () => {
    mockHub({
      "GET /api/users": () => ({ data: [admin, viewer] }),
      "GET /api/audit?limit=100": () => ({ data: [] }),
      "GET /api/users/eve/profile": () => ({ data: { first_name: "Eve", last_name: "Adams", email: "eve@example.com", has_picture: false } }),
    });
    renderAs(admin, <UsersPage />);
    await screen.findByText("eve");
    const user = userEvent.setup();
    const eveRow = screen.getByText("eve").closest("tr")!;

    // The cell is at the right, the menu is one icon with a tooltip, and the
    // options are not in the page until it opens.
    const trigger = within(eveRow).getByRole("button", { name: "Actions for eve" });
    expect(trigger.closest("td")).toHaveClass("actions-cell");
    expect(trigger).toHaveAttribute("title", "Actions for eve");
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(trigger).toHaveTextContent("");
    expect(within(eveRow).queryByRole("button", { name: "Deactivate account" })).not.toBeInTheDocument();

    const del = within(eveRow).getByRole("button", { name: "Delete account eve" });
    expect(del).toHaveAttribute("title", "Delete account");
    expect(del).toHaveTextContent("");

    await user.click(trigger);
    expect(trigger).toHaveAttribute("aria-expanded", "true");
    expect(within(eveRow).getByRole("button", { name: "Deactivate account" })).toBeInTheDocument();
    expect(within(eveRow).getByRole("button", { name: "Reset password" })).toBeInTheDocument();
    expect(within(eveRow).getByRole("button", { name: "View profile" })).toBeInTheDocument();

    // Escape closes the menu and gives the focus back to its button.
    await user.keyboard("{Escape}");
    expect(within(eveRow).queryByRole("button", { name: "View profile" })).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();

    // View profile shows the account and the profile the hub keeps (#864).
    await user.click(trigger);
    await user.click(within(eveRow).getByRole("button", { name: "View profile" }));
    const dialog = await screen.findByRole("dialog", { name: "Profile of eve" });
    expect(await within(dialog).findByText("Eve Adams")).toBeInTheDocument();
    expect(within(dialog).getByText("eve@example.com")).toBeInTheDocument();
  });

  it("shows the name, the picture and the email of each account, and edits another account's profile (#900)", async () => {
    let gina: User = { ...viewer, username: "gina", first_name: "Gina", last_name: "Rossi", email: "gina@example.org", has_picture: true, picture_version: 7 };
    const calls = mockHub({
      "GET /api/users": () => ({ data: [admin, gina] }),
      "GET /api/audit?limit=100": () => ({ data: [] }),
      "PATCH /api/users/gina/profile": () => {
        gina = { ...gina, first_name: "Gina", last_name: "Bianchi" };
        return { data: { first_name: "Gina", last_name: "Bianchi", email: "gina@example.org", has_picture: true } };
      },
      "DELETE /api/users/gina/picture": () => {
        gina = { ...gina, has_picture: false };
        return { status: 204, data: undefined };
      },
    });
    renderAs(admin, <UsersPage />);
    // The name with the username as the handle, the email column and the picture.
    await screen.findByText("Gina Rossi");
    const row = screen.getByText("Gina Rossi").closest("tr")!;
    expect(within(row).getByText("@gina")).toBeInTheDocument();
    expect(within(row).getByText("gina@example.org")).toBeInTheDocument();
    expect(row.querySelector("img")).toHaveAttribute("src", "/api/users/gina/picture?v=7");
    // An account with no names shows its username, and no handle next to it.
    const adminRow = screen.getByText("admin (you)").closest("tr")!;
    expect(within(adminRow).queryByText("@admin")).not.toBeInTheDocument();

    const user = userEvent.setup();
    await user.click(within(row).getByRole("button", { name: "Actions for gina" }));
    await user.click(within(row).getByRole("button", { name: "Edit profile" }));
    const dialog = await screen.findByRole("dialog", { name: "Edit the profile of gina" });
    const last = within(dialog).getByLabelText("Last name");
    await user.clear(last);
    await user.type(last, "Bianchi");
    await user.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(calls.find((c) => c.method === "PATCH" && c.path === "/api/users/gina/profile")?.body).toEqual({ first_name: "Gina", last_name: "Bianchi", email: "gina@example.org" }));
    await screen.findByText("Gina Bianchi");

    // Remove picture, from the same dialog.
    await user.click(within(screen.getByText("Gina Bianchi").closest("tr")!).getByRole("button", { name: "Actions for gina" }));
    await user.click(screen.getByRole("button", { name: "Edit profile" }));
    await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Remove the picture of gina" }));
    await waitFor(() => expect(calls.some((c) => c.method === "DELETE" && c.path === "/api/users/gina/picture")).toBe(true));
  });

  it("creates a user and reloads the list", async () => {
    let users = [admin];
    const calls = mockHub({
      "GET /api/users": () => ({ data: users }),
      "GET /api/audit?limit=100": () => ({ data: [] }),
      "POST /api/users": () => {
        users = [admin, viewer];
        return { status: 201, data: viewer };
      },
    });
    renderAs(admin, <UsersPage />);
    await screen.findByText("admin (you)");

    const user = userEvent.setup();
    // The form is not on the page: the + at the right of "Users" opens it (#514).
    expect(screen.queryByLabelText("Username")).not.toBeInTheDocument();
    const plus = screen.getByRole("button", { name: "Add a user" });
    await user.click(plus);
    const dialog = screen.getByRole("dialog", { name: "Add a user" });
    await user.type(within(dialog).getByLabelText("Username"), " eve ");
    await user.type(within(dialog).getByLabelText("Password"), "correct horse battery");
    await user.click(within(dialog).getByRole("button", { name: "Add user" }));

    expect(await screen.findByText("eve")).toBeInTheDocument();
    expect(calls.find((c) => c.method === "POST")?.body).toEqual({ username: "eve", password: "correct horse battery", role: "viewer" });
    // It closes on success, and the focus goes back to the +.
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await waitFor(() => expect(plus).toHaveFocus());
  });

  it("closes the add-user popup on Cancel, on Escape and on a click outside, and starts empty again", async () => {
    mockHub({ "GET /api/users": () => ({ data: [admin] }), "GET /api/audit?limit=100": () => ({ data: [] }) });
    renderAs(admin, <UsersPage />);
    await screen.findByText("admin (you)");
    const user = userEvent.setup();
    const plus = screen.getByRole("button", { name: "Add a user" });
    expect(plus).toHaveAttribute("aria-haspopup", "dialog");

    await user.click(plus);
    await user.type(screen.getByLabelText("Username"), "half");
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await waitFor(() => expect(plus).toHaveFocus());

    await user.click(plus);
    expect(screen.getByLabelText("Username")).toHaveValue("");
    expect(screen.getByLabelText("Username")).toHaveFocus();
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await waitFor(() => expect(plus).toHaveFocus());

    await user.click(plus);
    // A click on the backdrop closes it; a click inside does not.
    await user.click(screen.getByRole("dialog"));
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    await user.click(screen.getByRole("dialog").parentElement as HTMLElement);
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("keeps Tab inside the popup", async () => {
    mockHub({ "GET /api/users": () => ({ data: [admin] }), "GET /api/audit?limit=100": () => ({ data: [] }) });
    renderAs(admin, <UsersPage />);
    await screen.findByText("admin (you)");
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Add a user" }));
    const dialog = screen.getByRole("dialog");
    await user.click(within(dialog).getByRole("button", { name: "Add user" }));
    // Focus is on the last control (a click focuses the button); Tab wraps to the first.
    within(dialog).getByRole("button", { name: "Add user" }).focus();
    await user.tab();
    expect(dialog).toContainElement(document.activeElement as HTMLElement);
    await user.tab({ shift: true });
    expect(dialog).toContainElement(document.activeElement as HTMLElement);
  });

  it("shows the hub's refusal when creating a user", async () => {
    mockHub({
      "GET /api/users": () => ({ data: [admin] }),
      "GET /api/audit?limit=100": () => ({ data: [] }),
      "POST /api/users": () => ({ status: 409, data: { error: "that username is taken" } }),
    });
    renderAs(admin, <UsersPage />);
    await screen.findByText("admin (you)");
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Add a user" }));
    await user.type(screen.getByLabelText("Username"), "eve");
    await user.type(screen.getByLabelText("Password"), "correct horse battery");
    await user.click(screen.getByRole("button", { name: "Add user" }));
    // The popup stays open with the refusal in it.
    expect(await within(screen.getByRole("dialog")).findByRole("alert")).toHaveTextContent("that username is taken");
  });

  it("drops the refusal as soon as a field changes, and shows the result of the next attempt (#622)", async () => {
    let taken = true;
    const calls = mockHub({
      "GET /api/users": () => ({ data: [admin] }),
      "GET /api/audit?limit=100": () => ({ data: [] }),
      "POST /api/users": () => (taken ? { status: 409, data: { error: "that username is taken" } } : { status: 201, data: viewer }),
    });
    renderAs(admin, <UsersPage />);
    await screen.findByText("admin (you)");
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Add a user" }));
    const dialog = screen.getByRole("dialog");
    await user.type(within(dialog).getByLabelText("Username"), "tester");
    await user.type(within(dialog).getByLabelText("Password"), "correct horse battery");
    await user.click(within(dialog).getByRole("button", { name: "Add user" }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent("that username is taken");

    // Changing the name takes the message away: it was about the old name.
    await user.type(within(dialog).getByLabelText("Username"), "one");
    expect(within(dialog).queryByRole("alert")).not.toBeInTheDocument();

    taken = false;
    await user.click(within(dialog).getByRole("button", { name: "Add user" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(2);
  });

  it("changes a role, disables and deletes", async () => {
    const calls = mockHub({
      "GET /api/users": () => ({ data: [admin, viewer] }),
      "GET /api/audit?limit=100": () => ({ data: [] }),
      "PATCH /api/users/eve": () => ({ data: viewer }),
      "DELETE /api/users/eve": () => ({ status: 204 }),
    });
    renderAs(admin, <UsersPage />);
    await screen.findByText("eve");
    const user = userEvent.setup();

    await user.selectOptions(screen.getByRole("combobox", { name: "Role of eve" }), "admin");
    await waitFor(() => expect(calls).toContainEqual({ method: "PATCH", path: "/api/users/eve", body: { role: "admin" } }));

    const eveRow = screen.getByText("eve").closest("tr")!;
    await user.click(within(eveRow).getByRole("button", { name: "Actions for eve" }));
    await user.click(within(eveRow).getByRole("button", { name: "Deactivate account" }));
    await waitFor(() => expect(calls).toContainEqual({ method: "PATCH", path: "/api/users/eve", body: { disabled: true } }));

    await user.click(within(eveRow).getByRole("button", { name: "Delete account eve" }));
    expect(calls.some((c) => c.method === "DELETE")).toBe(false); // nothing before the confirmation
    await user.click(screen.getByRole("button", { name: "Delete the account" }));
    await waitFor(() => expect(calls).toContainEqual({ method: "DELETE", path: "/api/users/eve", body: {} }));
  });

  it("does not delete when the confirmation is cancelled", async () => {
    const calls = mockHub({
      "GET /api/users": () => ({ data: [admin, viewer] }),
      "GET /api/audit?limit=100": () => ({ data: [] }),
    });
    renderAs(admin, <UsersPage />);
    await screen.findByText("eve");
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Delete account eve" }));
    expect(screen.getByText("Delete the account eve? This cannot be undone.")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.getByRole("button", { name: "Delete account eve" })).toBeInTheDocument();
    expect(calls.some((c) => c.method === "DELETE")).toBe(false);
  });

  it("reports a refusal such as removing the last admin", async () => {
    mockHub({
      "GET /api/users": () => ({ data: [admin, viewer] }),
      "GET /api/audit?limit=100": () => ({ data: [] }),
      "PATCH /api/users/eve": () => ({ status: 409, data: { error: "there must be at least one active admin" } }),
    });
    renderAs(admin, <UsersPage />);
    await screen.findByText("eve");
    const user = userEvent.setup();
    const eveRow = screen.getByText("eve").closest("tr")!;
    await user.click(within(eveRow).getByRole("button", { name: "Actions for eve" }));
    await user.click(within(eveRow).getByRole("button", { name: "Deactivate account" }));
    expect(await screen.findByText("there must be at least one active admin")).toBeInTheDocument();
  });

  it("makes a reset link for a user and shows it once", async () => {
    const calls = mockHub({
      "GET /api/users": () => ({ data: [admin, viewer] }),
      "GET /api/audit?limit=100": () => ({ data: [] }),
      "POST /api/users/eve/reset": () => ({ status: 201, data: { username: "eve", token: "tok_123", expires_at: now } }),
    });
    renderAs(admin, <UsersPage />);
    await screen.findByRole("combobox", { name: "Role of eve" });
    const user = userEvent.setup();
    const adminRow = screen.getByText("admin (you)").closest("tr")!;
    const eveRow = screen.getByText("eve").closest("tr")!;
    await user.click(within(adminRow).getByRole("button", { name: "Actions for admin" }));
    expect(within(adminRow).getByRole("button", { name: "Reset password" })).toBeDisabled();

    await user.click(within(eveRow).getByRole("button", { name: "Actions for eve" }));
    await user.click(within(eveRow).getByRole("button", { name: "Reset password" }));
    await user.click(screen.getByRole("button", { name: "Make the link" }));
    const link = await screen.findByLabelText("Reset link");
    expect(link).toHaveValue(`${window.location.origin}${window.location.pathname}#/reset/tok_123`);
    expect(calls).toContainEqual({ method: "POST", path: "/api/users/eve/reset", body: {} });

    await userEvent.setup().click(screen.getByRole("button", { name: "Done" }));
    expect(screen.queryByLabelText("Reset link")).not.toBeInTheDocument();
  });

  it("cannot reset a disabled account", async () => {
    mockHub({
      "GET /api/users": () => ({ data: [admin, { ...viewer, disabled: true }] }),
      "GET /api/audit?limit=100": () => ({ data: [] }),
    });
    renderAs(admin, <UsersPage />);
    await screen.findByRole("combobox", { name: "Role of eve" });
    const eveRow = screen.getByText("eve").closest("tr")!;
    await userEvent.setup().click(within(eveRow).getByRole("button", { name: "Actions for eve" }));
    expect(within(eveRow).getByRole("button", { name: "Reset password" })).toBeDisabled();
  });

  it("returns to the login page when the session is gone", async () => {
    mockHub({
      "GET /api/users": () => ({ status: 401, data: { error: "unauthorized" } }),
      "GET /api/audit?limit=100": () => ({ status: 401, data: { error: "unauthorized" } }),
    });
    const expired = vi.fn();
    renderAs(admin, <UsersPage />, expired);
    await waitFor(() => expect(expired).toHaveBeenCalled());
  });
});

describe("AccountPage", () => {
  const sessions: SessionInfo[] = [
    { id: "aaa", remote_addr: "10.0.0.1", user_agent: "Firefox", created_at: now, last_used_at: now, expires_at: now, current: true },
    { id: "bbb", remote_addr: "10.0.0.9", user_agent: "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1", created_at: now, last_used_at: now, expires_at: now, current: false },
  ];

  it("changes the password and clears the form", async () => {
    const calls = mockHub({
      "GET /api/account/sessions": () => ({ data: sessions }),
      "POST /api/account/password": () => ({ status: 204 }),
    });
    renderAs(viewer, <AccountPage />);
    const user = userEvent.setup();
    await user.type(screen.getByLabelText("Current password"), "old password 1");
    await user.type(screen.getByLabelText("New password"), "new password 2");
    await user.click(screen.getByRole("button", { name: "Change password" }));

    expect(await screen.findByRole("status")).toHaveTextContent("Password changed");
    expect(calls.find((c) => c.method === "POST")?.body).toEqual({ current_password: "old password 1", new_password: "new password 2" });
    expect(screen.getByLabelText("Current password")).toHaveValue("");
  });

  it("shows a wrong current password", async () => {
    mockHub({
      "GET /api/account/sessions": () => ({ data: sessions }),
      "POST /api/account/password": () => ({ status: 403, data: { error: "the current password is wrong" } }),
    });
    renderAs(viewer, <AccountPage />);
    const user = userEvent.setup();
    await user.type(screen.getByLabelText("Current password"), "nope nope nope");
    await user.type(screen.getByLabelText("New password"), "new password 2");
    await user.click(screen.getByRole("button", { name: "Change password" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("the current password is wrong");
  });

  it("lists sessions and ends another one, never the current one", async () => {
    let list = sessions;
    const calls = mockHub({
      "GET /api/account/sessions": () => ({ data: list }),
      "DELETE /api/account/sessions/bbb": () => {
        list = [sessions[0]];
        return { status: 204 };
      },
    });
    renderAs(viewer, <AccountPage />);
    const row = (await screen.findByText("Safari 17 on iOS")).closest("tr")!;
    expect(screen.getByText("now (this session)")).toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: /^Sign out/ })).toHaveLength(1);

    await userEvent.setup().click(within(row).getByRole("button", { name: /^Sign out Safari 17 on iOS, 10\.0\.0\.9, / }));
    await waitFor(() => expect(screen.queryByText("Safari 17 on iOS")).not.toBeInTheDocument());
    expect(calls).toContainEqual({ method: "DELETE", path: "/api/account/sessions/bbb", body: {} });
  });
});

describe("ResetPage", () => {
  afterEach(() => {
    window.location.hash = "";
  });

  it("sets the new password with the token of the link", async () => {
    window.location.hash = "#/reset/tok_123";
    const calls = mockHub({ "POST /api/auth/reset": () => ({ status: 204 }) });
    render(<ResetPage />);
    const user = userEvent.setup();

    await user.type(screen.getByLabelText(/^New password/), "a brand new password");
    await user.type(screen.getByLabelText("Repeat the password"), "something different");
    await user.click(screen.getByRole("button", { name: "Change password" }));
    expect(screen.getByRole("alert")).toHaveTextContent("do not match");
    expect(calls).toHaveLength(0);

    await user.clear(screen.getByLabelText("Repeat the password"));
    await user.type(screen.getByLabelText("Repeat the password"), "a brand new password");
    await user.click(screen.getByRole("button", { name: "Change password" }));

    expect(await screen.findByRole("status")).toHaveTextContent("Your password was changed");
    expect(calls).toEqual([{ method: "POST", path: "/api/auth/reset", body: { token: "tok_123", new_password: "a brand new password" } }]);
    expect(window.location.hash).toBe(""); // the token is gone from the address
    expect(screen.getByRole("link", { name: "Sign in" })).toBeInTheDocument();
  });

  it("shows why a link does not work", async () => {
    window.location.hash = "#/reset/old";
    mockHub({ "POST /api/auth/reset": () => ({ status: 400, data: { error: "this reset link is invalid or has expired" } }) });
    render(<ResetPage />);
    const user = userEvent.setup();
    await user.type(screen.getByLabelText(/^New password/), "a brand new password");
    await user.type(screen.getByLabelText("Repeat the password"), "a brand new password");
    await user.click(screen.getByRole("button", { name: "Change password" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("invalid or has expired");
  });

  it("opens without a login", async () => {
    window.location.hash = "#/reset/tok";
    const calls = mockHub({});
    render(<App />);
    expect(await screen.findByRole("heading", { name: "Choose a new password" })).toBeInTheDocument();
    // No /api/auth/me and no login page. Only the public database state is
    // asked, so a reset link also tells the user when the database is down.
    expect(calls.filter((c) => c.path !== "/api/database")).toHaveLength(0);
  });
});
