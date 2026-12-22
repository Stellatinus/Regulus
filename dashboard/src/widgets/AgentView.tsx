import type { ReactNode } from "react";
import { formatAgo } from "../format";
import { useT } from "../i18n";
import { partName, type Part } from "../limits";
import { lastSeen } from "../live";
import { useLiveAgent, type LiveAgent } from "../live";
import type { WidgetProps } from "./registry";
import { Select, Notice } from "../components";

interface Props extends WidgetProps {
  children: (live: LiveAgent) => ReactNode;
}

// AgentView is the frame shared by the widgets that show one server: it picks
// the agent (with a selector when there are several), handles loading, no
// agents, a stale agent and a lost connection, and draws the widget itself
// only when there is an agent to show.
export function AgentView({ config, setConfig, children }: Props) {
  const t = useT();
  const view = useLiveAgent(config.agentId);
  if (view.status === "loading") return <p>{t("servers.loading")}</p>;
  if (view.status === "empty") return <p>{t("servers.list.noneConnected")}</p>;

  const { agents, agent, stale, connection } = view;
  return (
    <div className="agent-view">
      {agents.length > 1 && !config.fixed && (
        <Select
          aria-label={t("servers.fact.server")}
          value={agent.id}
          onChange={(e) => setConfig({ ...config, agentId: e.target.value })}
          options={agents.map((a) => ({
            value: a.id,
            label: a.name || a.hostname ? `${a.name || a.hostname} (${a.id})` : a.id,
          }))}
        />
      )}
      {stale && (
        <Notice kind="warn" look="note">
          {t("servers.widget.staleNote", { ago: formatAgo(new Date(lastSeen(agent)).toISOString(), undefined, t) })}
        </Notice>
      )}
      {connection === "offline" && (
        <Notice kind="warn" look="note">
          {t("servers.widget.connectionLost")}
        </Notice>
      )}
      {children(view)}
    </div>
  );
}

// Waiting is shown by widgets that need a metrics report when none arrived yet.
export function Waiting() {
  const t = useT();
  return <p>{t("servers.widget.waiting")}</p>;
}

// NotAvailable is shown by a widget whose part of the report the agent cannot
// read on its server (#230), instead of zeros or an empty chart.
export function NotAvailable({ part }: { part: Part }) {
  const t = useT();
  return <Notice kind="info" look="note" role="none">{t("servers.widget.notAvailable", { part: partName(part, t) })}</Notice>;
}
