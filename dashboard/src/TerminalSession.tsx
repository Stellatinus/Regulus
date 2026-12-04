import { CanvasAddon } from "@xterm/addon-canvas";
import { FitAddon } from "@xterm/addon-fit";
import { Terminal } from "@xterm/xterm";
// A stylesheet file, bundled by Vite: the hub's CSP (default-src 'self') forbids
// an inline <style>, and xterm's own DOM renderer injects one. The canvas
// renderer below draws without it (see docs/dashboard.md, "Terminal and CSP").
import "@xterm/xterm/css/xterm.css";
import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError, REAUTH_REQUIRED, apiErrorText, requestTerminalTicket, terminalSocketURL, type Agent, type QuickCommand } from "./api";
import { useT } from "./i18n";
import { createTerminalSocket, parseClosed, type TerminalSocket } from "./terminalSocket";
import { DONE_OSC, STEP_TIMEOUT_MS, chainOutcome, parseDone, stepLine, type ChainState } from "./terminalChain";

export type SessionState = "closed" | "opening" | "connecting" | "live";

export const SCROLLBACK = 5000;

const encoder = new TextEncoder();

const THEME = {
  background: "#0a0c10",
  foreground: "#d8dee9",
  cursor: "#d8dee9",
  cursorAccent: "#0a0c10",
  selectionBackground: "rgba(139, 92, 246, 0.4)",
};

interface Props {
  agent: Agent;
  name: string;
  // Drawn now (not parked, and selected or in the shared view). A hidden
  // session keeps running; its output raises the activity dot.
  visible: boolean;
  // Open the session as soon as the terminal appears (a new terminal); a
  // terminal restored from the saved layout waits for the button.
  autoOpen: boolean;
  // A ticket already obtained (and the identity already confirmed) by the part
  // that made this terminal: the first opening uses it instead of asking (#701).
  initialTicket?: string;
  quick: QuickCommand[];
  quickError: string | null;
  onOutput: () => void;
  onClose: () => void;
}

// xterm.open() makes its DOM renderer first, and the DOM renderer injects
// <style> elements, which the hub's CSP (default-src 'self') refuses and
// reports as a violation. The canvas renderer that replaces it draws without
// them, so for the length of open() (synchronous) a <style> is made as an
// inert <div> instead: the violation never happens, and nothing is lost.
function openUnderCSP(xterm: Terminal, el: HTMLElement) {
  const real = document.createElement;
  document.createElement = function (this: Document, tag: string, options?: ElementCreationOptions) {
    return real.call(this, tag.toLowerCase() === "style" ? "div" : tag, options);
  } as typeof document.createElement;
  try {
    xterm.open(el);
  } finally {
    // Back to the prototype's own method.
    delete (document as { createElement?: unknown }).createElement;
  }
}

// One terminal of the node window: xterm.js drawn on a canvas, the socket to
// the hub, the quick commands bar. The component is never unmounted while the
// terminal exists (the part keeps one per terminal, hidden when parked or not
// selected), so reordering, parking and changing the view keep the session.
export function TerminalSession({ agent, name, visible, autoOpen, initialTicket, quick, quickError, onOutput, onClose }: Props) {
  const t = useT();
  const host = useRef<HTMLDivElement>(null);
  const term = useRef<Terminal | null>(null);
  const fit = useRef<FitAddon | null>(null);
  const socket = useRef<TerminalSocket | null>(null);
  // Counts openings, so that an answer of an older attempt is ignored.
  const attempt = useRef(0);
  const preTicket = useRef(initialTicket);
  const [state, setState] = useState<SessionState>("closed");
  const [reason, setReason] = useState<string | null>(autoOpen ? null : "restored");
  const [chain, setChain] = useState<ChainState | null>(null);
  // The latest props, for the callbacks of the socket and the terminal.
  const visibleRef = useRef(visible);
  const onOutputRef = useRef(onOutput);
  useEffect(() => {
    visibleRef.current = visible;
    onOutputRef.current = onOutput;
  });

  // The running chain: cancel ends the wait of the current step.
  const run = useRef<{ cancel: (why: "stopped" | "timeout") => void } | null>(null);
  const waiter = useRef<((status: number) => void) | null>(null);

  const sendBytes = useCallback((text: string) => {
    const ws = socket.current;
    if (ws && state === "live") ws.send(encoder.encode(text));
  }, [state]);

  // The terminal and its renderer, made once.
  useEffect(() => {
    const el = host.current;
    if (!el) return;
    const xterm = new Terminal({
      scrollback: SCROLLBACK,
      cursorBlink: true,
      fontSize: 13,
      lineHeight: 1.2,
      fontFamily: '"JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
      theme: THEME,
      allowProposedApi: false,
      convertEol: false,
    });
    const fitAddon = new FitAddon();
    xterm.loadAddon(fitAddon);
    openUnderCSP(xterm, el);
    try {
      xterm.loadAddon(new CanvasAddon());
    } catch (err) {
      console.warn("terminal: canvas renderer unavailable, using the DOM renderer, which needs inline styles", err);
    }
    // The done report of a quick-command step (OSC 777): never drawn.
    const doneHook = xterm.parser.registerOscHandler(DONE_OSC, (data) => {
      const status = parseDone(data);
      if (status === null) return false;
      waiter.current?.(status);
      return true;
    });
    // A program may not write to the clipboard of the browser (OSC 52).
    const clipHook = xterm.parser.registerOscHandler(52, () => true);
    term.current = xterm;
    fit.current = fitAddon;
    const refit = () => {
      try {
        fitAddon.fit();
      } catch {
        // hidden or not laid out yet
      }
    };
    let observer: ResizeObserver | undefined;
    if (typeof ResizeObserver === "function") {
      observer = new ResizeObserver(refit);
      observer.observe(el);
    }
    // The font of the page may arrive after the first measure.
    void document.fonts?.ready?.then(refit);
    return () => {
      observer?.disconnect();
      doneHook.dispose();
      clipHook.dispose();
      // The counter is no DOM node: the latest value is the one wanted here.
      // eslint-disable-next-line react-hooks/exhaustive-deps
      attempt.current++;
      socket.current?.close();
      socket.current = null;
      xterm.dispose();
      term.current = null;
      fit.current = null;
    };
  }, []);

  // Keystrokes and the size go to the hub while the session is live.
  useEffect(() => {
    const xterm = term.current;
    if (!xterm) return;
    // Typing anything ends the colour a finished quick command left on its chip.
    const data = xterm.onData((d) => {
      setChain((c) => (c && c.kind !== "running" ? null : c));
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
  }, [state, sendBytes]);

  const finish = useCallback((why: string) => {
    run.current?.cancel("stopped");
    socket.current = null;
    setState("closed");
    setReason(why);
  }, []);

  const open = useCallback(async () => {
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
  }, [agent.id, finish, t]);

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
  }, [visible, state]);

  // The chain of a quick command: step 1 and its report, then the next once
  // the report came, up to the first failure when the command says so.
  const runQuick = useCallback(
    async (command: QuickCommand) => {
      if (run.current || state !== "live") return;
      let cancel: (why: "stopped" | "timeout") => void = () => {};
      run.current = { cancel: (why) => cancel(why) };
      const total = command.steps.length;
      let ended: ChainState = { kind: "done", command, clean: true };
      let problems = 0;
      for (let i = 0; i < total; i++) {
        setChain({ kind: "running", command, step: i + 1 });
        const result = await new Promise<{ status: number } | { stop: "stopped" | "timeout" }>((resolve) => {
          const timer = setTimeout(() => resolve({ stop: "timeout" }), STEP_TIMEOUT_MS);
          waiter.current = (status) => {
            clearTimeout(timer);
            resolve({ status });
          };
          cancel = (why) => {
            clearTimeout(timer);
            resolve({ stop: why });
          };
          sendBytes(stepLine(command.steps[i].command));
        });
        waiter.current = null;
        if ("stop" in result) {
          // Ctrl-C ends a step that waits for input or runs on.
          sendBytes("\x03");
          ended = { kind: result.stop, command, step: i + 1 };
          break;
        }
        if (result.status !== 0 && command.stop_on_error) {
          ended = { kind: "failed", command, step: i + 1, status: result.status };
          break;
        }
        if (result.status !== 0) problems++;
      }
      if (ended.kind === "done" && problems > 0) ended = { kind: "done", command, clean: false };
      run.current = null;
      setChain(ended);
    },
    [sendBytes, state],
  );

  const stopQuick = () => run.current?.cancel("stopped");

  const running = chain?.kind === "running" ? chain : null;
  const pill =
    state === "live"
      ? { cls: "connected", text: t("nodes.terminal.pill.live") }
      : state === "closed"
        ? { cls: "offline", text: t("nodes.terminal.pill.closed") }
        : { cls: "stale", text: state === "opening" ? t("nodes.terminal.pill.opening") : t("nodes.terminal.pill.connecting") };
  const label = agent.name || agent.hostname || agent.id;

  return (
    <section className="ssh-shell term-session" aria-label={t("nodes.terminal.session.area", { name })} data-state={state}>
      <div className="ssh-topbar">
        <div className="ssh-topbar-left">
          <div className="ssh-dots" aria-hidden="true">
            <span className="ssh-dot red" />
            <span className="ssh-dot amber" />
            <span className="ssh-dot green" />
          </div>
          <span className="mono ssh-target">{name}</span>
        </div>
        <div className="ssh-topbar-right">
          <span className={`status-pill ${pill.cls}`}>
            <span className={`status-dot ${pill.cls}`} aria-hidden="true" />
            {pill.text}
          </span>
          <button type="button" className="ssh-close" aria-label={t("nodes.terminal.session.closeTerminal")} title={t("nodes.terminal.session.closeTerminal")} onClick={onClose}>
            <svg width="12" height="12" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" aria-hidden="true" focusable="false">
              <path d="M5 5l10 10M15 5L5 15" />
            </svg>
          </button>
        </div>
      </div>
      <div className="ssh-quick-bar">
        <span className="mono ssh-quick-label">{t("nodes.terminal.quick")}</span>
        {quick.map((c) => {
          const mine = running?.command.id === c.id ? running : null;
          const outcome = chain?.command.id === c.id ? chainOutcome(chain) : null;
          return (
            <span key={c.id} className="ssh-chip-group">
              <button
                type="button"
                className={`ssh-chip${mine ? " running" : ""}${outcome ? ` ${outcome}` : ""}`}
                disabled={state !== "live" || running !== null}
                title={t("nodes.terminal.quick.run", { name: c.name, count: c.steps.length })}
                onClick={() => void runQuick(c)}
              >
                {c.name}
                {mine && <span className="ssh-chip-progress">{t("nodes.terminal.quick.progress", { step: mine.step, total: c.steps.length })}</span>}
              </button>
              {mine && (
                <button type="button" className="ssh-chip stop" aria-label={t("nodes.terminal.quick.stopLabel", { name: c.name })} onClick={stopQuick}>
                  {t("nodes.terminal.quick.stop")}
                </button>
              )}
            </span>
          );
        })}
        {quick.length === 0 && !quickError && <span className="ssh-quick-note">{t("nodes.terminal.quick.none")}</span>}
        {quickError && <span className="ssh-quick-note" role="alert">{t("nodes.terminal.quick.loadError", { message: quickError })}</span>}
      </div>
      {/* The result is the colour of the chip; the words are for screen readers only. */}
      <div className="visually-hidden" role={chain?.kind === "failed" || chain?.kind === "timeout" ? "alert" : "status"}>
        {chain ? chainText(chain, t) : ""}
      </div>
      <div className="term-screen">
        {/* Not live: nothing under the card can be selected or focused (#700). */}
        <div className="term-host" ref={host} inert={state !== "live"} />
        {state !== "live" && (
          <div className="term-overlay" role="status">
            {state === "opening" && <p>{t("nodes.terminal.session.opening")}</p>}
            {state === "connecting" && <p>{t("nodes.terminal.session.connecting", { name: label })}</p>}
            {state === "closed" && (
              <>
                <strong>{t("nodes.terminal.session.closedTitle")}</strong>
                <p>{reasonText(reason, t)}</p>
                <button type="button" className="primary-cta-btn" ref={openAgain} onClick={() => void open()}>
                  {t("nodes.terminal.session.openAgain")}
                </button>
              </>
            )}
          </div>
        )}
      </div>
    </section>
  );
}

// The bytes of a binary frame (an ArrayBuffer, as binaryType says, or a view
// of one); null for anything else. The check by tag, not instanceof, holds
// across realms (an iframe, a test environment).
function toBytes(data: unknown): Uint8Array | null {
  if (ArrayBuffer.isView(data)) return new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
  if (Object.prototype.toString.call(data) === "[object ArrayBuffer]") return new Uint8Array(data as ArrayBuffer);
  return null;
}

type Translate = ReturnType<typeof useT>;

function reasonText(reason: string | null, t: Translate): string {
  if (reason === null) return "";
  if (reason.startsWith("failed:")) return t("nodes.terminal.reason.failed", { message: reason.slice(7) });
  switch (reason) {
    case "exit":
      return t("nodes.terminal.reason.exit");
    case "idle_timeout":
      return t("nodes.terminal.reason.idle_timeout");
    case "revoked":
      return t("nodes.terminal.reason.revoked");
    case "node_disabled":
      return t("nodes.terminal.reason.node_disabled");
    case "error":
      return t("nodes.terminal.reason.error");
    case "lost":
      return t("nodes.terminal.reason.lost");
    case "restored":
      return t("nodes.terminal.reason.restored");
    case "stepup":
      return t("nodes.terminal.reason.stepup");
    default:
      return t("nodes.terminal.reason.other", { reason });
  }
}

function chainText(chain: ChainState, t: Translate): string {
  const minutes = Math.round(STEP_TIMEOUT_MS / 60000);
  const name = chain.command.name;
  const total = chain.command.steps.length;
  switch (chain.kind) {
    case "running":
      return t("nodes.terminal.quick.running", { name, step: chain.step, total, command: chain.command.steps[chain.step - 1].command, minutes });
    case "failed":
      return t("nodes.terminal.quick.failed", { name, step: chain.step, total, status: chain.status });
    case "timeout":
      return t("nodes.terminal.quick.timeout", { name, step: chain.step, total, minutes });
    case "stopped":
      return t("nodes.terminal.quick.stopped", { name, step: chain.step, total });
    case "done":
      return t("nodes.terminal.quick.done", { name });
  }
}
