import { act, cleanup, createEvent, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { setReauthHandler, type Agent, type QuickCommand } from "../../api";
import { CanvasAddon, FakeTerminalSocket, FitAddon, Terminal } from "../../fake-xterm";
import { LanguageProvider } from "../../i18n";
import { setTerminalSocketFactory } from "./terminalSocket";
import { TerminalsPart } from "./index";

vi.mock("@xterm/xterm", () => import("../../fake-xterm"));
vi.mock("@xterm/addon-fit", async () => ({ FitAddon: (await import("../../fake-xterm")).FitAddon }));
vi.mock("@xterm/addon-canvas", async () => ({ CanvasAddon: (await import("../../fake-xterm")).CanvasAddon }));
vi.mock("@xterm/xterm/css/xterm.css", () => ({}));

const agent = { id: "web1", name: "Web", hostname: "web1.lan", status: "connected" } as Agent;

const update: QuickCommand = { id: "q1", name: "Update system", steps: [{ command: "sudo apt update" }, { command: "sudo apt upgrade -y" }], stop_on_error: true, report_result: true };
const three: QuickCommand = { id: "q2", name: "Three", steps: [{ command: "one" }, { command: "two" }, { command: "three" }], stop_on_error: false, report_result: true };

interface Call {
  method: string;
  path: string;
  body?: unknown;
}
let calls: Call[];
let tickets: number;
let quick: QuickCommand[];
let ticketAnswer: () => Response;

const json = (data: unknown, status = 200) => new Response(JSON.stringify(data), { status, headers: { "Content-Type": "application/json" } });

let restoreSockets: () => void;
beforeEach(() => {
  calls = [];
  tickets = 0;
  quick = [update, three];
  ticketAnswer = () => json({ ticket: `T${++tickets}` });
  Terminal.reset();
  FakeTerminalSocket.reset();
  FitAddon.fits = 0;
  restoreSockets = setTerminalSocketFactory((url) => new FakeTerminalSocket(url));
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      calls.push({ method, path, body: init?.body ? JSON.parse(init.body as string) : undefined });
      if (path === "/api/me/quick-commands" && method === "GET") return Promise.resolve(json({ commands: quick }));
      if (path === "/api/me/quick-commands" && method === "PUT") {
        quick = (JSON.parse(init?.body as string) as { commands: QuickCommand[] }).commands;
        return Promise.resolve(json({ commands: quick }));
      }
      if (path === "/api/agents/web1/terminal/ticket") return Promise.resolve(ticketAnswer());
      return Promise.resolve(json({}, 404));
    }),
  );
});

afterEach(() => {
  cleanup();
  restoreSockets();
  setReauthHandler(() => Promise.resolve(false))();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

const ui = () => (
  <LanguageProvider>
    <TerminalsPart agent={agent} />
  </LanguageProvider>
);

async function openFirst() {
  const view = render(ui());
  await waitFor(() => expect(FakeTerminalSocket.instances).toHaveLength(1));
  act(() => FakeTerminalSocket.last.open());
  await waitFor(() => expect(document.querySelector('[data-state="live"]')).not.toBeNull());
  return view;
}

// Adds a terminal with the + button and opens its socket.
async function addLive(user: ReturnType<typeof userEvent.setup>) {
  const before = FakeTerminalSocket.instances.length;
  await user.click(screen.getByRole("button", { name: /^(New terminal|Nuovo terminale)$/ }));
  await waitFor(() => expect(FakeTerminalSocket.instances).toHaveLength(before + 1));
  act(() => FakeTerminalSocket.last.open());
}

const panes = (root: ParentNode = document) => Array.from(root.querySelectorAll<HTMLElement>(".term-pane"));
const shown = () => panes().filter((p) => !p.hidden).map((p) => p.dataset.terminal);
const tab = (name: string) => screen.getByRole("tab", { name });
const tabBox = (name: string) => tab(name).closest(".term-tab") as HTMLElement;
const order = () => screen.getAllByRole("tab").map((t) => t.textContent);
const drag = { dataTransfer: { setData: vi.fn(), effectAllowed: "" } };
// jsdom has no DragEvent, so the position of the pointer is put on the event by hand.
function dragOverAt(el: Element, clientX: number) {
  const event = createEvent.dragOver(el, drag);
  Object.defineProperty(event, "clientX", { value: clientX });
  fireEvent(el, event);
}

describe("one terminal: a real session", () => {
  it("opens at once on a new node: step-up through the ticket request, then the socket with the size, in states", async () => {
    render(ui());
    expect(screen.getByText("Confirming…")).toBeInTheDocument();
    await waitFor(() => expect(FakeTerminalSocket.instances).toHaveLength(1));
    expect(calls.filter((c) => c.path.endsWith("/terminal/ticket")).map((c) => c.method)).toEqual(["POST"]);
    expect(FakeTerminalSocket.last.url).toBe(`ws://${window.location.host}/api/agents/web1/terminal?ticket=T1&cols=80&rows=24`);
    expect(FakeTerminalSocket.last.binaryType).toBe("arraybuffer");
    expect(screen.getByText("Connecting…")).toBeInTheDocument();
    act(() => FakeTerminalSocket.last.open());
    expect(await screen.findByText("Live")).toBeInTheDocument();
    // The bar names the terminal, not the connection.
    expect(within(screen.getByRole("region", { name: "Terminal Terminal 1" })).getByText("Terminal 1", { selector: ".ssh-target" })).toBeInTheDocument();
    expect(screen.queryByText(/mTLS tunnel/)).not.toBeInTheDocument();
  });

  it("asks the step-up first: a refused ticket opens the password dialog's handler and is repeated", async () => {
    const answers = [json({ error: "confirm", code: "reauth_required" }, 403)];
    ticketAnswer = () => answers.shift() ?? json({ ticket: "T9" });
    const handler = vi.fn(() => Promise.resolve(true));
    setReauthHandler(handler);
    render(ui());
    await waitFor(() => expect(FakeTerminalSocket.instances).toHaveLength(1));
    expect(handler).toHaveBeenCalledTimes(1);
    expect(FakeTerminalSocket.last.url).toContain("ticket=T9");
  });

  it("says why it could not open when the step-up is cancelled or the ticket is refused", async () => {
    ticketAnswer = () => json({ error: "no terminal for you", code: "x_denied" }, 403);
    render(ui());
    expect(await screen.findByText("Session closed")).toBeInTheDocument();
    expect(screen.getByText("Could not open the session: no terminal for you")).toBeInTheDocument();
    expect(FakeTerminalSocket.instances).toHaveLength(0);
    ticketAnswer = () => json({ ticket: "OK" });
    await userEvent.click(screen.getByRole("button", { name: "Open again" }));
    await waitFor(() => expect(FakeTerminalSocket.instances).toHaveLength(1));
  });

  it("configures xterm: 5000 lines of scrollback, canvas renderer, fit, no clipboard writes by OSC 52", async () => {
    await openFirst();
    const term = Terminal.instances[0];
    expect(term.options.scrollback).toBe(5000);
    expect(term.loaded.some((a) => a instanceof FitAddon)).toBe(true);
    expect(term.loaded.some((a) => a instanceof CanvasAddon)).toBe(true);
    // The OSC 52 handler swallows the sequence, so nothing reaches the clipboard.
    expect(term.osc(52, "c;SGVsbG8=")).toBe(true);
  });

  it("writes what the hub sends and sends what is typed, as binary frames, and the size as a text frame", async () => {
    await openFirst();
    const ws = FakeTerminalSocket.last;
    const term = Terminal.instances[0];
    ws.bytes("héllo ✓");
    expect(term.text()).toBe("héllo ✓");
    term.type("ls -l\r");
    expect(ws.typed()).toBe("ls -l\r");
    expect(ws.sent[0]).toBeInstanceOf(Uint8Array);
    term.resize(120, 30);
    expect(ws.frames()).toEqual([{ type: "resize", cols: 120, rows: 30 }]);
  });

  it("does not send keystrokes before the session is live", async () => {
    render(ui());
    await waitFor(() => expect(FakeTerminalSocket.instances).toHaveLength(1));
    Terminal.instances[0].type("whoami\r");
    expect(FakeTerminalSocket.last.sent).toEqual([]);
  });

  it("shows the reason the hub gives when it closes, and opens again with a new ticket", async () => {
    await openFirst();
    FakeTerminalSocket.last.bytes("old output");
    act(() => FakeTerminalSocket.last.closedByHub("idle_timeout"));
    expect(await screen.findByText("Session closed")).toBeInTheDocument();
    expect(screen.getByText("The session was idle for too long.")).toBeInTheDocument();
    expect(screen.getByText("Closed")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Open again" }));
    await waitFor(() => expect(FakeTerminalSocket.instances).toHaveLength(2));
    expect(FakeTerminalSocket.last.url).toContain("ticket=T2");
    expect(Terminal.instances).toHaveLength(1);
    expect(Terminal.instances[0].resets).toBe(2); // once per opening
    act(() => FakeTerminalSocket.last.open());
    expect(await screen.findByText("Live")).toBeInTheDocument();
  });

  it("says the connection was lost when it drops without a word, and names a reason it does not know", async () => {
    await openFirst();
    act(() => FakeTerminalSocket.last.drop());
    expect(await screen.findByText("The connection was lost.")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Open again" }));
    await waitFor(() => expect(FakeTerminalSocket.instances).toHaveLength(2));
    act(() => FakeTerminalSocket.last.open());
    act(() => FakeTerminalSocket.last.closedByHub("something_new"));
    expect(await screen.findByText("Closed by the hub (something_new).")).toBeInTheDocument();
  });

  it("closes the socket when the terminal is closed", async () => {
    await openFirst();
    const ws = FakeTerminalSocket.last;
    await userEvent.click(screen.getByRole("button", { name: "Close Terminal 1" }));
    expect(ws.closed).toBe(true);
    expect(Terminal.instances[0].disposed).toBe(true);
    expect(screen.getByText("No terminal is open.")).toBeInTheDocument();
    await userEvent.click(within(screen.getByRole("status")).getByRole("button", { name: "New terminal" }));
    await waitFor(() => expect(FakeTerminalSocket.instances).toHaveLength(2));
  });
});

describe("identity before the tab, and the closed card (#700, #701, #704)", () => {
  it("makes no tab when the identity dialog is cancelled, and no error is shown", async () => {
    await openFirst();
    setReauthHandler(() => Promise.resolve(false));
    ticketAnswer = () => json({ error: "confirm", code: "reauth_required" }, 403);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "New terminal" }));
    await waitFor(() => expect(calls.filter((c) => c.path.endsWith("/terminal/ticket"))).toHaveLength(2));
    expect(screen.getAllByRole("tab")).toHaveLength(1);
    expect(screen.queryByRole("alert")).toBeNull();
    expect(FakeTerminalSocket.instances).toHaveLength(1);
  });

  it("makes the tab after the identity is confirmed and connects with that same ticket", async () => {
    await openFirst();
    const answers = [json({ error: "confirm", code: "reauth_required" }, 403)];
    ticketAnswer = () => answers.shift() ?? json({ ticket: "AFTER" });
    setReauthHandler(() => Promise.resolve(true));
    await userEvent.setup().click(screen.getByRole("button", { name: "New terminal" }));
    await waitFor(() => expect(FakeTerminalSocket.instances).toHaveLength(2));
    expect(FakeTerminalSocket.last.url).toContain("ticket=AFTER");
    expect(screen.getAllByRole("tab")).toHaveLength(2);
  });

  it("shows a refusal that is not a cancellation, still with no tab", async () => {
    await openFirst();
    ticketAnswer = () => json({ error: "ssh is off", code: "x_off" }, 409);
    await userEvent.setup().click(screen.getByRole("button", { name: "New terminal" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not open a new terminal: ssh is off");
    expect(screen.getAllByRole("tab")).toHaveLength(1);
  });

  it("says the identity was not confirmed on a tab whose step-up was cancelled, and it can be opened again", async () => {
    ticketAnswer = () => json({ error: "confirm", code: "reauth_required" }, 403);
    setReauthHandler(() => Promise.resolve(false));
    render(ui());
    expect(await screen.findByText("Your identity was not confirmed, so the terminal did not open.")).toBeInTheDocument();
    ticketAnswer = () => json({ ticket: "OK" });
    await userEvent.click(screen.getByRole("button", { name: "Open again" }));
    await waitFor(() => expect(FakeTerminalSocket.instances).toHaveLength(1));
  });

  it("puts the keyboard on Open again when the card appears, and makes the terminal underneath inert", async () => {
    await openFirst();
    expect(document.querySelector(".term-host")).not.toHaveAttribute("inert");
    act(() => FakeTerminalSocket.last.closedByHub("exit"));
    const again = await screen.findByRole("button", { name: "Open again" });
    expect(document.querySelector(".term-host")).toHaveAttribute("inert");
    expect(again).toHaveFocus();
  });

  it("explains parking on the button and the dock", async () => {
    await openFirst();
    const park = screen.getByRole("button", { name: "Move Terminal 1 to the dock" });
    expect(park.title).toMatch(/keeps running.*does not count toward the 4/);
    await userEvent.click(park);
    expect(screen.getByText("Dock").title).toMatch(/do not count toward the 4/);
  });
});

describe("the bar of tabs", () => {
  it("names terminals Terminal 1, Terminal 2... and shows two side by side by default", async () => {
    const user = userEvent.setup();
    await openFirst();
    expect(order()).toEqual(["Terminal 1"]);
    expect(screen.queryByRole("group", { name: "View" })).not.toBeInTheDocument();
    await addLive(user);
    expect(order()).toEqual(["Terminal 1", "Terminal 2"]);
    expect(shown()).toEqual(["Terminal 1", "Terminal 2"]);
    expect(document.querySelector(".term-stage")).toHaveClass("shared", "n2");
    expect(within(screen.getByRole("group", { name: "View" })).getByRole("button", { name: "Shared" })).toHaveAttribute("aria-pressed", "true");
  });

  it("is single by default from three terminals, and the switch chooses shared (a grid) or single", async () => {
    const user = userEvent.setup();
    await openFirst();
    await addLive(user);
    await addLive(user);
    expect(shown()).toEqual(["Terminal 3"]);
    expect(document.querySelector(".term-stage")).toHaveClass("single");
    await user.click(screen.getByRole("button", { name: "Shared" }));
    expect(shown()).toEqual(["Terminal 1", "Terminal 2", "Terminal 3"]);
    expect(document.querySelector(".term-stage")).toHaveClass("shared", "n3");
    // The third of three takes the whole second row.
    expect(panes()[2].style.gridColumn).toBe("1 / -1");
    await addLive(user);
    expect(document.querySelector(".term-stage")).toHaveClass("shared", "n4");
    await user.click(tab("Terminal 2"));
    await user.click(screen.getByRole("button", { name: "Single" }));
    expect(shown()).toEqual(["Terminal 2"]);
  });

  it("falls back to single above four terminals", async () => {
    const user = userEvent.setup();
    await openFirst();
    for (let i = 0; i < 4; i++) await addLive(user);
    expect(order()).toHaveLength(5);
    expect(document.querySelector(".term-stage")).toHaveClass("single");
    expect(screen.queryByRole("group", { name: "View" })).not.toBeInTheDocument();
    expect(shown()).toHaveLength(1);
  });

  it("holds at most eight terminals", async () => {
    const user = userEvent.setup();
    await openFirst();
    for (let i = 0; i < 7; i++) await addLive(user);
    expect(screen.getByRole("button", { name: "New terminal" })).toBeDisabled();
  });

  it("shows one terminal at a time on a phone, with no view switch", async () => {
    vi.stubGlobal("matchMedia", (query: string) => ({ matches: query === "(max-width: 640px)", addEventListener: () => {}, removeEventListener: () => {} }));
    const user = userEvent.setup();
    await openFirst();
    await addLive(user);
    expect(shown()).toEqual(["Terminal 2"]);
    expect(screen.queryByRole("group", { name: "View" })).not.toBeInTheDocument();
    await user.click(tab("Terminal 1"));
    expect(shown()).toEqual(["Terminal 1"]);
  });

  it("selects with the arrow keys", async () => {
    const user = userEvent.setup();
    await openFirst();
    await addLive(user);
    await user.click(screen.getByRole("button", { name: "Single" }));
    tab("Terminal 2").focus();
    await user.keyboard("{ArrowLeft}");
    expect(tab("Terminal 1")).toHaveAttribute("aria-selected", "true");
    expect(tab("Terminal 1")).toHaveFocus();
    expect(shown()).toEqual(["Terminal 1"]);
  });

  it("raises an activity dot on a tab that is not shown when it prints", async () => {
    const user = userEvent.setup();
    await openFirst();
    const first = FakeTerminalSocket.last;
    await addLive(user);
    await user.click(screen.getByRole("button", { name: "Single" }));
    await user.click(tab("Terminal 2"));
    act(() => first.bytes("news"));
    // The dot is part of the name of the tab, so a screen reader says it too.
    const marked = screen.getByRole("tab", { name: /^Terminal 1/ });
    expect(within(marked).getByRole("img", { name: "New output" })).toBeInTheDocument();
    await user.click(marked);
    expect(within(tab("Terminal 1")).queryByRole("img")).not.toBeInTheDocument();
  });
});

describe("renaming", () => {
  it("renames on double click, saves with Enter, and keeps the session", async () => {
    const user = userEvent.setup();
    await openFirst();
    const ws = FakeTerminalSocket.last;
    await user.dblClick(tab("Terminal 1"));
    const input = screen.getByRole("textbox", { name: /Name of the terminal/ });
    expect(input).toHaveValue("Terminal 1");
    await user.clear(input);
    await user.type(input, "Database{Enter}");
    expect(order()).toEqual(["Database"]);
    expect(ws.closed).toBe(false);
    expect(screen.getByRole("region", { name: "Terminal Database" })).toBeInTheDocument();
  });

  it("renames with F2 and with the pencil, cancels with Escape, and refuses an empty or too long name", async () => {
    const user = userEvent.setup();
    await openFirst();
    tab("Terminal 1").focus();
    await user.keyboard("{F2}");
    await user.keyboard("{Control>}a{/Control}Other{Escape}");
    expect(order()).toEqual(["Terminal 1"]);

    await user.click(screen.getByRole("button", { name: "Rename Terminal 1" }));
    const input = screen.getByRole("textbox", { name: /Name of the terminal/ });
    expect(input).toHaveAttribute("maxlength", "30");
    await user.clear(input);
    expect(input).toHaveAttribute("aria-invalid", "true");
    await user.keyboard("{Enter}");
    expect(order()).toEqual(["Terminal 1"]);

    await user.click(screen.getByRole("button", { name: "Rename Terminal 1" }));
    await user.clear(screen.getByRole("textbox", { name: /Name of the terminal/ }));
    await user.type(screen.getByRole("textbox", { name: /Name of the terminal/ }), "x".repeat(40) + "{Enter}");
    expect(order()[0]).toHaveLength(30);
  });
});

describe("reordering", () => {
  async function three() {
    const user = userEvent.setup();
    await openFirst();
    await addLive(user);
    await addLive(user);
    await user.click(screen.getByRole("button", { name: "Shared" }));
    return user;
  }

  it("moves a tab with Alt+Arrow and keeps the focus on it", async () => {
    const user = await three();
    tab("Terminal 3").focus();
    await user.keyboard("{Alt>}{ArrowLeft}{/Alt}");
    expect(order()).toEqual(["Terminal 1", "Terminal 3", "Terminal 2"]);
    await waitFor(() => expect(tab("Terminal 3")).toHaveFocus());
    await user.keyboard("{Alt>}{ArrowRight}{/Alt}");
    expect(order()).toEqual(["Terminal 1", "Terminal 2", "Terminal 3"]);
  });

  it("moves a tab by drag and drop with a drop indicator, before or after the tab it is over", async () => {
    await three();
    fireEvent.dragStart(tabBox("Terminal 3"), drag);
    dragOverAt(tabBox("Terminal 1"), -5);
    expect(tabBox("Terminal 1")).toHaveClass("drop-before");
    fireEvent.drop(tabBox("Terminal 1"), drag);
    fireEvent.dragEnd(tabBox("Terminal 3"));
    expect(order()).toEqual(["Terminal 3", "Terminal 1", "Terminal 2"]);

    fireEvent.dragStart(tabBox("Terminal 3"), drag);
    dragOverAt(tabBox("Terminal 2"), 5);
    expect(tabBox("Terminal 2")).toHaveClass("drop-after");
    fireEvent.drop(tabBox("Terminal 2"), drag);
    expect(order()).toEqual(["Terminal 1", "Terminal 2", "Terminal 3"]);
    expect(document.querySelector(".drop-before, .drop-after")).toBeNull();
  });

  it("keeps every session and every xterm instance through a reorder, a park, a restore and a view change", async () => {
    const user = await three();
    const sockets = [...FakeTerminalSocket.instances];
    const terms = [...Terminal.instances];
    const dom = panes();
    expect(sockets).toHaveLength(3);

    tab("Terminal 3").focus();
    await user.keyboard("{Alt>}{ArrowLeft}{ArrowLeft}{/Alt}");
    await user.click(screen.getByRole("button", { name: "Move Terminal 2 to the dock" }));
    await user.click(screen.getByRole("button", { name: "Bring Terminal 2 back" }));
    await user.click(screen.getByRole("button", { name: "Single" }));
    await user.click(screen.getByRole("button", { name: "Shared" }));

    expect(order()).toEqual(["Terminal 3", "Terminal 1", "Terminal 2"]);
    expect(FakeTerminalSocket.instances).toEqual(sockets);
    expect(sockets.every((s) => !s.closed)).toBe(true);
    expect(Terminal.instances).toEqual(terms);
    expect(terms.every((t) => !t.disposed)).toBe(true);
    // The same elements, in the same place of the page: nothing was moved or remounted.
    expect(panes()).toEqual(dom);
    panes().forEach((p, i) => expect(p).toBe(dom[i]));
  });
});

describe("the dock", () => {
  async function two() {
    const user = userEvent.setup();
    await openFirst();
    await addLive(user);
    return user;
  }

  it("is not there until something is parked or dragged", async () => {
    await two();
    expect(screen.queryByRole("region", { name: /Dock/ })).not.toBeInTheDocument();
    fireEvent.dragStart(tabBox("Terminal 1"), drag);
    expect(screen.getByRole("region", { name: /Dock/ })).toHaveTextContent("Drop a tab here to park it");
    fireEvent.dragEnd(tabBox("Terminal 1"));
    expect(screen.queryByRole("region", { name: /Dock/ })).not.toBeInTheDocument();
  });

  it("parks a tab dropped on it, keeps its session, and brings it back with the button", async () => {
    const user = await two();
    const ws = FakeTerminalSocket.instances[0];
    fireEvent.dragStart(tabBox("Terminal 1"), drag);
    const dock = screen.getByRole("region", { name: /Dock/ });
    fireEvent.dragOver(dock, drag);
    expect(dock).toHaveClass("over");
    fireEvent.drop(dock, drag);
    expect(order()).toEqual(["Terminal 2"]);
    expect(shown()).toEqual(["Terminal 2"]);
    expect(within(screen.getByRole("region", { name: /Dock/ })).getByText("Terminal 1")).toBeInTheDocument();
    expect(ws.closed).toBe(false);
    expect(panes()[0].hidden).toBe(true);

    await user.click(screen.getByRole("button", { name: "Bring Terminal 1 back" }));
    expect(order()).toEqual(["Terminal 1", "Terminal 2"]);
    expect(shown()).toEqual(["Terminal 1", "Terminal 2"]);
    expect(screen.queryByRole("region", { name: /Dock/ })).not.toBeInTheDocument();
    expect(FakeTerminalSocket.instances).toHaveLength(2);
    expect(ws.closed).toBe(false);
  });

  it("parks with the button on the tab too, shows an activity dot for output while parked, and says when all are parked", async () => {
    const user = await two();
    const first = FakeTerminalSocket.instances[0];
    await user.click(screen.getByRole("button", { name: "Move Terminal 1 to the dock" }));
    act(() => first.bytes("tick"));
    const chip = screen.getByTestId("dock-chip");
    expect(within(chip).getByRole("img", { name: "New output in Terminal 1" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Move Terminal 2 to the dock" }));
    expect(screen.getByText("All the terminals are in the dock. Bring one back to see it.")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Bring Terminal 1 back" }));
    expect(within(screen.getByTestId("dock-chip")).queryByRole("img")).not.toBeInTheDocument();
    expect(order()).toEqual(["Terminal 1"]);
  });
});

describe("what is kept in the browser", () => {
  it("restores names, order, view and the parked set after a reload, as closed terminals with no session", async () => {
    const user = userEvent.setup();
    const view = await openFirst();
    await addLive(user);
    await addLive(user);
    await user.dblClick(tab("Terminal 2"));
    await user.type(screen.getByRole("textbox", { name: /Name of the terminal/ }), "{Control>}a{/Control}Logs{Enter}");
    await user.click(screen.getByRole("button", { name: "Shared" }));
    tab("Logs").focus();
    await user.keyboard("{Alt>}{ArrowLeft}{/Alt}");
    await user.click(screen.getByRole("button", { name: "Move Terminal 3 to the dock" }));
    const saved = window.localStorage.getItem("regulus.terminals.web1") ?? "";
    expect(saved).not.toContain("T1");
    view.unmount();

    FakeTerminalSocket.reset();
    Terminal.reset();
    render(ui());
    expect(order()).toEqual(["Logs", "Terminal 1"]);
    expect(within(screen.getByTestId("dock-chip")).getByText("Terminal 3")).toBeInTheDocument();
    expect(shown()).toEqual(["Logs", "Terminal 1"]);
    // No session came back: every terminal waits, closed, and nothing was asked of the hub.
    await act(async () => {});
    expect(FakeTerminalSocket.instances).toHaveLength(0);
    expect(calls.some((c) => c.path.endsWith("/ticket") && tickets > 3)).toBe(false);
    expect(screen.getAllByText("The page was loaded again: a session does not survive that.")).toHaveLength(3);
    await user.click(within(screen.getByRole("region", { name: "Terminal Logs" })).getByRole("button", { name: "Open again" }));
    await waitFor(() => expect(FakeTerminalSocket.instances).toHaveLength(1));
  });

  it("works when the browser keeps nothing", async () => {
    vi.stubGlobal("localStorage", {
      getItem: () => {
        throw new Error("blocked");
      },
      setItem: () => {
        throw new Error("blocked");
      },
      removeItem: () => {
        throw new Error("blocked");
      },
    });
    await openFirst();
    expect(order()).toEqual(["Terminal 1"]);
  });
});

describe("quick commands in a terminal", () => {
  it("shows the user's commands as chips and sends a one-step command to that terminal only", async () => {
    const user = userEvent.setup();
    await openFirst();
    await addLive(user);
    const [first, second] = FakeTerminalSocket.instances;
    const bar = within(screen.getByRole("region", { name: "Terminal Terminal 2" }));
    expect(bar.getByRole("button", { name: /Update system/ })).toBeInTheDocument();
    await user.click(bar.getByRole("button", { name: /Update system/ }));
    expect(second.typed()).toBe(`sudo apt update\nprintf '\\033]777;regulus-done;%s\\007' "$?"\r`);
    expect(first.typed()).toBe("");
  });

  it("runs the steps in order, each after the report of the one before, with progress on the chip", async () => {
    const user = userEvent.setup();
    await openFirst();
    const ws = FakeTerminalSocket.last;
    const term = Terminal.instances[0];
    await user.click(screen.getByRole("button", { name: /Update system/ }));
    expect(screen.getByText("1/2")).toBeInTheDocument();
    expect(screen.getByText(/Update system: step 1 of 2 \(sudo apt update\)\. A step may run 10 min at most\./)).toBeInTheDocument();
    // Time passing is not the end of a step: only the report is.
    expect(ws.typed().split("\r")).toHaveLength(2);
    act(() => void term.osc(777, "regulus-done;0"));
    await screen.findByText("2/2");
    expect(ws.typed()).toContain("sudo apt upgrade -y\nprintf");
    act(() => void term.osc(777, "regulus-done;0"));
    // No banner: the chip turns green and stays so until something is typed.
    await waitFor(() => expect(screen.getByRole("button", { name: /Update system/ })).toHaveClass("ok"));
    expect(screen.queryByText("2/2")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Dismiss" })).not.toBeInTheDocument();
    expect(document.querySelector(".ssh-chain")).toBeNull();
    act(() => Terminal.instances[0].type("x"));
    expect(screen.getByRole("button", { name: /Update system/ })).not.toHaveClass("ok");
  });

  it("does not take another 777 notification for the end of a step", async () => {
    const user = userEvent.setup();
    await openFirst();
    const term = Terminal.instances[0];
    await user.click(screen.getByRole("button", { name: /Update system/ }));
    expect(term.osc(777, "notify;Build;done")).toBe(false);
    expect(screen.getByText("1/2")).toBeInTheDocument();
  });

  it("stops at the first failed step when the command says so, and says which and with what status", async () => {
    const user = userEvent.setup();
    await openFirst();
    const ws = FakeTerminalSocket.last;
    await user.click(screen.getByRole("button", { name: /Update system/ }));
    act(() => void Terminal.instances[0].osc(777, "regulus-done;100"));
    await waitFor(() => expect(screen.getByRole("button", { name: /Update system/ })).toHaveClass("bad"));
    expect(screen.getByRole("alert")).toHaveTextContent("Update system: step 1 of 2 failed with exit status 100.");
    expect(ws.typed()).not.toContain("upgrade");
  });

  it("goes on after a failed step when the command does not stop on error", async () => {
    const user = userEvent.setup();
    await openFirst();
    const term = Terminal.instances[0];
    await user.click(screen.getByRole("button", { name: /Three/ }));
    act(() => void term.osc(777, "regulus-done;1"));
    await screen.findByText("2/3");
    act(() => void term.osc(777, "regulus-done;0"));
    await screen.findByText("3/3");
    act(() => void term.osc(777, "regulus-done;2"));
    await waitFor(() => expect(screen.getByRole("button", { name: /Three/ })).toHaveClass("warn"));
  });

  it("ends the chain with Stop, and sends Ctrl-C to a step that waits for input", async () => {
    const user = userEvent.setup();
    await openFirst();
    const ws = FakeTerminalSocket.last;
    await user.click(screen.getByRole("button", { name: /Update system/ }));
    await user.click(screen.getByRole("button", { name: "Stop Update system" }));
    await waitFor(() => expect(screen.getByRole("button", { name: /Update system/ })).toHaveClass("warn"));
    expect(ws.typed().endsWith("\x03")).toBe(true);
    expect(screen.queryByRole("button", { name: "Stop Update system" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Update system/ })).toBeEnabled();
  });

  it("gives up on a step that does not finish in ten minutes", async () => {
    await openFirst();
    vi.useFakeTimers();
    fireEvent.click(screen.getByRole("button", { name: /Update system/ }));
    expect(screen.getByText("1/2")).toBeInTheDocument();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(10 * 60 * 1000 - 1);
    });
    expect(screen.getByText("1/2")).toBeInTheDocument();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2);
    });
    expect(screen.getByRole("button", { name: /Update system/ })).toHaveClass("bad");
    expect(screen.getByRole("alert")).toHaveTextContent("Update system: step 1 of 2 did not finish in 10 min and was stopped.");
    expect(FakeTerminalSocket.last.typed().endsWith("\x03")).toBe(true);
  });

  it("ends the chain when the session closes, and offers no chips while it is not live", async () => {
    const user = userEvent.setup();
    await openFirst();
    await user.click(screen.getByRole("button", { name: /Update system/ }));
    act(() => FakeTerminalSocket.last.drop());
    await waitFor(() => expect(screen.getByRole("button", { name: /Update system/ })).toHaveClass("warn"));
    expect(screen.getByRole("button", { name: /Update system/ })).toBeDisabled();
  });

  it("says so when the commands cannot be loaded, and when there are none", async () => {
    quick = [];
    const view = await openFirst();
    expect(await screen.findByText("No quick commands yet.")).toBeInTheDocument();
    view.unmount();
    FakeTerminalSocket.reset();
    vi.stubGlobal(
      "fetch",
      vi.fn((path: string) => Promise.resolve(path === "/api/me/quick-commands" ? json({ error: "down" }, 500) : json({ ticket: "T" }))),
    );
    render(ui());
    expect(await screen.findByText(/Quick commands could not be loaded: down/)).toBeInTheDocument();
  });
});

describe("the quick commands editor", () => {
  const openEditor = async () => {
    const user = userEvent.setup();
    await openFirst();
    await user.click(screen.getByRole("button", { name: "Quick commands" }));
    return { user, dialog: within(screen.getByRole("dialog", { name: "Quick commands" })) };
  };

  it("sits at the far right of the bar, after the tabs and the view switch", async () => {
    const user = userEvent.setup();
    await openFirst();
    await addLive(user);
    const right = document.querySelector(".term-bar-right") as HTMLElement;
    expect(right.lastElementChild).toBe(screen.getByRole("button", { name: "Quick commands" }));
    expect(right.firstElementChild).toBe(screen.getByRole("group", { name: "View" }));
    expect(document.querySelector(".term-bar")?.lastElementChild).toBe(right);
  });

  it("lists the commands with their steps and the stop-on-error switch", async () => {
    const { dialog } = await openEditor();
    expect(dialog.getByRole("textbox", { name: "Name of the command 1" })).toHaveValue("Update system");
    expect(dialog.getByRole("textbox", { name: "Step 1 of Update system" })).toHaveValue("sudo apt update");
    expect(dialog.getByRole("textbox", { name: "Step 2 of Update system" })).toHaveValue("sudo apt upgrade -y");
    const [stop] = dialog.getAllByRole("checkbox", { name: "Stop on error" });
    expect(stop).toBeChecked();
    expect(dialog.getAllByRole("checkbox", { name: "Stop on error" })[1]).not.toBeChecked();
  });

  it("saves what was edited", async () => {
    const { user, dialog } = await openEditor();
    await user.click(dialog.getByRole("button", { name: "Move Three up" }));
    await user.click(dialog.getByRole("button", { name: "Remove Update system" }));
    await user.click(dialog.getByRole("button", { name: "Add a command" }));
    const name = dialog.getByRole("textbox", { name: "Name of the command 2" });
    await user.clear(name);
    await user.type(name, "  Disk ");
    await user.type(dialog.getByRole("textbox", { name: "Step 1 of Disk" }), "df -h");
    await user.click(dialog.getAllByRole("button", { name: "Add a step" })[1]);
    await user.type(dialog.getByRole("textbox", { name: "Step 2 of Disk" }), "free -h");
    await user.click(dialog.getByRole("button", { name: "Move step 2 of Disk up" }));
    await user.click(dialog.getAllByRole("checkbox", { name: "Stop on error" })[0]);
    await user.click(dialog.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    const put = calls.find((c) => c.method === "PUT");
    expect(put?.body).toEqual({
      commands: [
        { id: "q2", name: "Three", steps: [{ command: "one" }, { command: "two" }, { command: "three" }], stop_on_error: true, report_result: true },
        { id: expect.any(String), name: "Disk", steps: [{ command: "free -h" }, { command: "df -h" }], stop_on_error: false, report_result: false },
      ],
    });
    // The chips follow the saved list.
    expect(screen.getByRole("button", { name: /Disk/ })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Update system/ })).not.toBeInTheDocument();
  });

  it("says what is wrong, by command and step, and does not ask the hub", async () => {
    const { user, dialog } = await openEditor();
    await user.clear(dialog.getByRole("textbox", { name: "Step 2 of Update system" }));
    await user.clear(dialog.getByRole("textbox", { name: "Name of the command 1" }));
    await user.type(dialog.getByRole("textbox", { name: "Step 1 of Three" }), "x");
    await user.click(dialog.getByRole("button", { name: "Remove step 3 of Three" }));
    await user.click(dialog.getByRole("button", { name: "Remove step 2 of Three" }));
    await user.click(dialog.getByRole("button", { name: "Remove step 1 of Three" }));
    await user.click(dialog.getByRole("button", { name: "Save" }));
    const problems = within(dialog.getByRole("alert", {}));
    expect(problems.getByText("Command 1: it needs a name.")).toBeInTheDocument();
    expect(problems.getByText("Command 1, step 2: the step is empty.")).toBeInTheDocument();
    expect(problems.getByText("Command 2: it needs at least one step.")).toBeInTheDocument();
    expect(calls.some((c) => c.method === "PUT")).toBe(false);
  });

  it("refuses a step of more than 1000 characters, with the limit in the message", async () => {
    const { user, dialog } = await openEditor();
    const step = dialog.getByRole("textbox", { name: "Step 1 of Update system" });
    await user.clear(step);
    fireEvent.change(step, { target: { value: "x".repeat(1001) } });
    await user.click(dialog.getByRole("button", { name: "Save" }));
    expect(dialog.getByText("Command 1, step 1: at most 1000 characters.")).toBeInTheDocument();
  });

  it("shows the hub's refusal and stays open, and Cancel and Escape close without saving", async () => {
    const { user, dialog } = await openEditor();
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.resolve(json({ error: "too many" }, 400))),
    );
    await user.click(dialog.getByRole("button", { name: "Save" }));
    expect(await dialog.findByText("Could not save: too many")).toBeInTheDocument();
    await user.click(dialog.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Quick commands" }));
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("holds at most 50 commands and 20 steps", async () => {
    quick = Array.from({ length: 50 }, (_, i) => ({ id: `c${i}`, name: `C${i}`, steps: Array.from({ length: 20 }, () => ({ command: "x" })), stop_on_error: true, report_result: true }));
    const { dialog } = await openEditor();
    expect(dialog.getByRole("button", { name: "Add a command" })).toBeDisabled();
    expect(dialog.getAllByRole("button", { name: "Add a step" })[0]).toBeDisabled();
  });
});

describe("in Italian", () => {
  it("has the bar, the pill, the dock and the editor in Italian", async () => {
    window.localStorage.setItem("regulus.language", "it");
    const user = userEvent.setup();
    await openFirst();
    expect(screen.getByText("Attivo")).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Terminale 1" })).toBeInTheDocument();
    await addLive(user);
    expect(screen.getByRole("group", { name: "Vista" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Sposta Terminale 1 nel dock" }));
    expect(screen.getByRole("button", { name: "Riporta su Terminale 1" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Comandi rapidi" }));
    expect(screen.getByRole("dialog", { name: "Comandi rapidi" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Aggiungi un comando" })).toBeInTheDocument();
  });
});
