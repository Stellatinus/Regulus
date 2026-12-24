import { useState, type ReactNode } from "react";
import type { Agent } from "../../api";
import { lastContact, roleLabel, statusLabel } from "../../AgentList";
import { daysLeft } from "../../CertificateBanner";
import { formatBytes, formatDuration } from "../../format";
import { useT } from "../../i18n";
import { useLiveAgent } from "../../live";
import type { Translator } from "../../widgets/registry";
import { Button, CopyIconButton, Text } from "../../components";
import { formatDate } from "../../time";

// The parts of the identity panel (#800): a small switch above it splits what
// would be one long list.
export type SpecSection = "overview" | "hardware" | "security";

// maskId hides an agent id but its first three characters and its last one:
// enough to match it with the address bar.
export function maskId(id: string): string {
  if (id.length <= 4) return "•".repeat(id.length);
  return `${id.slice(0, 3)}${"•".repeat(Math.min(id.length - 4, 12))}${id.slice(-1)}`;
}

// AgentId is the id of the node's agent, masked until Show is pressed. It hides
// again with Hide and when the page is left (the state is the component's, so
// it goes with it); Copy exists only while it is shown. The masked text is not
// read by a screen reader as the id: it says that the id is hidden.
function AgentId({ id }: { id: string }) {
  const t = useT();
  const [shown, setShown] = useState(false);
  return (
    <span className="agent-id">
      {shown ? (
        <Text mono data-testid="agent-id">
          {id}
        </Text>
      ) : (
        <>
          <Text mono aria-hidden="true">
            {maskId(id)}
          </Text>
          <span className="visually-hidden">{t("nodes.spec.agentIdHidden")}</span>
        </>
      )}{" "}
      <Button variant="link" aria-pressed={shown} onClick={() => setShown(!shown)}>
        {shown ? t("nodes.spec.hideId") : t("nodes.spec.showId")}
      </Button>
      {shown && <CopyIconButton text={id} label={t("nodes.spec.copyId")} />}
    </span>
  );
}

// Specs is the design's .specs-panel: one row for each fact, in the design's
// order and wording. A row the hub has no data for is not drawn.
export function Specs({ agent, online, loadAvg, section = "overview" }: { agent: Agent; online: boolean; loadAvg: boolean; section?: SpecSection }) {
  const t = useT();
  const view = useLiveAgent(agent.id);
  const latest = view.status === "ready" && view.agent.id === agent.id ? view.latest : undefined;
  const uptime = latest?.uptime_seconds ?? agent.uptime_seconds;
  const days = agent.cert_not_after ? daysLeft(agent.cert_not_after) : null;
  type Row = { key: string; value: ReactNode; color?: string };
  const overview: Row[] = [
    { key: t("nodes.spec.name"), value: agent.name || agent.hostname || agent.id },
    { key: t("servers.fact.role"), value: roleLabel(agent, t) },
    { key: t("servers.fact.status"), value: statusLabel(agent, t), color: online ? "var(--ok)" : "var(--crit)" },
    { key: t("servers.fact.agentVersion"), value: agent.version || "-" },
    ...(agent.container ? [{ key: t("servers.fact.container"), value: agent.container }] : []),
    ...(loadAvg && latest && !(latest.unavailable ?? []).includes("load") ? [{ key: t("nodes.spec.load"), value: [latest.load_1, latest.load_5, latest.load_15].map((l) => l.toFixed(2)).join(" / ") }] : []),
    ...(uptime !== null && uptime !== undefined && !(latest?.unavailable ?? []).includes("uptime") ? [{ key: t("servers.fact.uptime"), value: formatDuration(uptime, t) }] : []),
    { key: t("servers.fact.lastContact"), value: lastContact(agent, t) },
  ];
  const hardware: Row[] = [
    { key: t("servers.fact.system"), value: [agent.os_version ?? agent.os, agent.arch].filter(Boolean).join(" ") || "-" },
    { key: t("servers.fact.kernel"), value: agent.kernel || "-" },
    ...(agent.cpu_count ? [{ key: t("servers.fact.cpus"), value: String(agent.cpu_count) }] : []),
    ...(agent.memory_total_bytes ? [{ key: t("servers.fact.memory"), value: formatBytes(agent.memory_total_bytes) }] : []),
  ];
  const security: Row[] =
    agent.id !== "local"
      ? [
          { key: t("nodes.spec.agentId"), value: <AgentId key={agent.id} id={agent.id} /> },
          { key: t("servers.fact.certificate"), value: certificateEnd(agent.cert_not_after, t), color: days !== null && days <= 30 ? "var(--warn)" : "var(--ok)" },
        ]
      : [];
  const rows = section === "hardware" ? hardware : section === "security" ? security : overview;
  return (
    <div className="specs-panel">
      {rows.map((r) => (
        <div className="spec-row" key={r.key}>
          <span className="spec-key">{r.key}</span>
          {/* A row may carry the colour of its series (data). */}
          <span className="spec-val" style={r.color ? { color: r.color } : undefined}>
            {r.value}
          </span>
        </div>
      ))}
    </div>
  );
}

// certificateEnd says when an agent's certificate ends (#245).
export function certificateEnd(notAfter: string | undefined, t: Translator): string {
  if (!notAfter) return t("servers.fact.certificateUnknown");
  const date = formatDate(notAfter);
  const days = daysLeft(notAfter);
  return days < 0 ? t("servers.fact.certificateEnded", { date }) : t("servers.fact.certificateIn", { date, days });
}
