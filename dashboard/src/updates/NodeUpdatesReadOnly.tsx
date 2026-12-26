import { useEffect, useState } from "react";
import { fetchAgent, type Agent } from "../api";
import { needsUpdate, versionNote } from "../AgentList";
import { Dot, StatusBadge } from "../components";
import { useT } from "../i18n";
import type { ServerRow } from "./rows";
import { UnitsCard } from "./UnitsCard";

const POLL_MS = 2000;
const IDLE_POLL_MS = 5000;
const HUB_ID = "local";

export function useFreshAgent(agent: Agent, enabled: boolean, fast: boolean): [Agent, () => void] {
  const [fresh, setFresh] = useState<Agent | null>(null);
  const [tick, setTick] = useState(0);
  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    const read = () => fetchAgent(agent.id, controller.signal).then(setFresh, () => undefined);
    read();
    const timer = window.setInterval(read, fast ? POLL_MS : IDLE_POLL_MS);
    return () => {
      controller.abort();
      window.clearInterval(timer);
    };
  }, [agent.id, enabled, fast, tick]);
  const merged = fresh && fresh.id === agent.id ? { ...agent, units: fresh.units, os_release: fresh.os_release } : agent;
  return [merged, () => setTick((n) => n + 1)];
}

export const nodeRowOf = (agent: Agent, online: boolean): ServerRow => ({
  id: agent.id,
  name: agent.name || agent.hostname || agent.id,
  online,
  version: agent.version,
  isHub: agent.id === HUB_ID,
  updateOnly: agent.update_only === true,
  reportedAt: agent.version ? (agent.connected_at ?? agent.last_seen_at ?? null) : null,
});

// NodeUpdatesReadOnly is the node's version for a person without core.update,
// who cannot see the packages or start anything.
export function NodeUpdatesReadOnly({ agent, online }: { agent: Agent; online: boolean }) {
  const t = useT();
  const behind = needsUpdate(agent);
  const note = versionNote(agent, t);
  return (
    <div>
      <div className="ws-section-head">
        <span className="ws-section-title">{t("nodes.updates.title")}</span>
      </div>
      <div className="updates-stack">
        <div className="update-card">
          <div className="update-card-head">
            <div>
              <div className="update-title-row">
                <Dot color="var(--accent-mesh)" />
                <span className="update-title">{t("nodes.updates.mesh")}</span>
                <StatusBadge variant="pill" tone={behind ? "mesh" : "ok"}>{agent.version || t("nodes.badge.noVersion")}</StatusBadge>
              </div>
              <p className="update-desc">{behind ? note || t("nodes.updates.behind") : note || t("nodes.updates.current")}</p>
            </div>
          </div>
        </div>
        {online && agent.id !== HUB_ID && agent.role !== "hub" && <UnitsCard agent={agent} canRepair={false} />}
      </div>
    </div>
  );
}
