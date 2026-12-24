import { NodeUpdates } from "../../NodeUpdates";
import type { Agent } from "../../api";
import { useT } from "../../i18n";
import { useLiveAgent } from "../../live";
import { useTelemetryPref } from "../../nodePrefs";
import { useState } from "react";
import { Button, Checkbox, SegmentedTabs } from "../../components";
import { essentialsHere, METRIC_IDS, metricCards, visibleCards, type MetricId } from "../../telemetry";
import { ConnectionNotice } from "./ConnectionNotice";
import { Specs, type SpecSection } from "./Specs";
import { TelemetryCard } from "./TelemetryCard";

// General is the first part of the node window. It is built as design v3.2
// draws it (buildNodeGeneralTabHtml in docs/design-system/regulus-console-v3.2.html):
// real-time telemetry and the updates hub on the left; identity, hardware and
// security and the services on the right. What the hub does not know yet is
// left out or drawn empty, never invented (docs/design-system.md, "What the
// data does not give yet").
export function General({ agent }: { agent: Agent }) {
  const t = useT();
  // An agent connected only to be updated sends no metrics, and a stale one
  // sends none now: its cards are dimmed.
  const online = agent.status === "connected" && !agent.update_only;
  // Both switches are remembered in this browser, with a default in Settings (#614).
  const [mode, setMode] = useTelemetryPref("level");
  const [essentials, setEssentials] = useTelemetryPref("essentials");
  const [loadAvg, setLoadAvg] = useTelemetryPref("loadAvg");
  const view = useLiveAgent(agent.id);
  const live = view.status === "ready" && view.agent.id === agent.id ? view : null;
  const cards = metricCards(agent, live?.points ?? []);
  const shown = visibleCards(cards, mode, online, essentials);
  // The choice is one for every node: a card this node lacks keeps its tick.
  const offered = METRIC_IDS.filter((id) => cards.some((c) => c.id === id));
  const ticked = essentialsHere(cards, essentials);
  // A small switch splits the identity panel into parts (#800); the hub's own
  // machine has no agent id or certificate, so it has no security part.
  const [section, setSection] = useState<SpecSection>("overview");
  const sections: SpecSection[] = agent.id === "local" ? ["overview", "hardware"] : ["overview", "hardware", "security"];

  return (
    <div className="node-body">
      <div className="ws-column">
        <ConnectionNotice agent={agent} />
        {/* #913: a node that is offline sends no live data, so the section is
            not drawn at all; the banner above says what follows is the last
            known. */}
        {online && (
          <div>
            <div className="ws-section-head">
              <span className="ws-section-title">{t("nodes.general.telemetry")}</span>
              <div className="telemetry-controls">
                <div className="mini-seg" role="group" aria-label={t("nodes.general.level")}>
                  {(["essentials", "complete", "urgent"] as const).map((m) => (
                    <Button key={m} className="mini-seg-btn" aria-pressed={mode === m} onClick={() => setMode(m)}>
                      {t(`nodes.general.level.${m}`)}
                    </Button>
                  ))}
                </div>
                <Button className="mini-seg-btn alone" aria-pressed={loadAvg} title={t("nodes.general.loadAvgTitle")} onClick={() => setLoadAvg(!loadAvg)}>
                  {t("nodes.general.loadAvg")}
                </Button>
              </div>
            </div>
            {mode === "essentials" && (
              <div className="telemetry-controls" role="group" aria-label={t("nodes.general.essentialsCards")}>
                {offered.map((id: MetricId) => (
                  <Checkbox
                    key={id}
                    variant="check"
                    label={t(`nodes.general.card.${id}`)}
                    checked={ticked.includes(id)}
                    // At least one card stays: an empty level would show nothing.
                    disabled={ticked.includes(id) && ticked.length === 1}
                    onChange={(e) => setEssentials(METRIC_IDS.filter((m) => (m === id ? e.target.checked : (offered.includes(m) ? ticked : essentials).includes(m))))}
                  />
                ))}
              </div>
            )}
            {shown.length > 0 ? (
              <div className="telemetry-grid">
                {shown.map((c) => (
                  <TelemetryCard key={c.id} card={c} agent={agent} online={online} latest={live?.latest} />
                ))}
              </div>
            ) : (
              <div className="telemetry-card empty">{t("nodes.general.noUrgent", { name: agent.name || agent.hostname || agent.id })}</div>
            )}
          </div>
        )}
        <NodeUpdates agent={agent} online={online} />
      </div>
      <div className="ws-column">
        <div>
          <div className="ws-section-head">
            <span className="ws-section-title">{t("nodes.window.identity")}</span>
            <SegmentedTabs
              kind="buttons"
              compact
              label={t("nodes.section.label")}
              value={sections.includes(section) ? section : "overview"}
              onChange={(id) => setSection(id as SpecSection)}
              items={sections.map((s) => ({ id: s, label: t(`nodes.section.${s}`) }))}
            />
          </div>
          <Specs agent={agent} online={online} loadAvg={loadAvg} section={section} />
        </div>
        <div>
          <div className="ws-section-head">
            <span className="ws-section-title">{t("nodes.general.services")}</span>
          </div>
          <div className="services-list">
            <div className="service-row">{t("nodes.general.servicesNone")}</div>
          </div>
        </div>
      </div>
    </div>
  );
}
