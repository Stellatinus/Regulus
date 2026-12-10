import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AccountSecurity } from "./AccountPage";
import type { ApiToken, User } from "./api";
import { SessionContext } from "./session";

const now = new Date().toISOString();
const later = new Date(Date.now() + 30 * 86400_000).toISOString();
const mk = (over: Partial<User>): User => ({ username: "ana", role: "admin", permissions: [], created_at: now, disabled: false, two_factor: false, ...over });
const owner = mk({ permissions: ["servers.read", "servers.manage", "audit.read", "users.manage", "tokens.create"] });
const manager = mk({ username: "root", permissions: ["servers.read", "tokens.create", "tokens.manage", "roles.manage"] });
const plain = mk({ username: "pat", role: "viewer", permissions: ["servers.read"] });

const token = (over: Partial<ApiToken>): ApiToken => ({
  id: 1, owner: "ana", name: "backup script", note: "", prefix: "rgt_ab12", permissions: ["servers.read"], created_at: now,
  expires_at: later, last_used_at: null, revoked_at: null, ...over,
});

interface Call {
  method: string;
  path: string;
  body?: Record<string, unknown>;
}

function mockHub(lists: Record<string, ApiToken[]>) {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      calls.push({ method, path, body: init?.body ? JSON.parse(String(init.body)) : undefined });
      const reply = (status: number, data?: unknown) => Promise.resolve({ ok: status < 400, status, headers: new Headers(), json: () => Promise.resolve(data) });
      if (path === "/api/account/sessions") return reply(200, []);
      if (path === "/api/account/two-factor") return reply(200, { enabled: false, mandatory: false, policy: "off", recovery_codes_left: 0 });
      if (method === "GET" && path in lists) return reply(200, lists[path]);
      if (method === "POST" && path === "/api/tokens") {
        return reply(201, { ...token({ id: 9, name: String(calls.at(-1)?.body?.name) }), token: "rgt_SECRETSECRETSECRET" });
      }
      if (method === "DELETE" && path.startsWith("/api/tokens/")) return reply(204);
      return reply(404, { error: "not found" });
    }),
  );
  return calls;
}

const show = (user: User) =>
  render(
    <SessionContext.Provider value={{ user, signOut: () => Promise.resolve(), expired: vi.fn() }}>
      <AccountSecurity />
    </SessionContext.Provider>,
  );

beforeEach(() => window.localStorage.clear());
afterEach(() => vi.unstubAllGlobals());

describe("Account → API tokens (#417)", () => {
  it("lists the own tokens with what they can do, when they expire and their state", async () => {
    mockHub({
      "/api/tokens": [
        token({}),
        token({ id: 2, name: "old one", revoked_at: now }),
        token({ id: 3, name: "lapsed", expires_at: new Date(Date.now() - 86400_000).toISOString() }),
        token({ id: 4, name: "forever", expires_at: null, last_used_at: now, last_used_ip: "10.0.0.5" }),
      ],
    });
    show(owner);
    expect(await screen.findByText("backup script")).toBeInTheDocument();
    const rows = within(screen.getByRole("region", { name: "API tokens" })).getAllByRole("row").slice(1);
    expect(within(rows[0]).getByText("active")).toBeInTheDocument();
    expect(within(rows[1]).getByText("revoked")).toBeInTheDocument();
    expect(within(rows[2]).getByText("expired")).toBeInTheDocument();
    expect(within(rows[3]).getByText("does not expire")).toBeInTheDocument();
    expect(within(rows[3]).getByText(/10\.0\.0\.5/)).toBeInTheDocument();
    expect(within(rows[0]).getByText("never used")).toBeInTheDocument();
    // Only an active token can be revoked; Edit is always there.
    expect(within(rows[1]).queryByRole("button", { name: /Revoke/ })).not.toBeInTheDocument();
    expect(within(rows[0]).getByRole("button", { name: "Revoke the token backup script" })).toBeInTheDocument();
  });

  it("makes a token with the permissions picked, shows the secret once, and can copy it", async () => {
    const calls = mockHub({ "/api/tokens": [] });
    show(owner);
    await screen.findByText("No API tokens yet");
    const user = userEvent.setup();
    await user.click(screen.getAllByRole("button", { name: "+ Make a token" })[0]);
    const form = screen.getByRole("dialog");
    // Only what the user holds, and never what no token can hold; read-only ticked.
    const boxes = within(form).getAllByRole("checkbox").map((b) => (b.parentElement?.textContent ?? "").trim().split(" ")[0]);
    expect(boxes).toEqual(["servers.read", "servers.manage", "audit.read"]);
    expect(within(form).getByLabelText(/audit.read/)).toBeChecked();
    expect(within(form).getByLabelText(/servers.read/)).toBeChecked();
    expect(within(form).getByLabelText(/servers.manage/)).not.toBeChecked();
    expect(within(form).queryByLabelText(/Never expires/)).not.toBeInTheDocument(); // needs tokens.manage

    await user.type(within(form).getByLabelText("Name (what it is for)"), "ci");
    await user.click(within(form).getByLabelText(/servers.manage/));
    await user.clear(within(form).getByLabelText("Valid for (days)"));
    await user.type(within(form).getByLabelText("Valid for (days)"), "30");
    await user.click(within(form).getByRole("button", { name: "Make the token" }));

    expect(await screen.findByTestId("token-secret")).toHaveTextContent("rgt_SECRETSECRETSECRET");
    expect(screen.getByTestId("token-curl")).toHaveTextContent(`${window.location.origin}/api/agents`);
    expect(calls.find((c) => c.method === "POST")?.body).toEqual({ name: "ci", note: "", permissions: ["servers.read", "audit.read", "servers.manage"], expires_in_days: 30 });
    // The list is read again, and the secret goes when the user says so.
    await waitFor(() => expect(calls.filter((c) => c.method === "GET" && c.path === "/api/tokens").length).toBeGreaterThan(1));
    await user.click(screen.getByRole("button", { name: "I have copied it" }));
    expect(screen.queryByTestId("token-secret")).not.toBeInTheDocument();
  });

  it("does not send an empty form", async () => {
    const calls = mockHub({ "/api/tokens": [] });
    show(owner);
    await screen.findByText("No API tokens yet");
    const user = userEvent.setup();
    await user.click(screen.getAllByRole("button", { name: "+ Make a token" })[0]);
    await user.click(screen.getByRole("button", { name: "Make the token" }));
    expect(screen.getByText("Give the token a name.")).toBeInTheDocument();
    await user.type(screen.getByLabelText("Name (what it is for)"), "x");
    await user.click(screen.getByLabelText(/servers.read/)); // untick the two read-only ones
    await user.click(screen.getByLabelText(/audit.read/));
    await user.click(screen.getByRole("button", { name: "Make the token" }));
    expect(screen.getByText("Choose at least one permission.")).toBeInTheDocument();
    expect(calls.some((c) => c.method === "POST")).toBe(false);
  });

  it("revokes a token after asking, and reads the list again", async () => {
    const calls = mockHub({ "/api/tokens": [token({})] });
    show(owner);
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: "Revoke the token backup script" }));
    expect(screen.getByText(/Whatever uses it stops working at once/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Yes, revoke" }));
    await waitFor(() => expect(calls).toContainEqual({ method: "DELETE", path: "/api/tokens/1", body: {} }));
  });

  it("lets whoever has tokens.manage see everybody's tokens, with their owners", async () => {
    const calls = mockHub({
      "/api/tokens": [token({})],
      "/api/tokens?all=true": [token({}), token({ id: 5, owner: "bea", name: "bea's" })],
    });
    show(manager);
    const user = userEvent.setup();
    await screen.findByText("backup script");
    expect(screen.queryByText("Owner")).not.toBeInTheDocument();
    await user.click(screen.getByLabelText("Show everybody's tokens"));
    expect(await screen.findByText("bea's")).toBeInTheDocument();
    expect(screen.getByText("Owner")).toBeInTheDocument();
    expect(calls.map((c) => c.path)).toContain("/api/tokens?all=true");
    // A manager may make a token that never expires, and may not hold users.manage-like rights in one.
    await user.click(screen.getAllByRole("button", { name: "+ Make a token" })[0]);
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByLabelText("Never expires")).toBeInTheDocument();
    expect(within(dialog).queryByLabelText(/roles.manage/)).not.toBeInTheDocument();
  });

  it("is not there for someone without a token permission", () => {
    mockHub({});
    show(plain);
    expect(screen.queryByRole("heading", { name: "API tokens" })).not.toBeInTheDocument();
  });

  it("is in Italian when the language is", async () => {
    window.localStorage.setItem("regulus.language", "it");
    mockHub({ "/api/tokens": [token({})] });
    show(owner);
    expect(await screen.findByRole("heading", { name: "Token API" })).toBeInTheDocument();
    expect(await screen.findByText("mai usato")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "+ Crea un token" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Revoca il token backup script" })).toBeInTheDocument();
  });
});
