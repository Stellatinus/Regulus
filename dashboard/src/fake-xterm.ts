import type { TerminalSocket } from "./nodes/terminals/terminalSocket";

// Stand-ins for xterm.js and for the terminal's WebSocket in tests: jsdom has
// no canvas, and no test may open a real connection. A test file mounts them
// with vi.mock("@xterm/xterm", () => import("./fake-xterm")) and the same for
// the two addons, then drives them by hand.

type Cb<T> = (value: T) => void;
const disposable = <T,>(list: Cb<T>[], cb: Cb<T>) => {
  list.push(cb);
  return { dispose: () => void list.splice(list.indexOf(cb), 1) };
};

export class Terminal {
  static instances: Terminal[] = [];
  static reset() {
    Terminal.instances = [];
  }

  cols = 80;
  rows = 24;
  written: Uint8Array[] = [];
  resets = 0;
  focused = 0;
  disposed = false;
  loaded: unknown[] = [];
  host: HTMLElement | null = null;
  oscHandlers = new Map<number, (data: string) => boolean>();
  private dataCbs: Cb<string>[] = [];
  private binaryCbs: Cb<string>[] = [];
  private resizeCbs: Cb<{ cols: number; rows: number }>[] = [];

  parser = {
    registerOscHandler: (id: number, cb: (data: string) => boolean) => {
      this.oscHandlers.set(id, cb);
      return { dispose: () => void this.oscHandlers.delete(id) };
    },
  };

  constructor(readonly options: Record<string, unknown> = {}) {
    Terminal.instances.push(this);
  }

  loadAddon(addon: unknown) {
    this.loaded.push(addon);
  }
  open(el: HTMLElement) {
    this.host = el;
    const screen = document.createElement("div");
    screen.className = "xterm";
    el.appendChild(screen);
  }
  write(data: Uint8Array) {
    this.written.push(data);
  }
  reset() {
    this.resets++;
    this.written = [];
  }
  focus() {
    this.focused++;
  }
  dispose() {
    this.disposed = true;
  }
  onData(cb: Cb<string>) {
    return disposable(this.dataCbs, cb);
  }
  onBinary(cb: Cb<string>) {
    return disposable(this.binaryCbs, cb);
  }
  onResize(cb: Cb<{ cols: number; rows: number }>) {
    return disposable(this.resizeCbs, cb);
  }

  // Test helpers: the user types, the size changes, a program sends an OSC.
  type(text: string) {
    this.dataCbs.slice().forEach((cb) => cb(text));
  }
  resize(cols: number, rows: number) {
    this.cols = cols;
    this.rows = rows;
    this.resizeCbs.slice().forEach((cb) => cb({ cols, rows }));
  }
  osc(id: number, data: string): boolean {
    return this.oscHandlers.get(id)?.(data) ?? false;
  }
  text(): string {
    return this.written.map((b) => new TextDecoder().decode(b)).join("");
  }
}

export class FitAddon {
  static fits = 0;
  fit() {
    FitAddon.fits++;
  }
}

export class CanvasAddon {}

// The terminal's socket: records what the browser sends; the test plays the hub.
export class FakeTerminalSocket implements TerminalSocket {
  static instances: FakeTerminalSocket[] = [];
  static reset() {
    FakeTerminalSocket.instances = [];
  }
  static get last(): FakeTerminalSocket {
    return FakeTerminalSocket.instances[FakeTerminalSocket.instances.length - 1];
  }

  binaryType = "blob";
  onopen: (() => void) | null = null;
  onmessage: ((event: { data: unknown }) => void) | null = null;
  onclose: ((event?: { code?: number; reason?: string }) => void) | null = null;
  onerror: (() => void) | null = null;
  sent: (string | Uint8Array)[] = [];
  closed = false;

  constructor(readonly url: string) {
    FakeTerminalSocket.instances.push(this);
  }

  send(data: string | ArrayBufferLike | ArrayBufferView) {
    if (typeof data === "string") this.sent.push(data);
    else this.sent.push(data instanceof ArrayBuffer ? new Uint8Array(data) : new Uint8Array((data as ArrayBufferView).buffer, (data as ArrayBufferView).byteOffset, (data as ArrayBufferView).byteLength));
  }
  close() {
    if (this.closed) return;
    this.closed = true;
    this.onclose?.();
  }

  open() {
    this.onopen?.();
  }
  bytes(text: string) {
    this.onmessage?.({ data: new TextEncoder().encode(text).buffer });
  }
  closedByHub(reason: string) {
    this.onmessage?.({ data: JSON.stringify({ type: "closed", reason }) });
    this.closed = true;
    this.onclose?.({ code: 1000 });
  }
  drop() {
    this.closed = true;
    this.onclose?.({ code: 1006 });
  }
  // What the browser sent as terminal bytes, as text; and as JSON frames.
  typed(): string {
    return this.sent.filter((s): s is Uint8Array => typeof s !== "string").map((b) => new TextDecoder().decode(b)).join("");
  }
  frames(): unknown[] {
    return this.sent.filter((s): s is string => typeof s === "string").map((s) => JSON.parse(s) as unknown);
  }
}
