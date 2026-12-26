import { useId } from "react";
import type { Agent } from "../../api";
import { useT } from "../../i18n";
import type { MetricCard } from "../../telemetry";
import { caption, netValue, readings, type Latest } from "./readings";
import { Sparkline } from "./Sparkline";
import { Text } from "../../components";

const CARD_LABEL = { cpu: "nodes.metric.cpu", ram: "nodes.metric.ram", disk: "nodes.metric.disk", net: "nodes.metric.net", gpu: "nodes.metric.gpu" } as const;

// TelemetryCard is one metric: its name and value, the history as a line and
// a one-line caption (design: .telemetry-card).
export function TelemetryCard({ card, agent, online, latest }: { card: MetricCard; agent: Agent; online: boolean; latest: Latest }) {
  const t = useT();
  const id = useId();
  const live = online && card.available;
  const value = !live ? "—" : card.id === "net" ? netValue(latest) : `${Math.round(card.pct ?? 0)}%`;
  return (
    <div className={`telemetry-card${online ? "" : " dim"}${card.urgent && online ? " urgent-highlight" : ""}`} data-metric={card.id}>
      <div className="telemetry-top">
        <span className="telemetry-label">{t(CARD_LABEL[card.id])}</span>
        <span className="telemetry-value">{value}</span>
      </div>
      <div className="sparkline-box">
        <Sparkline values={card.history} color={card.color} gradientId={`spark-${id}`} online={live} samples={live ? readings(card, t) : []} title={t(CARD_LABEL[card.id])} />
      </div>
      <div className="telemetry-sub">
        <span>{caption(card, agent, latest, t)}</span>
        {card.urgent && online ? <Text tone="warn">{t("nodes.metric.high")}</Text> : !card.notReported && <span>{t("nodes.metric.live")}</span>}
      </div>
    </div>
  );
}
