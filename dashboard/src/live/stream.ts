import type { Agent } from "../api";
import { toAgent, toAgents, toMetricsPoint } from "../shapes";
import type { LiveAction } from "./store";

// parseStreamMessage turns a message of GET /api/stream into an action, or
// null for anything it does not understand (so new event types are ignored).
export function parseStreamMessage(data: unknown): LiveAction | null {
  if (typeof data !== "string") return null;
  let msg: Record<string, unknown>;
  try {
    const parsed: unknown = JSON.parse(data);
    if (typeof parsed !== "object" || parsed === null) return null;
    msg = parsed as Record<string, unknown>;
  } catch {
    return null;
  }
  const str = (v: unknown): v is string => typeof v === "string" && v !== "";
  // The payloads are checked: an agent without an id or a report with a
  // missing number is dropped here rather than breaking a widget later.
  switch (msg.type) {
    case "snapshot":
      return Array.isArray(msg.agents)
        ? {
            type: "agents",
            agents: toAgents(msg.agents),
            staleAfterSeconds: typeof msg.stale_after_seconds === "number" ? msg.stale_after_seconds : undefined,
          }
        : null;
    case "agent.connected": {
      const agent = toAgent(msg.agent);
      return agent ? { type: "connected", agent } : null;
    }
    case "agent.disconnected":
      return str(msg.id) ? { type: "disconnected", id: msg.id } : null;
    case "agent.heartbeat":
      return str(msg.id) && str(msg.at) ? { type: "heartbeat", id: msg.id, at: msg.at } : null;
    case "agent.metrics": {
      const point = toMetricsPoint(msg.point);
      return str(msg.id) && point ? { type: "metrics", id: msg.id, point } : null;
    }
    case "plugins.changed":
      return { type: "plugins" };
    default:
      return null;
  }
}

// lastSeen is when the hub last heard from the agent, in epoch milliseconds.
export function lastSeen(agent: Agent): number {
  return Math.max(...[agent.last_heartbeat, agent.metrics_at, agent.connected_at].map((t) => (t ? Date.parse(t) : 0)));
}

// isStale tells whether the agent has been silent for longer than the hub's
// staleness limit. The hub's own flag only changes when a message arrives, so
// the dashboard also checks as time passes.
export function isStale(agent: Agent, staleAfterMs: number | null, now: number): boolean {
  if (staleAfterMs !== null && now - lastSeen(agent) > staleAfterMs) return true;
  return agent.status === "stale" && staleAfterMs === null;
}

// pickAgent chooses the agent a widget shows: the one saved in its settings if
// it is connected, else the hub's own built-in agent, else the first one.
export function pickAgent(agents: Agent[], preferred: unknown): Agent | undefined {
  return (
    agents.find((a) => a.id === preferred) ?? agents.find((a) => a.id === "local") ?? agents[0]
  );
}
