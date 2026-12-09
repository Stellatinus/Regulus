import { render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Agent } from "../api";
import { LanguageProvider } from "../i18n";
import { registry } from "./index";
import { MeshHealthWidget } from "./MeshHealthWidget";

const agent = (id: string, over: Partial<Agent> = {}): Agent => ({ id, hostname: id, status: "connected", compatibility: "current", ...over }) as Agent;

function mock(agents: Agent[] | number, updates: Record<string, unknown> | number) {
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string) => {
      const body = url.startsWith("/api/agents") ? agents : updates;
      const status = typeof body === "number" ? body : 200;
      return Promise.resolve({ ok: status < 400, status, headers: new Headers(), json: () => Promise.resolve(typeof body === "number" ? { error: "x" } : body) });
    }),
  );
}

const show = () =>
  render(
    <LanguageProvider>
      <MeshHealthWidget />
    </LanguageProvider>,
  );

afterEach(() => vi.unstubAllGlobals());

describe("Mesh health widget", () => {
  it("shows nodes online out of all and the updates waiting", async () => {
    mock([agent("local"), agent("a"), agent("b", { status: "offline" }), agent("c", { compatibility: "behind" }), agent("gone", { status: "revoked" })], { update_available: true });
    show();
    expect(await screen.findByLabelText("3 of 4 nodes online")).toHaveTextContent("3 / 4");
    // One node behind the hub, plus a newer release for the hub itself.
    await waitFor(() => expect(screen.getByText("Updates available").previousSibling).toHaveTextContent("2"));
  });

  it("shows a dash, not zero, for what could not be read", async () => {
    mock(500, 500);
    show();
    await waitFor(() => expect(screen.getAllByText("–")).toHaveLength(2));
  });

  it("is registered (offered in the picker, not forced into an existing layout), and opens Updates; every built-in widget declares its own link", () => {
    const def = registry.get("mesh");
    expect(def).toBeDefined();
    expect(def?.inDefaultLayout).toBeFalsy();
    expect(def?.openHref).toBe("#/updates");
    for (const w of registry.list()) expect(w.openHref, w.id).toBeTruthy();
  });
});
