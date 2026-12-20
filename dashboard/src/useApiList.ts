import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "./api";
import { useSession } from "./session";
import { clearSessionCache, isUnreachableError, markRestoredFromCache, readSessionCache, writeSessionCache } from "./sessionCache";

// `stale` is set on a ready list when the last reading failed: the items are
// the last ones received, kept on screen (#692).
export type ListState<T> = { kind: "loading" } | { kind: "error"; message: string } | { kind: "ready"; items: T[]; stale?: string };

// useApiList loads a list once and again whenever reload is called. A 401
// answer tells the session the login has ended. A reading that fails keeps
// the items already shown, marked stale, instead of replacing them with an
// error: a lost connection or a restarting hub must not wipe what the
// administrator was reading (#692). When cacheKey is given, the last good list
// is also kept in sessionStorage for reloads while the hub is down (#903).
export function useApiList<T>(load: (signal: AbortSignal) => Promise<T[]>, cacheKey?: string): [ListState<T>, () => void] {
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
      (items) => {
        if (cacheKey) writeSessionCache(cacheKey, items);
        setState({ kind: "ready", items });
      },
      (err: unknown) => {
        if (controller.signal.aborted) return;
        if (err instanceof ApiError && err.status === 401) {
          clearSessionCache();
          expired?.();
          return;
        }
        const message = err instanceof Error ? err.message : String(err);
        setState((prev) => {
          if (prev.kind === "ready" && sameList) return { ...prev, stale: message };
          if (cacheKey && isUnreachableError(err)) {
            const cached = readSessionCache<T[]>(cacheKey);
            if (cached) {
              markRestoredFromCache();
              return { kind: "ready", items: cached, stale: message };
            }
          }
          return { kind: "error", message };
        });
      },
    );
    return () => controller.abort();
  }, [load, round, expired, cacheKey]);

  return [state, useCallback(() => setRound((n) => n + 1), [])];
}

export const errorMessage = (err: unknown) => (err instanceof Error ? err.message : String(err));
