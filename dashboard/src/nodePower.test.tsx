import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Agent, NodePower } from "./api";
import { LanguageProvider } from "./i18n";
import { PowerButtons } from "./NodePower";
import { statusLabel } from "./AgentList";

const now = new Date().toISOString();
const node: Agent = {
  id: "web1",
  name: "Web",
  version: "0.7.0",
  status: "connected",
  connected_at: now,
  last_heartbeat: now,
  metrics_at: now,
  uptime_seconds: 10,
};

type Call = { path: string; method: string; body?: string };
let calls: Call[] = [];

function mockHub(power: NodePower, post: { status: number; body: unknown } = { status: 202, body: { action: "x", state: "y" } }) {
  calls = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      calls.push({ path, method, body: init?.body as string | undefined });
      const res = method === "GET" ? { status: 200, body: power } : post;
      return Promise.resolve({
        ok: res.status < 400,
        status: res.status,
        headers: new Headers(),
        json: () => Promise.resolve(res.body),
        text: () => Promise.resolve(JSON.stringify(res.body)),
      });
    }),
  );
}

const show = (agent: Agent, onChanged = vi.fn()) =>
  render(
    <LanguageProvider>
      <PowerButtons agent={agent} onChanged={onChanged} />
    </LanguageProvider>,
  );

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("restart and shut down buttons (#705)", () => {
  it("are disabled, with the reason, for a node that is not connected (UX-3)", () => {
    mockHub({ available: true });
    show({ ...node, status: "offline" });
    expect(screen.getByRole("button", { name: "Restart the server" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Shut down the server" })).toBeDisabled();
    expect(screen.getByText(/works again when it reconnects/)).toBeInTheDocument();
    expect(calls).toHaveLength(0);
  });

  it("are not drawn for a revoked node", () => {
    mockHub({ available: true });
    show({ ...node, status: "revoked" });
    expect(screen.queryByRole("button", { name: "Restart the server" })).toBeNull();
  });

  it("are disabled, with the reason, when the node cannot take them", async () => {
    mockHub({ available: false, reason: "no_helper" });
    show(node);
    const restart = await screen.findByRole("button", { name: "Restart the server" });
    await waitFor(() => expect(restart).toBeDisabled());
    expect(restart).toHaveAttribute("title", "The power helper is not installed on this server yet.");
  });

  it("a restart asks first and sends nothing until confirmed", async () => {
    mockHub({ available: true });
    const changed = vi.fn();
    show(node, changed);
    const restart = await screen.findByRole("button", { name: "Restart the server" });
    await waitFor(() => expect(restart).toBeEnabled());
    await userEvent.click(restart);
    expect(await screen.findByRole("alertdialog", { name: "Restart Web?" })).toBeInTheDocument();
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(0);
    await userEvent.click(screen.getByRole("button", { name: "Restart" }));
    await waitFor(() => expect(changed).toHaveBeenCalled());
    const post = calls.find((c) => c.method === "POST");
    expect(post?.path).toBe("/api/agents/web1/restart");
  });

  it("a shut down needs the name typed (case-insensitive)", async () => {
    mockHub({ available: true });
    show(node);
    const off = await screen.findByRole("button", { name: "Shut down the server" });
    await waitFor(() => expect(off).toBeEnabled());
    await userEvent.click(off);
    const confirm = await screen.findByRole("button", { name: "Shut down" });
    expect(confirm).toBeDisabled();
    const input = screen.getByLabelText(/Type the server's name/);
    expect(screen.getByText(/Type the server's name, Web, to confirm/)).toHaveClass("form-label-preserve");
    await userEvent.type(input, "Wrong");
    expect(confirm).toBeDisabled();
    await userEvent.clear(input);
    await userEvent.type(input, "WEB");
    expect(confirm).toBeEnabled();
    await userEvent.click(confirm);
    await waitFor(() => expect(calls.some((c) => c.method === "POST")).toBe(true));
    const post = calls.find((c) => c.method === "POST");
    expect(post?.path).toBe("/api/agents/web1/shutdown");
    expect(JSON.parse(post?.body ?? "{}")).toEqual({ confirm_name: "WEB", confirm_hub: false });
  });

  it("the hub's own server needs a second confirmation", async () => {
    mockHub({ available: true, is_hub: true });
    show({ ...node, id: "local", name: "Hub" });
    const restart = await screen.findByRole("button", { name: "Restart the server" });
    await waitFor(() => expect(restart).toBeEnabled());
    await userEvent.click(restart);
    const confirm = await screen.findByRole("button", { name: "Restart" });
    expect(confirm).toBeDisabled();
    await userEvent.click(screen.getByRole("checkbox"));
    expect(confirm).toBeEnabled();
    await userEvent.click(confirm);
    await waitFor(() => expect(calls.some((c) => c.method === "POST")).toBe(true));
    expect(JSON.parse(calls.find((c) => c.method === "POST")?.body ?? "{}")).toEqual({ confirm_hub: true });
  });

  it("shows why a restart is needed, the window and the apps", async () => {
    mockHub({
      available: true,
      reboot_required: true,
      window: { start: "03:00", end: "05:00", open: false },
      apps: [{ id: "plex", title: "Plex", status: "running" }],
      apps_reported: true,
    });
    show(node);
    expect(await screen.findByText("Restart required")).toBeInTheDocument();
    const restart = await screen.findByRole("button", { name: "Restart the server" });
    await waitFor(() => expect(restart).toBeEnabled());
    await userEvent.click(restart);
    expect(await screen.findByText(/outside the maintenance window/)).toBeInTheDocument();
    expect(screen.getByText("Plex")).toBeInTheDocument();
  });

  it("another restart disables only Restart", async () => {
    mockHub({ available: true, restart_blocked: "another_restart" });
    show(node);
    const restart = await screen.findByRole("button", { name: "Restart the server" });
    await waitFor(() => expect(restart).toBeDisabled());
    expect(restart).toHaveAttribute("title", "Another server is restarting: one server at a time.");
    expect(screen.getByRole("button", { name: "Shut down the server" })).toBeEnabled();
  });

  it("shows the hub's refusal in the dialog", async () => {
    mockHub({ available: true }, { status: 409, body: { error: "x", code: "power_busy" } });
    show(node);
    const restart = await screen.findByRole("button", { name: "Restart the server" });
    await waitFor(() => expect(restart).toBeEnabled());
    await userEvent.click(restart);
    await userEvent.click(await screen.findByRole("button", { name: "Restart" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("A restart or shutdown is already in progress on this server.");
  });
});

describe("the state of a stop that was asked for", () => {
  const t = (k: string) => k;
  it("replaces the plain status", () => {
    expect(statusLabel({ ...node, status: "offline", power_state: "off" }, t as never)).toBe("nodes.power.state.off");
    expect(statusLabel({ ...node, status: "offline" }, t as never)).not.toContain("nodes.power");
  });
});

describe("switch on a server that is off (#706)", () => {
  const off: Agent = { ...node, status: "offline", power_state: "off" };

  it("is not offered to a server that is not off", () => {
    mockHub({ available: true });
    show({ ...node, status: "offline", power_state: "not_heard" });
    expect(screen.queryByRole("button", { name: "Switch on" })).toBeNull();
  });

  it("is disabled with the reason when nothing can send the packet (UX-3)", async () => {
    mockHub({ available: false, reason: "offline", wake: { available: false, reason: "no_neighbour" } });
    show(off);
    expect(await screen.findByText(/no connected server on the same network/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Switch on" })).toBeDisabled();
  });

  it("asks first, without the warnings of a stop", async () => {
    mockHub({ available: false, reason: "offline", wake: { available: true }, apps_reported: false });
    show(off);
    const button = screen.getByRole("button", { name: "Switch on" });
    await waitFor(() => expect(button).toBeEnabled());
    await userEvent.click(button);
    expect(screen.queryByText(/apps on this server are not reported/)).toBeNull();
    const dialog = screen.getByRole("alertdialog");
    await userEvent.click(within(dialog).getByRole("button", { name: "Switch on" }));
    await waitFor(() => expect(calls.find((c) => c.method === "POST")?.path).toBe("/api/agents/web1/wake"));
  });
});
