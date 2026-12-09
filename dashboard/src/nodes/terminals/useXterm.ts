import { CanvasAddon } from "@xterm/addon-canvas";
import { FitAddon } from "@xterm/addon-fit";
import { Terminal } from "@xterm/xterm";
// A stylesheet file, bundled by Vite: the hub's CSP (default-src 'self') forbids
// an inline <style>, and xterm's own DOM renderer injects one. The canvas
// renderer below draws without it (see docs/dashboard.md, "Terminal and CSP").
import "@xterm/xterm/css/xterm.css";
import { useCallback, useEffect, useRef } from "react";
import { DONE_OSC, parseDone } from "./terminalChain";

export const SCROLLBACK = 5000;

const THEME = {
  background: "#0a0c10",
  foreground: "#d8dee9",
  cursor: "#d8dee9",
  cursorAccent: "#0a0c10",
  selectionBackground: "rgba(139, 92, 246, 0.4)",
};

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

// The xterm instance of one terminal and its renderer, made once when the
// component mounts and disposed when it unmounts (which only happens when the
// terminal is closed: sessions are never remounted). `setWaiter` sets who
// receives the exit status a quick-command step reports (OSC 777, never drawn).
export function useXterm() {
  const host = useRef<HTMLDivElement>(null);
  const waiter = useRef<((status: number) => void) | null>(null);
  const setWaiter = useCallback((fn: ((status: number) => void) | null) => {
    waiter.current = fn;
  }, []);
  const term = useRef<Terminal | null>(null);
  const fit = useRef<FitAddon | null>(null);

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
      xterm.dispose();
      term.current = null;
      fit.current = null;
    };
  }, []);

  return { host, term, fit, setWaiter };
}
