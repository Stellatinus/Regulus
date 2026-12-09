// The WebSocket of a terminal session. Binary frames both ways are the bytes
// of the terminal; the browser sends text frames {"type":"resize",...} and the
// hub sends {"type":"closed","reason":"<code>"} as text before it closes.

// The part of WebSocket a terminal uses, so tests can supply a fake.
export interface TerminalSocket {
  binaryType: string;
  onopen: (() => void) | null;
  onmessage: ((event: { data: unknown }) => void) | null;
  onclose: ((event?: { code?: number; reason?: string }) => void) | null;
  onerror: (() => void) | null;
  send(data: string | ArrayBufferLike | ArrayBufferView): void;
  close(): void;
}

export type TerminalSocketFactory = (url: string) => TerminalSocket;

const browserSocket: TerminalSocketFactory = (url) => new WebSocket(url) as unknown as TerminalSocket;

let factory: TerminalSocketFactory = browserSocket;

// setTerminalSocketFactory replaces the factory (tests); it returns a function
// that puts the browser's back.
export function setTerminalSocketFactory(next: TerminalSocketFactory): () => void {
  factory = next;
  return () => {
    factory = browserSocket;
  };
}

export const createTerminalSocket: TerminalSocketFactory = (url) => factory(url);

// The reason a closed session carries, from the hub's text frame; null when
// the frame is anything else.
export function parseClosed(data: unknown): string | null {
  if (typeof data !== "string") return null;
  try {
    const v = JSON.parse(data) as { type?: unknown; reason?: unknown };
    if (v.type === "closed") return typeof v.reason === "string" && v.reason !== "" ? v.reason : "closed";
  } catch {
    // not JSON
  }
  return null;
}
