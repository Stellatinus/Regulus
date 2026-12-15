import type { Agent, MetricsPoint } from "../api";
import { PointRing } from "./ring";

// The ring of reports and the reading of the stream are in ring.ts and
// stream.ts; they are exported from here so the folder has one entry (#889).
export { MAX_POINTS, PointRing, type SeriesWindow } from "./ring";
export { isStale, lastSeen, parseStreamMessage, pickAgent } from "./stream";

// How many reports the dashboard asks the hub for when it loads the history of
// an agent. The charts show the last 10 minutes, and 600 reports cover them at
// the shortest metrics interval the hub accepts (1 second).
export const HISTORY_POINTS = 600;

export type Connection = "connecting" | "live" | "offline";

export type LiveAction =
  | { type: "agents"; agents: Agent[]; staleAfterSeconds?: number }
  | { type: "connected"; agent: Agent }
  | { type: "disconnected"; id: string }
  | { type: "heartbeat"; id: string; at: string }
  | { type: "metrics"; id: string; point: MetricsPoint }
  | { type: "history"; id: string; points: MetricsPoint[] }
  | { type: "plugins" };

// AgentEntry is what the store knows of one connected agent. A new entry
// object replaces the old one at every change, so a component can tell that
// the agent changed by comparing references; the ring itself is shared.
export interface AgentEntry {
  readonly agent: Agent;
  readonly points: PointRing;
}

// Keys a component can subscribe to. Each agent has its own key, so a report
// of one agent wakes only the components that show it.
export const ROSTER = "roster";
export const STATUS = "status";
export const WATCH = "watch";
// PLUGINS wakes the views of the plugins (the Plugins page) when they may
// have changed: see LiveStore.pluginsVersion.
export const PLUGINS = "plugins";
export const agentKey = (id: string) => `agent:${id}`;

const byId = (a: Agent, b: Agent) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0);

// sameRoster tells whether two lists name the same agents the same way, so the
// selectors that list them need not be drawn again.
const sameRoster = (a: Agent[], b: Agent[]) =>
  a.length === b.length && a.every((x, i) => x.id === b[i].id && x.name === b[i].name && x.hostname === b[i].hostname);

// LiveStore holds the live state of the agents for the widgets, outside
// React: components read it with useSyncExternalStore and subscribe only to
// the keys they need (the list of agents, one agent, the connection status),
// so a report of one agent does not draw the widgets of the others again.
export class LiveStore {
  // Connected agents, ordered by id. It changes only when agents come, go or
  // are renamed, not at every report.
  roster: Agent[] = [];
  entries = new Map<string, AgentEntry>();
  // Silence after which the hub calls an agent stale; null until known.
  staleAfterMs: number | null = null;
  // Whether the list of agents was received at least once.
  ready = false;
  connection: Connection = "connecting";
  // The current time, refreshed every few seconds, for staleness checks.
  now = Date.now();
  // pluginsVersion grows whenever the state of the plugins may have changed:
  // a "plugins.changed" event, a new list of agents (a snapshot after a
  // reconnection, which may have missed events) and an agent that connects
  // or disconnects (its plugins come and go with it). The stream carries no
  // plugin state; a view reads GET /api/plugins again when it grows.
  pluginsVersion = 0;

  private listeners = new Map<string, Set<() => void>>();
  private watchers = new Map<string, number>();

  subscribe(key: string, listener: () => void): () => void {
    let set = this.listeners.get(key);
    if (!set) {
      set = new Set();
      this.listeners.set(key, set);
    }
    const own = set;
    own.add(listener);
    return () => {
      own.delete(listener);
      if (own.size === 0 && this.listeners.get(key) === own) this.listeners.delete(key);
    };
  }

  private emit(key: string) {
    const set = this.listeners.get(key);
    if (set) for (const listener of [...set]) listener();
  }

  // watch marks an agent as shown by a component, so that its history is
  // loaded; the returned function undoes it.
  watch(id: string): () => void {
    const n = (this.watchers.get(id) ?? 0) + 1;
    this.watchers.set(id, n);
    if (n === 1) this.emit(WATCH);
    let done = false;
    return () => {
      if (done) return;
      done = true;
      const left = (this.watchers.get(id) ?? 1) - 1;
      if (left <= 0) this.watchers.delete(id);
      else this.watchers.set(id, left);
    };
  }

  watched(): string[] {
    return [...this.watchers.keys()];
  }

  // lastAt is the time of the newest report of an agent, as the hub wrote it.
  lastAt(id: string): string | undefined {
    return this.entries.get(id)?.points.last?.at;
  }

  setConnection(connection: Connection) {
    if (this.connection === connection) return;
    this.connection = connection;
    this.emit(STATUS);
  }

  tick(now: number) {
    this.now = now;
    this.emit(STATUS);
  }

  private pluginsChanged() {
    this.pluginsVersion++;
    this.emit(PLUGINS);
  }

  private setRoster(roster: Agent[]) {
    if (sameRoster(this.roster, roster)) return;
    this.roster = roster;
    this.emit(ROSTER);
  }

  private setReady(staleAfterMs: number | null) {
    if (this.ready && this.staleAfterMs === staleAfterMs) return;
    this.ready = true;
    this.staleAfterMs = staleAfterMs;
    this.emit(STATUS);
  }

  private put(agent: Agent) {
    const old = this.entries.get(agent.id);
    this.entries.set(agent.id, { agent, points: old?.points ?? new PointRing() });
    this.emit(agentKey(agent.id));
  }

  private update(id: string, change: (e: AgentEntry) => AgentEntry | null) {
    const entry = this.entries.get(id);
    if (!entry) return;
    const next = change(entry);
    if (!next) return;
    this.entries.set(id, next);
    this.emit(agentKey(id));
  }

  dispatch(action: LiveAction) {
    switch (action.type) {
      case "agents": {
        const agents = [...action.agents].sort(byId);
        const ids = new Set(agents.map((a) => a.id));
        for (const id of [...this.entries.keys()]) {
          if (!ids.has(id)) {
            this.entries.delete(id);
            this.emit(agentKey(id));
          }
        }
        for (const agent of agents) this.put(agent);
        this.setRoster(agents);
        this.setReady(action.staleAfterSeconds === undefined ? this.staleAfterMs : action.staleAfterSeconds * 1000);
        this.pluginsChanged();
        return;
      }
      case "connected":
        this.put(action.agent);
        this.setRoster([...this.roster.filter((a) => a.id !== action.agent.id), action.agent].sort(byId));
        this.setReady(this.staleAfterMs);
        this.pluginsChanged();
        return;
      case "disconnected":
        if (!this.entries.delete(action.id)) return;
        this.emit(agentKey(action.id));
        this.setRoster(this.roster.filter((a) => a.id !== action.id));
        this.pluginsChanged();
        return;
      case "plugins":
        this.pluginsChanged();
        return;
      case "heartbeat":
        this.update(action.id, (e) => ({ ...e, agent: { ...e.agent, status: "connected", last_heartbeat: action.at } }));
        return;
      case "metrics": {
        const { point } = action;
        this.update(action.id, (e) => {
          e.points.add([point]);
          return {
            points: e.points,
            agent: { ...e.agent, status: "connected", metrics_at: point.at, uptime_seconds: point.uptime_seconds },
          };
        });
        return;
      }
      case "history":
        this.update(action.id, (e) => (e.points.add(action.points) ? { ...e } : null));
        return;
    }
  }
}
