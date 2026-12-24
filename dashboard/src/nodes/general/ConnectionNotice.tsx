import type { Agent } from "../../api";
import { UninstallCommand } from "../../UninstallCommand";
import { lastContact, statusLabel } from "../../AgentList";
import { useT } from "../../i18n";
import { Text } from "../../components";
import { formatDateTime } from "../../time";

// ConnectionNotice sits at the top of the page of a server that is not sending
// live data (#436). It says the state and since when, and that what follows
// is what the hub last knew. It is drawn as the design's offline banner.
export function ConnectionNotice({ agent }: { agent: Agent }) {
  const t = useT();
  const stale = agent.status === "stale";
  const online = agent.status === "connected" && !agent.update_only;
  if (online) return null;

  const when = stale ? agent.last_heartbeat : (agent.last_seen_at ?? null);
  const since = when
    ? t("servers.server.lastContactAt", { date: formatDateTime(when), ago: lastContact(agent, t) })
    : t("servers.list.neverConnected");

  let detail: string;
  if (agent.update_only) {
    detail = t("servers.server.updateOnlyNote", { version: agent.version });
  } else if (agent.status === "revoked") {
    detail = t("servers.server.revokedNote");
  } else if (agent.status === "incompatible") {
    detail = t("servers.server.incompatibleNote", { reason: agent.incompatible_reason ?? t("servers.server.incompatibleFallback") });
  } else if (stale) {
    detail = t("servers.server.staleNote");
  } else {
    detail = t("servers.server.offlineNote");
  }

  const lastKnown = agent.status === "stale" || agent.status === "offline" || agent.status === "revoked";
  return (
    <div role="status" className="offline-banner">
      <p>
        <strong>{statusLabel(agent, t)}</strong>
        {lastKnown ? `: ${since}` : null}
      </p>
      <p>{detail}</p>
      {agent.status === "revoked" && <UninstallCommand />}
      {lastKnown && <Text as="p" tone="muted">{t("servers.server.lastKnown")}</Text>}
    </div>
  );
}
