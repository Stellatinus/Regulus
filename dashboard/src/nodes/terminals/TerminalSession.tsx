import { useEffect, useRef, useState } from "react";
import type { Agent, QuickCommand } from "../../api";
import { useT } from "../../i18n";
import { readTerminalBuffer } from "./terminalBuffer";
import { chainOutcome } from "./terminalChain";
import { chainText, reasonText } from "./terminalText";
import { Button, StatusBadge } from "../../components";
import { useChain } from "./useChain";
import { useTerminalSocket } from "./useTerminalSocket";
import { useXterm } from "./useXterm";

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

// One terminal of the node window: xterm.js drawn on a canvas, the socket to
// the hub, the quick commands bar. The component is never unmounted while the
// terminal exists (the part keeps one per terminal, hidden when parked or not
// selected), so reordering, parking and changing the view keep the session.
// The work is in three hooks: useXterm (the instance), useTerminalSocket (the
// connection) and useChain (the quick commands); this draws the result.
export function TerminalSession({ agent, name, visible, autoOpen, initialTicket, quick, quickError, onOutput, onClose }: Props) {
  const t = useT();
  const { host, term, fit, setWaiter } = useXterm();
  const { state, reason, open, sendBytes, openAgain, listen } = useTerminalSocket({ agent, term, fit, visible, autoOpen, initialTicket, onOutput });
  const { chain, runQuick, stopQuick } = useChain(state, sendBytes, setWaiter, listen);
  const [copyState, setCopyState] = useState<"idle" | "copied" | "failed">("idle");
  const copyTimer = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (copyTimer.current !== null) window.clearTimeout(copyTimer.current);
    };
  }, []);

  const copyAll = async () => {
    const active = term.current?.buffer?.active;
    if (!active) return;
    const text = readTerminalBuffer(active);
    if (copyTimer.current !== null) window.clearTimeout(copyTimer.current);
    try {
      if (!navigator.clipboard?.writeText) {
        throw new Error("clipboard unavailable");
      }
      await navigator.clipboard.writeText(text);
      setCopyState("copied");
    } catch {
      setCopyState("failed");
    }
    copyTimer.current = window.setTimeout(() => setCopyState("idle"), 2000);
  };

  const running = chain?.kind === "running" ? chain : null;
  const pill =
    state === "live"
      ? { cls: "connected" as const, text: t("nodes.terminal.pill.live") }
      : state === "closed"
        ? { cls: "offline" as const, text: t("nodes.terminal.pill.closed") }
        : { cls: "stale" as const, text: state === "opening" ? t("nodes.terminal.pill.opening") : t("nodes.terminal.pill.connecting") };
  const label = agent.name || agent.hostname || agent.id;
  const copyLabel =
    copyState === "copied"
      ? t("nodes.terminal.session.copied")
      : copyState === "failed"
        ? t("nodes.terminal.session.copyFailed")
        : t("nodes.terminal.session.copyAll");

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
          <StatusBadge variant="pill" state={pill.cls}>
            {pill.text}
          </StatusBadge>
          <Button
            className={`ssh-copy${copyState !== "idle" ? ` ${copyState}` : ""}`}
            aria-label={copyLabel}
            title={copyLabel}
            onClick={() => void copyAll()}
          >
            {copyState === "copied" ? (
              <svg width="13" height="13" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
                <path d="M4 10.5l4 4 8-9" />
              </svg>
            ) : (
              <svg width="13" height="13" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
                <rect x="7" y="7" width="9" height="10" rx="2" />
                <path d="M13 7V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2" />
              </svg>
            )}
          </Button>
          <Button className="ssh-close" aria-label={t("nodes.terminal.session.closeTerminal")} title={t("nodes.terminal.session.closeTerminal")} onClick={onClose}>
            <svg width="12" height="12" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" aria-hidden="true" focusable="false">
              <path d="M5 5l10 10M15 5L5 15" />
            </svg>
          </Button>
        </div>
      </div>
      <div className="ssh-quick-bar">
        <span className="mono ssh-quick-label">{t("nodes.terminal.quick")}</span>
        {quick.map((c) => {
          const mine = running?.command.id === c.id ? running : null;
          const outcome = chain?.command.id === c.id ? chainOutcome(chain) : null;
          return (
            <span key={c.id} className="ssh-chip-group">
              <Button
                className={`ssh-chip${mine ? " running" : ""}${outcome ? ` ${outcome}` : ""}`}
                disabled={state !== "live" || running !== null}
                title={t("nodes.terminal.quick.run", { name: c.name, count: c.steps.length })}
                onClick={() => void runQuick(c)}
              >
                {c.name}
                {mine && <span className="ssh-chip-progress">{t("nodes.terminal.quick.progress", { step: mine.step, total: c.steps.length })}</span>}
              </Button>
              {mine && (
                <Button className="ssh-chip stop" aria-label={t("nodes.terminal.quick.stopLabel", { name: c.name })} onClick={stopQuick}>
                  {t("nodes.terminal.quick.stop")}
                </Button>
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
                <Button variant="cta" ref={openAgain} onClick={() => void open()}>
                  {t("nodes.terminal.session.openAgain")}
                </Button>
              </>
            )}
          </div>
        )}
      </div>
    </section>
  );
}
