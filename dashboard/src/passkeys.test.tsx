import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import type { Passkey, PasskeyStatus, User } from "./api";
import { Passkeys } from "./Passkeys";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS } from "./test-users";

const now = new Date().toISOString();
const admin: User = {
  username: "admin",
  role: "admin",
  permissions: ADMIN_PERMISSIONS,
  created_at: now,
  disabled: false,
  two_factor: false,
};

interface Call {
  method: string;
  path: string;
  body: unknown;
}

type Handler = (body: unknown) => { status?: number; data?: unknown };

// mockHub answers from handlers keyed by "METHOD path".
function mockHub(handlers: Record<string, Handler>): Call[] {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = init?.body ? (JSON.parse(init.body as string) as unknown) : undefined;
      calls.push({ method, path, body });
      const h = handlers[`${method} ${path}`];
      const { status = 200, data } = h ? h(body) : { status: 404, data: { error: "not found" } };
      return Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data) });
    }),
  );
  return calls;
}

const passkey = (over: Partial<Passkey> = {}): Passkey => ({
  id: "aaa",
  name: "My phone",
  created_at: now,
  last_used_at: null,
  transports: ["internal"],
  backup_eligible: true,
  backup_state: true,
  ...over,
});

const status = (over: Partial<PasskeyStatus> = {}): PasskeyStatus => ({
  available: true,
  policy: "off",
  rp_id: "hub.example.com",
  origin: "https://hub.example.com",
  passkeys: [],
  requires_passkey: false,
  ...over,
});

function renderPasskeys() {
  return render(
    <SessionContext.Provider value={{ user: admin, signOut: () => Promise.resolve(), expired: vi.fn() }}>
      <Passkeys />
    </SessionContext.Provider>,
  );
}

beforeEach(() => {
  window.location.hash = "#/account";
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  window.location.hash = "";
});

describe("Passkey settings", () => {
  it("says why passkeys are off", async () => {
    mockHub({
      "GET /api/account/passkeys": () => ({ data: status({ available: false, rp_id: undefined, origin: undefined }) }),
    });
    renderPasskeys();
    expect(await screen.findByText(/Passkeys are off/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Add a passkey" })).not.toBeInTheDocument();
  });

  it("lists the passkeys and removes one", async () => {
    let passkeys = [passkey()];
    const calls = mockHub({
      "GET /api/account/passkeys": () => ({ data: status({ passkeys }) }),
      "DELETE /api/account/passkeys/aaa": () => {
        passkeys = [];
        return { status: 204 };
      },
    });
    const user = userEvent.setup();
    renderPasskeys();

    expect(await screen.findByText("My phone")).toBeInTheDocument();
    expect(screen.getByText("never")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Remove the passkey My phone" }));

    expect(await screen.findByText("Passkey removed.")).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByText("My phone")).not.toBeInTheDocument());
    expect(calls.find((c) => c.method === "DELETE")?.path).toBe("/api/account/passkeys/aaa");
  });

  it("says a passkey is required when the policy applies and there is none", async () => {
    mockHub({
      "GET /api/account/passkeys": () => ({ data: status({ policy: "admins", requires_passkey: true }) }),
    });
    renderPasskeys();
    expect(await screen.findByText(/requires administrators to sign in with a passkey/)).toBeInTheDocument();
  });

  it("says when the browser cannot use passkeys", async () => {
    mockHub({
      "GET /api/account/passkeys": () => ({ data: status() }),
      "POST /api/account/passkeys/options": () => ({
        data: { ceremony: "c1", public_key: { challenge: "AAAA", user: { id: "AAAA", name: "admin" } } },
      }),
    });
    const user = userEvent.setup();
    renderPasskeys();

    await user.type(await screen.findByLabelText("Name (which device)"), "My laptop");
    await user.click(screen.getByRole("button", { name: "Add a passkey" }));
    expect(await screen.findByText("This browser or device cannot use passkeys.")).toBeInTheDocument();
  });
});

describe("Signing in with a passkey", () => {
  it("offers the button and says when the browser cannot use it", async () => {
    const calls = mockHub({
      "GET /api/auth/me": () => ({ data: { setup_required: false, user: null, passkeys_available: true } }),
      "POST /api/auth/passkey/options": () => ({
        data: { ceremony: "c1", public_key: { challenge: "AAAA", rpId: "hub.example.com" } },
      }),
    });
    const user = userEvent.setup();
    render(<App />);

    const button = await screen.findByRole("button", { name: "Sign in with a passkey" });
    await user.click(button);

    expect(await screen.findByText("This browser cannot use passkeys.")).toBeInTheDocument();
    expect(calls.some((c) => c.path === "/api/auth/passkey/options")).toBe(true);
  });

  it("does not offer the button on a hub without a public URL", async () => {
    mockHub({
      "GET /api/auth/me": () => ({ data: { setup_required: false, user: null, passkeys_available: false } }),
    });
    render(<App />);
    expect(await screen.findByRole("heading", { name: "Sign in" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Sign in with a passkey" })).not.toBeInTheDocument();
  });
});
