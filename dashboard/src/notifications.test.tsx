import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { AlertChannel, User } from "./api";
import { NotificationsSettings } from "./NotificationsSettings";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS } from "./test-users";

const now = new Date().toISOString();
const admin: User = { username: "ana", role: "admin", permissions: ADMIN_PERMISSIONS, created_at: now, disabled: false, two_factor: false };
const viewer: User = { ...admin, username: "vic", role: "viewer", permissions: ["servers.read"] };

function mockHub(channels: AlertChannel[], calls: { method: string; path: string; body?: unknown }[]) {
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = typeof init?.body === "string" ? (JSON.parse(init.body) as unknown) : undefined;
      calls.push({ method, path, body });
      let data: unknown = {};
      let status = 200;
      if (method === "GET") data = channels;
      if (method === "POST" && path === "/api/alerts/channels") {
        status = 201;
        data = { id: 9, name: "phone", kind: "ntfy", enabled: true, events: ["alerts"], language: "en", ntfy: { server: "https://ntfy.example.org", minimal: false, topic_set: true, token_set: false }, generated_topic: "regulus-SECRETTOPIC1234" };
        channels.push(data as AlertChannel);
      }
      return Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data) });
    }),
  );
}

function renderAs(user: User) {
  return render(
    <SessionContext.Provider value={{ user, signOut: () => Promise.resolve(), expired: vi.fn() }}>
      <NotificationsSettings />
    </SessionContext.Provider>,
  );
}

afterEach(() => vi.unstubAllGlobals());

describe("Notification channels in Settings (#727)", () => {
  it("lists the channels without any secret and sends a test", async () => {
    const calls: { method: string; path: string; body?: unknown }[] = [];
    mockHub(
      [{ id: 1, name: "phone", kind: "ntfy", enabled: true, events: ["alerts"], language: "en", ntfy: { server: "https://ntfy.example.org", minimal: true, topic_set: true, token_set: true } }],
      calls,
    );
    renderAs(admin);
    expect(await screen.findByText("phone")).toBeInTheDocument();
    expect(screen.getByText(/minimal text/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Send test" }));
    expect(await screen.findByRole("status")).toHaveTextContent("The test message was sent to phone");
    expect(calls.some((c) => c.method === "POST" && c.path === "/api/alerts/channels/1/test")).toBe(true);
  });

  it("adds an ntfy channel and shows the generated topic once", async () => {
    const calls: { method: string; path: string; body?: unknown }[] = [];
    mockHub([], calls);
    renderAs(admin);
    await screen.findByText("No channel yet.");
    await userEvent.click(screen.getByRole("button", { name: "Add an ntfy channel" }));
    // The first step: automatic is not available yet, custom is.
    expect(within(screen.getByRole("dialog")).getByRole("button", { name: "Automatic" })).toBeDisabled();
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Custom" }));
    const form = screen.getByRole("dialog");
    await userEvent.type(within(form).getByLabelText("Name"), "phone");
    const server = within(form).getByLabelText("ntfy server address (https)");
    await userEvent.clear(server);
    await userEvent.type(server, "https://ntfy.example.org");
    await userEvent.click(within(form).getByRole("button", { name: "Add channel" }));
    const topic = await screen.findByTestId("ntfy-topic-value");
    expect(topic).toHaveTextContent("regulus-SECRETTOPIC1234");
    const post = calls.find((c) => c.method === "POST");
    expect(post?.body).toMatchObject({ kind: "ntfy", name: "phone", ntfy: { server: "https://ntfy.example.org", minimal: false } });
    expect(JSON.stringify(post?.body)).not.toContain("topic");

    // Once the dialog is closed the topic is nowhere on the page.
    await userEvent.click(screen.getByRole("button", { name: "I have subscribed" }));
    await waitFor(() => expect(screen.queryByTestId("ntfy-topic-value")).toBeNull());
    expect(document.body.textContent).not.toContain("SECRETTOPIC1234");
  });

  it("takes alerts only by default and sends automations when the box is ticked (#1171)", async () => {
    const calls: { method: string; path: string; body?: unknown }[] = [];
    mockHub([], calls);
    renderAs(admin);
    await screen.findByText("No channel yet.");
    await userEvent.click(screen.getByRole("button", { name: "Add an ntfy channel" }));
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Custom" }));
    const form = screen.getByRole("dialog");
    expect(within(form).getByLabelText("Alerts")).toBeChecked();
    expect(within(form).getByLabelText("Automations (the notify action)")).not.toBeChecked();
    await userEvent.type(within(form).getByLabelText("Name"), "phone");
    const server = within(form).getByLabelText("ntfy server address (https)");
    await userEvent.clear(server);
    await userEvent.type(server, "https://ntfy.example.org");
    await userEvent.click(within(form).getByLabelText("Automations (the notify action)"));
    await userEvent.click(within(form).getByRole("button", { name: "Add channel" }));
    await screen.findByTestId("ntfy-topic-value");
    expect(calls.find((c) => c.method === "POST")?.body).toMatchObject({ events: ["alerts", "automations"] });
  });

  it("asks for a second step before it accepts an http address", async () => {
    const calls: { method: string; path: string; body?: unknown }[] = [];
    mockHub([], calls);
    renderAs(admin);
    await screen.findByText("No channel yet.");
    await userEvent.click(screen.getByRole("button", { name: "Add an ntfy channel" }));
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Custom" }));
    const form = screen.getByRole("dialog");
    await userEvent.type(within(form).getByLabelText("Name"), "lan");
    const server = within(form).getByLabelText("ntfy server address (https)");
    await userEvent.clear(server);
    await userEvent.type(server, "http://ntfy.lan:8080");
    await userEvent.click(within(form).getByRole("button", { name: "Add channel" }));

    // Nothing is sent yet, and the button stays off until the word is typed.
    const confirm = screen.getByRole("dialog");
    expect(calls.some((c) => c.method === "POST")).toBe(false);
    const accept = within(confirm).getByRole("button", { name: "Accept the risk and add" });
    expect(accept).toBeDisabled();
    await userEvent.type(within(confirm).getByLabelText("To accept this risk type http"), "htt");
    expect(accept).toBeDisabled();
    await userEvent.type(within(confirm).getByLabelText("To accept this risk type http"), "p{Enter}");
    await screen.findByTestId("ntfy-topic-value");
    const post = calls.find((c) => c.method === "POST");
    expect(post?.body).toMatchObject({ kind: "ntfy", ntfy: { server: "http://ntfy.lan:8080", allow_http: true } });
  });

  it("does not let a person without the permission change anything", async () => {
    mockHub([], []);
    renderAs(viewer);
    await screen.findByText("No channel yet.");
    expect(screen.getByRole("button", { name: "Add an ntfy channel" })).toBeDisabled();
    expect(screen.getByText(/needs the permission to manage alerts/)).toBeInTheDocument();
  });
});
