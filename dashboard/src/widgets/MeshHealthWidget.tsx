import { useEffect } from "react";
import { fetchAgents, fetchUpdates, type UpdateStatus } from "../api";
import { useT } from "../i18n";
import { isOnline } from "../agents";
import { needsUpdate } from "../AgentList";
import { useApiList } from "../useApiList";

// Mesh health (#874): two numbers at a glance, as design V4's KPI cards draw
// them: how many nodes are online out of all, and how many updates wait (the
// hub's own release, if a newer one is out, and every node that runs an older
// Regulus than the hub). It reads the same two answers as the Nodes and Updates
// pages and keeps what it showed when a reading fails.

const POLL_MS = 15000;

// Stable loaders: a new function on every render would reload without end.
const loadAgents = (signal: AbortSignal) => fetchAgents(signal, true);
const loadUpdates = (signal: AbortSignal) => fetchUpdates(signal).then((s: UpdateStatus) => [s]);

export function MeshHealthWidget() {
  const t = useT();
  const [agents, reloadAgents] = useApiList(loadAgents);
  const [updates, reloadUpdates] = useApiList(loadUpdates);
  useEffect(() => {
    const timer = setInterval(() => {
      reloadAgents();
      reloadUpdates();
    }, POLL_MS);
    return () => clearInterval(timer);
  }, [reloadAgents, reloadUpdates]);

  const nodes = agents.kind === "ready" ? agents.items.filter((a) => a.status !== "revoked") : null;
  const online = nodes ? nodes.filter(isOnline).length : null;
  const hub = updates.kind === "ready" ? updates.items[0] : null;
  // The hub's own server is one of the nodes; its update is the hub's release.
  const behind = nodes ? nodes.filter((a) => a.id !== "local" && needsUpdate(a)).length : null;
  const waiting = behind === null || !hub ? null : behind + (hub.update_available ? 1 : 0);
  const dash = "–";

  return (
    <div className="kpi-row">
      <div className="kpi">
        <strong aria-label={online === null || !nodes ? undefined : t("servers.widget.mesh.onlineLabel", { online, total: nodes.length })}>{online === null || !nodes ? dash : `${online} / ${nodes.length}`}</strong>
        <span>{t("servers.widget.mesh.online")}</span>
      </div>
      <div className="kpi">
        <strong>{waiting === null ? dash : waiting}</strong>
        <span>{t("servers.widget.mesh.updates")}</span>
      </div>
    </div>
  );
}
