import { useCallback, useContext, useEffect, useMemo, useSyncExternalStore } from "react";
import type { Agent, MetricsPoint } from "../api";
import { DEFAULT_WINDOW_MS } from "../Chart";
import { agentKey, isStale, LiveStore, pickAgent, PLUGINS, ROSTER, STATUS, type AgentEntry, type Connection } from "./store";
import { LiveContext } from "./context";

// LiveAgent is what a widget shows: one agent and its recent reports.
export interface LiveAgent {
  agents: Agent[];
  agent: Agent;
  stale: boolean;
  // The reports of the last 10 minutes (what the charts show), oldest first,
  // and when each was taken in epoch milliseconds. Both arrays stay the same
  // until a report of this agent arrives, so they can key memoised values.
  points: MetricsPoint[];
  times: number[];
  // The newest report, if any yet.
  latest: MetricsPoint | undefined;
}

export type LiveView =
  | { status: "loading" }
  | { status: "empty" }
  | ({ status: "ready"; connection: Connection } & LiveAgent);

// Without a provider the widgets show "loading" for ever.
const noStore = new LiveStore();
const noop = () => undefined;

// useLiveAgent returns the agent a widget should show: the one named in its
// settings if connected, otherwise the hub's own or the first. The widget is
// drawn again only when that agent, the list of agents or the connection
// changes, or when the agent turns stale.
export function useLiveAgent(preferred: unknown): LiveView {
  const store = useContext(LiveContext) ?? noStore;
  const onStatus = useCallback((cb: () => void) => store.subscribe(STATUS, cb), [store]);
  const onRoster = useCallback((cb: () => void) => store.subscribe(ROSTER, cb), [store]);
  const ready = useSyncExternalStore(onStatus, () => store.ready);
  const connection = useSyncExternalStore(onStatus, () => store.connection);
  const roster = useSyncExternalStore(onRoster, () => store.roster);
  const id = pickAgent(roster, preferred)?.id;
  const onAgent = useCallback((cb: () => void) => (id === undefined ? noop : store.subscribe(agentKey(id), cb)), [store, id]);
  const entry: AgentEntry | undefined = useSyncExternalStore(onAgent, () => (id === undefined ? undefined : store.entries.get(id)));
  const stale = useSyncExternalStore(onStatus, () => entry !== undefined && isStale(entry.agent, store.staleAfterMs, store.now));
  useEffect(() => (id === undefined ? undefined : store.watch(id)), [store, id]);
  const series = useMemo(() => entry?.points.window(DEFAULT_WINDOW_MS), [entry]);

  if (!ready) return { status: "loading" };
  if (!entry || !series) return { status: "empty" };
  return {
    status: "ready",
    connection,
    agents: roster,
    agent: entry.agent,
    stale,
    points: series.points,
    times: series.times,
    latest: entry.points.last,
  };
}

// usePluginsVersion is a number that grows whenever the plugins may have
// changed (LiveStore.pluginsVersion): a view of the plugins loads them again
// when it changes, instead of polling. Without a provider it stays 0.
export function usePluginsVersion(): number {
  const store = useContext(LiveContext) ?? noStore;
  return useSyncExternalStore(
    (onChange) => store.subscribe(PLUGINS, onChange),
    () => store.pluginsVersion,
    () => store.pluginsVersion,
  );
}

// useRoster is the list of connected agents the live stream last told about
// (a snapshot, then agent.connected and agent.disconnected). A page that must
// react when a server enrolls and connects, such as Add a server, follows it
// instead of polling. Without a provider it stays empty.
export function useRoster(): Agent[] {
  const store = useContext(LiveContext) ?? noStore;
  return useSyncExternalStore(
    (onChange) => store.subscribe(ROSTER, onChange),
    () => store.roster,
    () => store.roster,
  );
}

// useConnection is the state of the live stream (/api/stream): connecting,
// live or offline (retrying). Without a provider it reports "connecting".
export function useConnection(): Connection {
  const store = useContext(LiveContext) ?? noStore;
  return useSyncExternalStore(
    (onChange) => store.subscribe(STATUS, onChange),
    () => store.connection,
    () => store.connection,
  );
}
