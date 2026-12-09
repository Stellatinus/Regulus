import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError, can, fetchAgent, type Agent } from "../api";
import { serverIdFromHash } from "../route";
import { useSession } from "../session";
import { errorMessage } from "../useApiList";
import { Button, Layer, Notice } from "../components";
import { useT } from "../i18n";
import { NodeWindow } from "./NodeWindow";

const REFRESH_MS = 5000;

type State =
  | { kind: "loading" }
  | { kind: "missing" }
  | { kind: "error"; message: string }
  | { kind: "ready"; agent: Agent };

// ServerPage is the window of one server, over the Nodes page, as design v3.2
// draws it: a header with the node's name, type, state and actions, the bar of
// its parts (General, the plugins' tabs, SSH terminal, File editor) and the
// part chosen. It loads the server itself and
// reads it again every few seconds.
export function ServerPage({
  id = serverIdFromHash(window.location.hash),
}: {
  id?: string;
}) {
  const t = useT();
  const session = useSession();
  const expired = session?.expired;
  const [state, setState] = useState<State>({ kind: "loading" });
  const [round, setRound] = useState(0);
  const reload = useCallback(() => setRound((n) => n + 1), []);

  useEffect(() => {
    const controller = new AbortController();
    const load = () =>
      fetchAgent(id, controller.signal).then(
        (agent) => setState({ kind: "ready", agent }),
        (err: unknown) => {
          if (controller.signal.aborted) return;
          if (err instanceof ApiError && err.status === 401) return expired?.();
          if (err instanceof ApiError && err.status === 404)
            return setState({ kind: "missing" });
          // The node window keeps what it shows when a reading fails: a hub that restarts must not blank it (#692).
          setState((prev) => (prev.kind === "ready" ? prev : { kind: "error", message: errorMessage(err) }));
        },
      );
    void load();
    const timer = setInterval(() => void load(), REFRESH_MS);
    return () => {
      controller.abort();
      clearInterval(timer);
    };
  }, [id, round, expired]);

  const close = useCallback(() => {
    window.location.hash = "#/servers";
  }, []);
  const windowRef = useRef<HTMLDivElement>(null);

  // The window takes the keyboard: Escape closes it, the page behind does not
  // scroll, and focus goes back to where it was when it closes.
  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    windowRef.current?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !document.querySelector(".edit-backdrop")) close();
    };
    window.addEventListener("keydown", onKey);
    const overflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      window.removeEventListener("keydown", onKey);
      document.body.style.overflow = overflow;
      previous?.focus?.();
    };
  }, [close]);

  return (
    <Layer>
      <div
        className="node-backdrop"
        onMouseDown={(e) => {
          if (e.target === e.currentTarget) close();
        }}
      >
        <div ref={windowRef} className="node-window" role="dialog" aria-modal="true" aria-labelledby="server-heading" tabIndex={-1}>
          {state.kind === "ready" ? (
            <NodeWindow
              agent={state.agent}
              canManage={can(session?.user, "servers.manage")}
              canSeeDisks={can(session?.user, "inventory.read")}
              onChanged={reload}
              onClose={close}
            />
          ) : (
            <>
              <div className="node-head">
                <h2 id="server-heading" className="node-name">
                  {state.kind === "missing" ? t("servers.server.notFound") : t("nodes.window.loading")}
                </h2>
                <Button className="node-close" aria-label={t("nodes.window.close")} title={t("nodes.window.close")} onClick={close}>
                  <CloseIcon />
                </Button>
              </div>
              <div className="node-body single">
                {state.kind === "loading" && <p>{t("servers.loading")}</p>}
                {state.kind === "error" && <Notice kind="error">{t("servers.server.loadError", { message: state.message })}</Notice>}
                {state.kind === "missing" && <p>{t("servers.server.notFoundBody")}</p>}
              </div>
            </>
          )}
        </div>
      </div>
    </Layer>
  );
}

export function CloseIcon() {
  return (
    <svg width="18" height="18" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.8" aria-hidden="true" focusable="false">
      <path strokeLinecap="round" d="M5 5l10 10M15 5L5 15" />
    </svg>
  );
}
