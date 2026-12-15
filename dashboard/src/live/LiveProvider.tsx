import { useEffect, useRef, useState, type ReactNode } from "react";
import { ApiError, fetchAgents, fetchMetrics, type Agent, type MetricsPoint } from "../api";
import { HISTORY_POINTS, LiveStore, parseStreamMessage, ROSTER, WATCH } from "./store";
import { recallLast, stopMarkingOld } from "../lastData";
import { useSession } from "../session";
import { toAgents } from "../shapes";
import { LiveContext } from "./context";
import { browserSocket, CLOCK_MS, POLICY_VIOLATION, retryDelay, STABLE_MS, TOO_SLOW_RETRY_MS, type SocketFactory, type SocketLike } from "./socket";

interface Props {
  children: ReactNode;
  createSocket?: SocketFactory;
  // First wait before reconnecting; it doubles after each failure, and a
  // random part of up to half of it is left out.
  retryMs?: number;
  // The store to fill; tests pass their own to look inside.
  store?: LiveStore;
}

// LiveProvider keeps the agents and their recent metrics up to date for the
// widgets: it loads them over HTTP, then follows /api/stream. If the stream
// drops it reconnects with a growing delay and fills the gap from the history.
// The state lives in a LiveStore, not in React state, so that a report of one
// agent only draws again the widgets that show that agent; the history is
// loaded only for the agents some widget shows.
export function LiveProvider({ children, createSocket = browserSocket, retryMs = 1000, store: given }: Props) {
  const session = useSession();
  const [own] = useState(() => new LiveStore());
  const store = given ?? own;
  const [generation, setGeneration] = useState(0);

  const expired = useRef(session?.expired);
  useEffect(() => {
    expired.current = session?.expired;
  });

  useEffect(() => {
    const timer = setInterval(() => store.tick(Date.now()), CLOCK_MS);
    return () => clearInterval(timer);
  }, [store]);

  useEffect(() => {
    let stopped = false;
    let socket: SocketLike | null = null;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let stable: ReturnType<typeof setTimeout> | undefined;
    let failures = 0;
    const controller = new AbortController();

    const retry = (atLeastMs = 0) => {
      if (stopped) return;
      store.setConnection("offline");
      const delay = Math.max(retryDelay(retryMs, failures), atLeastMs);
      failures++;
      timer = setTimeout(() => {
        store.setConnection("connecting");
        connect();
      }, delay);
    };

    const openSocket = () => {
      const scheme = window.location.protocol === "https:" ? "wss" : "ws";
      const ws = createSocket(`${scheme}://${window.location.host}/api/stream`);
      socket = ws;
      ws.onopen = () => {
        stable = setTimeout(() => {
          failures = 0;
        }, STABLE_MS);
        store.setConnection("live");
        stopMarkingOld();
        setGeneration((g) => g + 1);
      };
      ws.onmessage = (event) => {
        const action = parseStreamMessage(event.data);
        if (action) store.dispatch(action);
      };
      ws.onerror = () => undefined; // a close always follows
      ws.onclose = (event) => {
        socket = null;
        clearTimeout(stable);
        const tooSlow = event?.code === POLICY_VIOLATION && event.reason === "too slow";
        retry(tooSlow ? TOO_SLOW_RETRY_MS : 0);
      };
    };

    // Loading the agents over HTTP first shows data quickly and tells an
    // ended session (401) from a hub that is just unreachable.
    const connect = () => {
      fetchAgents(controller.signal).then(
        (agents: Agent[]) => {
          if (stopped) return;
          store.dispatch({ type: "agents", agents: toAgents(agents) });
          openSocket();
        },
        (err: unknown) => {
          if (stopped) return;
          if (err instanceof ApiError && err.status === 401) {
            expired.current?.();
            return;
          }
          // A reload while the hub is down: the nodes of the last answer, marked old by the notice of the shell (#903).
          const last = store.entries.size === 0 ? recallLast<Agent[]>("agents") : undefined;
          if (last) store.dispatch({ type: "agents", agents: toAgents(last) });
          retry();
        },
      );
    };

    connect();
    return () => {
      stopped = true;
      clearTimeout(timer);
      clearTimeout(stable);
      controller.abort();
      if (socket) {
        socket.onclose = null;
        socket.close();
      }
    };
  }, [createSocket, retryMs, store]);

  // Fetch the history of each agent a widget shows: the last minutes the
  // first time, afterwards only what was missed while the stream was down.
  // loaded holds the agents whose series has no gap up to the stream.
  const requested = useRef(new Map<string, number>());
  const loaded = useRef(new Set<string>());
  useEffect(() => {
    const controller = new AbortController();
    const asked = requested.current;
    const watched = () => new Set(store.watched().filter((id) => store.entries.has(id)));
    // An agent nobody shows misses nothing it needs while the stream is
    // up, but a reconnection leaves a gap: load it in full when shown again.
    const shown = watched();
    for (const id of [...loaded.current]) {
      if (!shown.has(id)) loaded.current.delete(id);
    }
    const sync = () => {
      const ids = watched();
      for (const id of [...requested.current.keys()]) {
        if (!ids.has(id)) requested.current.delete(id);
      }
      for (const id of [...loaded.current]) {
        if (!store.entries.has(id)) loaded.current.delete(id);
      }
      for (const id of ids) {
        if (requested.current.get(id) === generation) continue;
        requested.current.set(id, generation);
        const since = loaded.current.has(id) ? store.lastAt(id) : undefined;
        fetchMetrics(id, since, controller.signal, HISTORY_POINTS).then(
          (points: MetricsPoint[]) => {
            store.dispatch({ type: "history", id, points });
            if (store.entries.has(id)) loaded.current.add(id);
          },
          (err: unknown) => {
            if (controller.signal.aborted) return;
            if (err instanceof ApiError && err.status === 401) expired.current?.();
            requested.current.delete(id); // try again at the next change
          },
        );
      }
    };
    sync();
    const offWatch = store.subscribe(WATCH, sync);
    const offRoster = store.subscribe(ROSTER, sync);
    return () => {
      offWatch();
      offRoster();
      controller.abort();
      // Requests of this generation that did not finish must be made again
      // (StrictMode runs effects twice with the same generation).
      for (const [id, gen] of [...asked]) {
        if (gen === generation) asked.delete(id);
      }
    };
  }, [generation, store]);

  return <LiveContext.Provider value={store}>{children}</LiveContext.Provider>;
}
