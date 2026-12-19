import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Agent } from "../api";
import { LanguageProvider } from "../i18n";
import { EditNode } from "./EditNode";

const now = new Date().toISOString();
const revoked: Agent = { id: "agent-1", name: "Web 1", version: "0.7.0", status: "revoked", hostname: "web1.lan", connected_at: now, last_heartbeat: now, metrics_at: now, uptime_seconds: 10 };

type Call = { path: string; method: string; body?: string };
let calls: Call[] = [];

function mockHub(post: { status: number; body: unknown } = { status: 204, body: undefined }) {
  calls = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      calls.push({ path, method: init?.method ?? "GET", body: init?.body as string | undefined });
      return Promise.resolve({
        ok: post.status < 400,
        status: post.status,
        headers: new Headers(),
        json: () => Promise.resolve(post.body),
        text: () => Promise.resolve(post.body === undefined ? "" : JSON.stringify(post.body)),
      });
    }),
  );
}

const show = (agent: Agent, onSaved = vi.fn(), onClose = vi.fn(), canManage = true, canForget = true) =>
  render(
    <LanguageProvider>
      <EditNode agent={agent} canManage={canManage} canForget={canForget} onClose={onClose} onSaved={onSaved} />
    </LanguageProvider>,
  );

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("forgetting a revoked server (#652)", () => {
  it("is offered for a revoked server, not for one that is not revoked", () => {
    show(revoked);
    expect(screen.getByRole("button", { name: "Forget this server" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Revoke this server" })).toBeNull();
    cleanup();
    show({ ...revoked, status: "offline" });
    expect(screen.queryByRole("button", { name: "Forget this server" })).toBeNull();
    expect(screen.getByRole("button", { name: "Revoke this server" })).toBeTruthy();
  });

  it("is not offered to someone without servers.forget, even if they have servers.manage", () => {
    show(revoked, vi.fn(), vi.fn(), true, false);
    expect(screen.queryByRole("button", { name: "Forget this server" })).toBeNull();
  });

  it("needs the server's name typed before it sends anything", async () => {
    mockHub();
    const onSaved = vi.fn();
    show(revoked, onSaved);
    await userEvent.click(screen.getByRole("button", { name: "Forget this server" }));
    const yes = await screen.findByRole("button", { name: "Forget the server" });
    expect((yes as HTMLButtonElement).disabled).toBe(true);

    const box = screen.getByLabelText("Type the server's name, Web 1, to confirm");
    await userEvent.type(box, "Web");
    expect((yes as HTMLButtonElement).disabled).toBe(true);
    await userEvent.type(box, " 1");
    expect((yes as HTMLButtonElement).disabled).toBe(false);
    expect(calls).toHaveLength(0);

    await userEvent.click(yes);
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(calls).toEqual([{ path: "/api/agents/agent-1/forget", method: "POST", body: JSON.stringify({ confirm_name: "Web 1" }) }]);
  });

  it("shows the hub's refusal in the page's language and stays open", async () => {
    mockHub({ status: 409, body: { error: "only a revoked server can be forgotten: revoke it first", code: "agent_not_revoked" } });
    const onSaved = vi.fn();
    show(revoked, onSaved);
    await userEvent.click(screen.getByRole("button", { name: "Forget this server" }));
    await userEvent.type(await screen.findByLabelText("Type the server's name, Web 1, to confirm"), "web 1");
    await userEvent.click(screen.getByRole("button", { name: "Forget the server" }));
    expect(await screen.findByText("Only a revoked server can be forgotten: revoke it first.")).toBeTruthy();
    expect(onSaved).not.toHaveBeenCalled();
  });
});
