import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Dashboard } from "./Dashboard";
import type { User } from "./api";
import type { DashboardLayout } from "./layout";
import { SessionContext } from "./session";
import { WidgetRegistry } from "./widgets/registry";

function note() {
  return <p>note body</p>;
}

function boom(): never {
  throw new Error("kaput");
}

function makeRegistry() {
  const r = new WidgetRegistry();
  r.register({ id: "note", title: "Note", description: "A note.", defaultSize: { w: 6, h: 2 }, inDefaultLayout: true, component: note });
  r.register({ id: "boom", title: "Boom", description: "Always fails.", defaultSize: { w: 6, h: 2 }, component: boom });
  return r;
}

const operator: User = {
  username: "olivia",
  role: "operator",
  permissions: ["layout.edit", "servers.read"],
  created_at: "",
  disabled: false,
  two_factor: false,
};

function renderDashboard(user: User = operator) {
  return render(
    <SessionContext.Provider value={{ user, signOut: () => Promise.resolve(), expired: vi.fn() }}>
      <Dashboard registry={makeRegistry()} saveDelayMs={0} />
    </SessionContext.Provider>,
  );
}

interface Hub {
  saved: unknown[];
  stored: unknown;
  getStatus: number;
  putStatus: number;
}

function mockHub(init: Partial<Hub> = {}): Hub {
  const hub: Hub = { saved: [], stored: null, getStatus: 200, putStatus: 204, ...init };
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, req?: RequestInit) => {
      const reply = (status: number, data?: unknown) =>
        Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data) });
      if (path !== "/api/layout") return reply(404, { error: "not found" });
      if (req?.method === "PUT") {
        hub.saved.push((JSON.parse(req.body as string) as { layout: unknown }).layout);
        return reply(hub.putStatus);
      }
      if (hub.getStatus >= 400) return reply(hub.getStatus, { error: "boom" });
      return reply(200, { layout: hub.stored, updated_at: null });
    }),
  );
  return hub;
}

const stored: DashboardLayout = {
  version: 1,
  widgets: [
    { i: "n1", type: "note", x: 0, y: 0, w: 6, h: 2 },
    { i: "b1", type: "boom", x: 6, y: 0, w: 6, h: 2 },
    { i: "g1", type: "gone", x: 0, y: 2, w: 6, h: 2 },
  ],
};

beforeEach(() => {
  vi.spyOn(console, "error").mockImplementation(() => undefined); // the error boundary logs
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("Dashboard", () => {
  it("does not offer to customize without layout.edit", async () => {
    mockHub({ stored });
    renderDashboard({ ...operator, role: "viewer", permissions: ["servers.read"] });
    expect(await screen.findByText("note body")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Customize" })).not.toBeInTheDocument();
  });

  it("shows the default layout to a user who never saved one", async () => {
    mockHub();
    renderDashboard();
    expect(await screen.findByRole("article", { name: "Note" })).toBeInTheDocument();
    expect(screen.getByText("note body")).toBeInTheDocument();
    expect(screen.queryByRole("article", { name: "Boom" })).not.toBeInTheDocument();
  });

  it("shows the saved layout, isolates a failing widget and flags an unknown one", async () => {
    mockHub({ stored });
    renderDashboard();

    expect(await screen.findByText("note body")).toBeInTheDocument();
    expect(await screen.findByText(/This widget failed: kaput/)).toBeInTheDocument();
    expect(screen.getByRole("article", { name: "Unavailable widget" })).toHaveTextContent("gone");
  });

  it("falls back to the default layout when the stored one is invalid", async () => {
    mockHub({ stored: { version: 99 } });
    renderDashboard();
    expect(await screen.findByText("note body")).toBeInTheDocument();
  });

  it("greets the user and draws each widget as a bento card (V4)", async () => {
    mockHub({ stored: { version: 1, widgets: [stored.widgets[0]] } });
    renderDashboard();
    expect(await screen.findByRole("heading", { name: "Welcome back, olivia" })).toBeInTheDocument();
    const card = screen.getByRole("article", { name: "Note" });
    expect(card).toHaveClass("bento-card", "bento-span-6");
    expect(card).toHaveTextContent("note body");
  });

  it("adds a widget and saves the layout", async () => {
    const hub = mockHub({ stored: { version: 1, widgets: [] } });
    const user = userEvent.setup();
    renderDashboard();

    expect(await screen.findByText(/dashboard is empty/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Customize" }));
    expect(screen.getByRole("group", { name: "Available widgets" })).toHaveTextContent("Always fails.");
    await user.click(screen.getByRole("switch", { name: "Note" }));

    expect(await screen.findByText("note body")).toBeInTheDocument();
    await waitFor(() => expect(hub.saved).toHaveLength(1));
    const saved = hub.saved[0] as DashboardLayout;
    expect(saved).toMatchObject({ version: 1, widgets: [{ type: "note", x: 0, y: 0, w: 6, h: 2 }] });
    expect(await screen.findByText("Saved")).toBeInTheDocument();
  });

  it("removes a widget and saves", async () => {
    const hub = mockHub({ stored: { version: 1, widgets: [stored.widgets[0]] } });
    const user = userEvent.setup();
    renderDashboard();

    await screen.findByText("note body");
    await user.click(screen.getByRole("button", { name: "Customize" }));
    expect(screen.getByRole("switch", { name: "Note" })).toBeChecked();
    await user.click(screen.getByRole("switch", { name: "Note" }));

    expect(await screen.findByText(/dashboard is empty/)).toBeInTheDocument();
    await waitFor(() => expect(hub.saved).toEqual([{ version: 1, widgets: [] }]));
  });

  it("resets to the default layout after a confirmation", async () => {
    const hub = mockHub({ stored: { version: 1, widgets: [] } });
    const user = userEvent.setup();
    renderDashboard();

    await screen.findByText(/dashboard is empty/);
    await user.click(screen.getByRole("button", { name: "Customize" }));
    await user.click(screen.getByRole("button", { name: "Reset to default" }));
    expect(hub.saved).toHaveLength(0); // nothing happens before the confirmation
    await user.click(screen.getByRole("button", { name: "Yes, reset" }));

    expect(await screen.findByText("note body")).toBeInTheDocument();
    await waitFor(() => expect(hub.saved).toHaveLength(1));
  });

  it("reports a layout that could not be saved", async () => {
    mockHub({ stored: { version: 1, widgets: [] }, putStatus: 500 });
    const user = userEvent.setup();
    renderDashboard();

    await screen.findByText(/dashboard is empty/);
    await user.click(screen.getByRole("button", { name: "Customize" }));
    await user.click(screen.getByRole("switch", { name: "Note" }));
    expect(await screen.findByText("Could not save the layout")).toBeInTheDocument();
  });

  it("shows an error when the layout cannot be loaded", async () => {
    mockHub({ getStatus: 500 });
    renderDashboard();
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not load the dashboard");
  });

  describe("moving a card (#875)", () => {
    const two: DashboardLayout = {
      version: 1,
      widgets: [
        { i: "n1", type: "note", x: 0, y: 0, w: 6, h: 2 },
        { i: "n2", type: "note", x: 6, y: 0, w: 6, h: 2 },
        { i: "n3", type: "note", x: 0, y: 2, w: 6, h: 2 },
      ],
    };
    const titles = () => screen.getAllByRole("article").map((a) => a.getAttribute("aria-label"));

    it("has no move buttons without layout.edit", async () => {
      mockHub({ stored: two });
      renderDashboard({ ...operator, role: "viewer", permissions: ["servers.read"] });
      await screen.findAllByRole("article");
      expect(screen.queryByRole("button", { name: /Move Note/ })).not.toBeInTheDocument();
    });

    it("disables the button that has nowhere to go", async () => {
      mockHub({ stored: two });
      renderDashboard();
      const earlier = await screen.findAllByRole("button", { name: "Move Note earlier" });
      const later = screen.getAllByRole("button", { name: "Move Note later" });
      expect(earlier[0]).toBeDisabled();
      expect(earlier[1]).toBeEnabled();
      expect(later[2]).toBeDisabled();
    });

    it("moves a card, saves the order, says where it went and keeps the focus on its button", async () => {
      const hub = mockHub({ stored: two });
      const user = userEvent.setup();
      renderDashboard();
      const later = await screen.findAllByRole("button", { name: "Move Note later" });
      await user.click(later[0]);

      await waitFor(() => expect(hub.saved).toHaveLength(1));
      const saved = hub.saved[0] as DashboardLayout;
      const order = [...saved.widgets].sort((a, b) => a.y - b.y || a.x - b.x).map((w) => w.i);
      expect(order).toEqual(["n2", "n1", "n3"]);
      expect(await screen.findByText("Note moved to position 2 of 3")).toBeInTheDocument();
      expect(screen.getAllByRole("button", { name: "Move Note later" })[1]).toHaveFocus();
    });

    it("hands the focus to the other button when the card reaches the end", async () => {
      mockHub({ stored: two });
      const user = userEvent.setup();
      renderDashboard();
      const later = await screen.findAllByRole("button", { name: "Move Note later" });
      await user.click(later[1]); // n2 goes to the end
      expect(screen.getAllByRole("button", { name: "Move Note later" })[2]).toBeDisabled();
      expect(screen.getAllByRole("button", { name: "Move Note earlier" })[2]).toHaveFocus();
      expect(titles()).toHaveLength(3);
    });

    it("shows the order that was saved", async () => {
      mockHub({
        stored: {
          version: 1,
          widgets: [
            { i: "g1", type: "gone", x: 0, y: 0, w: 6, h: 2 },
            { i: "n1", type: "note", x: 6, y: 0, w: 6, h: 2 },
          ],
        },
      });
      renderDashboard();
      await screen.findAllByRole("article");
      expect(titles()).toEqual(["Unavailable widget", "Note"]);
    });
  });
});
