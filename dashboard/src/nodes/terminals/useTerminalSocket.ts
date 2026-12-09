import type { FitAddon } from "@xterm/addon-fit";
import type { Terminal } from "@xterm/xterm";
import { useCallback, useEffect, useRef, useState, type MutableRefObject } from "react";
import { ApiError, REAUTH_REQUIRED, apiErrorText, requestTerminalTicket, terminalSocketURL, type Agent } from "../../api";
import { useT } from "../../i18n";
import { createTerminalSocket, parseClosed, type TerminalSocket } from "./terminalSocket";

export type SessionState = "closed" | "opening" | "connecting" | "live";

const encoder = new TextEncoder();

interface Options {
  agent: Agent;
  term: MutableRefObject<Terminal | null>;
  fit: MutableRefObject<FitAddon | null>;
  // Drawn now: a hidden session keeps running, its output raises the activity dot.
  visible: boolean;
  autoOpen: boolean;
  // A ticket already obtained by the part that made this terminal (#701).
  initialTicket?: string;
  onOutput: () => void;
}

// What the chain of quick commands wants to know: the user typed something
// (the colour a finished command left goes), and the session ended (a running
// chain ends with it).
export interface ChainListener {
  typed: () => void;
  ended: () => void;
}

// The connection of one terminal: the ticket, the WebSocket, the keystrokes
// and the size going to the hub, and why a session closed. The terminal is
// never unmounted while it exists, so this state lives as long as it does.
export function useTerminalSocket({ agent, term, fit, visible, autoOpen, initialTicket, onOutput }: Options) {
  const t = useT();
  const socket = useRef<TerminalSocket | null>(null);
  // Counts openings, so that an answer of an older attempt is ignored.
  const attempt = useRef(0);
  const preTicket = useRef(initialTicket);
  const [state, setState] = useState<SessionState>("closed");
  const [reason, setReason] = useState<string | null>(autoOpen ? null : "restored");
  // The latest props, for the callbacks of the socket and the terminal.
  const visibleRef = useRef(visible);
  const onOutputRef = useRef(onOutput);
  // The chain is made after this hook (it needs sendBytes) and registers here.
  const listener = useRef<ChainListener>({ typed: () => {}, ended: () => {} });
  const listen = useCallback((l: ChainListener) => {
    listener.current = l;
  }, []);
  useEffect(() => {
    visibleRef.current = visible;
    onOutputRef.current = onOutput;
  });

  const sendBytes = useCallback((text: string) => {
    const ws = socket.current;
    if (ws && state === "live") ws.send(encoder.encode(text));
  }, [state]);

  // The socket is closed when the terminal goes away.
  useEffect(() => {
    return () => {
      // The counter is no DOM node: the latest value is the one wanted here.
      // eslint-disable-next-line react-hooks/exhaustive-deps
      attempt.current++;
      socket.current?.close();
      socket.current = null;
    };
  }, []);

  // Keystrokes and the size go to the hub while the session is live.
  useEffect(() => {
    const xterm = term.current;
    if (!xterm) return;
    const data = xterm.onData((d) => {
      listener.current.typed();
      sendBytes(d);
    });
    const bin = xterm.onBinary((d) => {
      const ws = socket.current;
      if (ws && state === "live") ws.send(Uint8Array.from(d, (c) => c.charCodeAt(0)));
    });
    const size = xterm.onResize(({ cols, rows }) => {
      const ws = socket.current;
      if (ws && state === "live") ws.send(JSON.stringify({ type: "resize", cols, rows }));
    });
    return () => {
      data.dispose();
      bin.dispose();
      size.dispose();
    };
  }, [state, sendBytes, term]);

  const finish = useCallback((why: string) => {
    listener.current.ended();
    socket.current = null;
    setState("closed");
    setReason(why);
  }, []);

  const open = async () => {
    const xterm = term.current;
    if (!xterm) return;
    const mine = ++attempt.current;
    socket.current?.close();
    socket.current = null;
    xterm.reset();
    setReason(null);
    setState("opening");
    let ticket: string;
    const given = preTicket.current;
    preTicket.current = undefined;
    try {
      ticket = given ?? (await requestTerminalTicket(agent.id));
    } catch (err) {
      if (mine !== attempt.current) return;
      setState("closed");
      // A cancelled confirmation of the identity is not a failure (#701).
      setReason(err instanceof ApiError && err.code === REAUTH_REQUIRED ? "stepup" : `failed:${apiErrorText(t, err)}`);
      return;
    }
    if (mine !== attempt.current) return;
    setState("connecting");
    try {
      fit.current?.fit();
    } catch {
      // keep the default size
    }
    const ws = createTerminalSocket(terminalSocketURL(agent.id, ticket, xterm.cols, xterm.rows));
    ws.binaryType = "arraybuffer";
    socket.current = ws;
    // The hub's own text frame says why; a bare close is a lost connection.
    let told: string | null = null;
    ws.onopen = () => {
      if (mine !== attempt.current) return;
      setState("live");
      if (visibleRef.current) xterm.focus();
    };
    ws.onmessage = (event) => {
      if (mine !== attempt.current) return;
      const data = event.data;
      if (typeof data === "string") {
        const closed = parseClosed(data);
        if (closed !== null) told = closed;
        return;
      }
      const bytes = toBytes(data);
      if (bytes === null) return;
      xterm.write(bytes);
      if (!visibleRef.current) onOutputRef.current();
    };
    ws.onclose = () => {
      if (mine !== attempt.current) return;
      finish(told ?? "lost");
    };
    ws.onerror = () => {
      // onclose follows and says the connection was lost
    };
  };

  // A new terminal opens its session once, when it is made.
  const openRef = useRef(open);
  useEffect(() => {
    openRef.current = open;
  });
  useEffect(() => {
    if (autoOpen) void openRef.current();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // The keyboard goes to "Open again" when the card appears after a session
  // (not on a page that loads with the terminals already closed).
  const openAgain = useRef<HTMLButtonElement>(null);
  const previous = useRef<SessionState>(state);
  useEffect(() => {
    if (state === "closed" && previous.current !== "closed" && visible) openAgain.current?.focus();
    previous.current = state;
  }, [state, visible]);

  // A terminal brought back into view gets the keyboard.
  useEffect(() => {
    if (visible && state === "live") term.current?.focus();
  }, [visible, state, term]);

  return { state, reason, open, sendBytes, openAgain, listen };
}

// The bytes of a binary frame (an ArrayBuffer, as binaryType says, or a view
// of one); null for anything else. The check by tag, not instanceof, holds
// across realms (an iframe, a test environment).
function toBytes(data: unknown): Uint8Array | null {
  if (ArrayBuffer.isView(data)) return new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
  if (Object.prototype.toString.call(data) === "[object ArrayBuffer]") return new Uint8Array(data as ArrayBuffer);
  return null;
}
