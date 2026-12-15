import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "./api";
import { recallLast, type LastKey } from "./lastData";
import { useConnection } from "./live";
import { useSession } from "./session";

// `stale` is set on a ready list when the last reading failed: the items are
// the last ones received, kept on screen (#692).
export type ListState<T> = { kind: "loading" } | { kind: "error"; message: string } | { kind: "ready"; items: T[]; stale?: string };

// useApiList loads a list once and again whenever reload is called. A 401
// answer tells the session the login has ended. A reading that fails keeps
// the items already shown, marked stale, instead of replacing them with an
// error: a lost connection or a restarting hub must not wipe what the
// administrator was reading (#692). The error replaces the list only when there
// is nothing to keep, or when the list asked for is another one (a new query).
// With a cacheKey (the load must remember its answers under it, see api.ts), a
// first reading that fails, as after a reload while the hub is down, shows the
// last good answer of the session marked stale instead of the error (#903).
export function useApiList<T>(load: (signal: AbortSignal) => Promise<T[]>, cacheKey?: LastKey): [ListState<T>, () => void] {
  const session = useSession();
  const expired = session?.expired;
  const [state, setState] = useState<ListState<T>>({ kind: "loading" });
  const [round, setRound] = useState(0);
  const shown = useRef(load);

  useEffect(() => {
    const controller = new AbortController();
    const sameList = shown.current === load;
    shown.current = load;
    load(controller.signal).then(
      (items) => setState({ kind: "ready", items }),
      (err: unknown) => {
        if (controller.signal.aborted) return;
        if (err instanceof ApiError && err.status === 401) {
          expired?.();
          return;
        }
        const message = err instanceof Error ? err.message : String(err);
        setState((prev) => {
          if (prev.kind === "ready" && sameList) return { ...prev, stale: message };
          const last = cacheKey ? recallLast<T[]>(cacheKey) : undefined;
          return last ? { kind: "ready", items: last, stale: message } : { kind: "error", message };
        });
      },
    );
    return () => controller.abort();
  }, [load, round, expired, cacheKey]);

  const reload = useCallback(() => setRound((n) => n + 1), []);

  // A list that shows an old copy is read again when the stream to the hub
  // comes back, as the servers and the updates are (#531, #695, #903).
  const connection = useConnection();
  const old = cacheKey !== undefined && state.kind === "ready" && state.stale !== undefined;
  const [seen, setSeen] = useState(connection);
  // Set while rendering (React's way to act on a changed value).
  if (seen !== connection) {
    setSeen(connection);
    if (old && connection === "live") setRound((n) => n + 1);
  }

  return [state, reload];
}

export const errorMessage = (err: unknown) => (err instanceof Error ? err.message : String(err));
