import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { MigrationStatus, User } from "../api";
import { SessionContext } from "../session";
import { ADMIN_PERMISSIONS, VIEWER_PERMISSIONS } from "../test-users";
import { DatabaseTab } from "./DatabaseTab";

const now = new Date().toISOString();
const admin: User = { username: "ana", role: "admin", permissions: ADMIN_PERMISSIONS, created_at: now, disabled: false, two_factor: false };
const viewer: User = { ...admin, username: "vic", role: "viewer", permissions: VIEWER_PERMISSIONS };

type Call = { method: string; path: string; body?: unknown };
let calls: Call[] = [];
let state: MigrationStatus;
let routes: Record<string, (body?: unknown) => { status?: number; data: unknown }>;

const idle = (type: "sqlite" | "postgres"): MigrationStatus => ({
  phase: "idle",
  maintenance: false,
  current: type === "sqlite" ? "SQLite /var/lib/regulus/regulus.db" : "PostgreSQL regulus@db:5432/regulus",
  current_type: type,
});

const verified = (): MigrationStatus => ({
  ...state,
  phase: "verified",
  maintenance: true,
  actor: "ana",
  result: {
    schema: 27,
    rows: 42,
    seconds: 1.25,
    tables: [
      { name: "users", rows: 2, checksum: "00ff" },
      { name: "audit_log", rows: 40, checksum: "abcd" },
    ],
  },
});

beforeEach(() => {
  calls = [];
  state = idle("sqlite");
  routes = {
    "GET /api/database/migration": () => ({ data: state }),
    "GET /api/config": () => ({ data: { values: [] } }),
  };
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
      calls.push({ method, path, body });
      const route = routes[`${method} ${path}`];
      const { status = 200, data } = route ? route(body) : { status: 404, data: { error: "not found" } };
      return Promise.resolve({ ok: status < 400, status, headers: new Headers(), json: () => Promise.resolve(data) });
    }),
  );
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function renderAs(user: User) {
  return render(
    <SessionContext.Provider value={{ user, signOut: () => Promise.resolve(), expired: vi.fn() }}>
      <DatabaseTab />
    </SessionContext.Provider>,
  );
}

async function confirm(user: ReturnType<typeof userEvent.setup>, label: string) {
  await user.click(screen.getByRole("button", { name: label }));
  await user.click(within(screen.getByRole("group", { name: label })).getByRole("button", { name: label }));
}

describe("Settings → Database, moving to the other database", () => {
  it("is not shown without storage.migrate", async () => {
    renderAs(viewer);
    await screen.findByText("Database check");
    expect(screen.queryByText("Move to the other database")).toBeNull();
    expect(calls.some((c) => c.path === "/api/database/migration")).toBe(false);
  });

  it("checks a PostgreSQL target, copies, verifies and prepares the switch", async () => {
    routes["POST /api/database/migration/check"] = () => ({
      data: {
        checks: [
          { id: "target", state: "ok", detail: "PostgreSQL 16 answers" },
          { id: "disk_space", state: "warn", detail: "little space" },
        ],
      },
    });
    routes["POST /api/database/migration"] = () => {
      state = { ...state, phase: "running", maintenance: true, actor: "ana", progress: { table: "users", index: 1, tables: 20, rows: 2 } };
      return { status: 202, data: state };
    };
    routes["POST /api/database/migration/switch"] = () => {
      state = { ...verified(), phase: "switch_prepared", switch_command: "sudo regulus db switch" };
      return { data: state };
    };
    const user = userEvent.setup();
    renderAs(admin);

    expect(await screen.findByText(/Copies all the hub's data to PostgreSQL/)).toBeInTheDocument();
    expect(screen.getByText(/secret.key and the certificate authority stay/)).toBeInTheDocument();
    await user.type(screen.getByLabelText("Host"), "db.lan");
    await user.type(screen.getByLabelText("Password"), "s3cret");
    await user.click(screen.getByRole("button", { name: "Run the checks" }));

    expect(await screen.findByText("PostgreSQL 16 answers")).toBeInTheDocument();
    expect(screen.getByText("Target")).toBeInTheDocument();
    expect(screen.getByText("warning")).toBeInTheDocument();
    const check = calls.find((c) => c.path === "/api/database/migration/check");
    expect(check?.body).toMatchObject({ target: { type: "postgres", host: "db.lan", port: 5432, user: "regulus", password: "s3cret" } });

    await confirm(user, "Copy and verify");
    expect(await screen.findByText(/Copying table 1 of 20 \(users\)/)).toBeInTheDocument();
    expect(calls.find((c) => c.method === "POST" && c.path === "/api/database/migration")?.body).toMatchObject({ target: { type: "postgres", password: "s3cret" } });

    // The page follows the copy until it is verified.
    state = verified();
    expect(await screen.findByText(/Copied and verified: 42 rows in 2 tables/, undefined, { timeout: 3000 })).toBeInTheDocument();

    await confirm(user, "Prepare the switch");
    expect(await screen.findByText("sudo regulus db switch")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Copy the command" })).toBeInTheDocument();
    // The password is never shown again, nor sent back by the hub.
    expect(screen.queryByDisplayValue("s3cret")).toBeNull();
  });

  it("moves PostgreSQL to SQLite with the old file renamed, and cancels", async () => {
    state = idle("postgres");
    routes["POST /api/database/migration"] = () => {
      state = verified();
      return { status: 202, data: state };
    };
    routes["POST /api/database/migration/cancel"] = () => {
      state = idle("postgres");
      return { data: state };
    };
    const user = userEvent.setup();
    renderAs(admin);
    expect(await screen.findByText(/Copies all the hub's data to SQLite/)).toBeInTheDocument();
    expect(screen.queryByLabelText("Host")).toBeNull();
    await user.click(screen.getByRole("switch"));
    await confirm(user, "Copy and verify");
    expect(calls.find((c) => c.method === "POST" && c.path === "/api/database/migration")?.body).toEqual({ target: { type: "sqlite" }, move_aside: true });
    expect(await screen.findByText(/Copied and verified/)).toBeInTheDocument();

    await confirm(user, "Cancel and leave maintenance");
    expect(await screen.findByRole("button", { name: "Run the checks" })).toBeInTheDocument();
    expect(screen.queryByText(/Copied and verified/)).toBeNull();
  });

  it("shows the checks that refused a start, and a failed copy", async () => {
    routes["POST /api/database/migration"] = () => ({ status: 409, data: { error: "some checks failed", code: "migration_checks_failed" } });
    routes["POST /api/database/migration/check"] = () => ({ data: { checks: [{ id: "target_empty", state: "fail", detail: "the target already has Regulus tables" }] } });
    const user = userEvent.setup();
    renderAs(admin);
    await screen.findByText("Move to the other database");
    await confirm(user, "Copy and verify");
    expect(await screen.findByText("the target already has Regulus tables")).toBeInTheDocument();
    expect(screen.getByText("Target is empty")).toBeInTheDocument();
  });

  it("speaks Italian", async () => {
    vi.spyOn(navigator, "language", "get").mockReturnValue("it-IT");
    state = { ...idle("sqlite"), phase: "failed", error: "connection refused" };
    renderAs(admin);
    expect(await screen.findByText("Passa all'altro database")).toBeInTheDocument();
    expect(screen.getByText(/La copia non è riuscita/)).toBeInTheDocument();
  });
});
