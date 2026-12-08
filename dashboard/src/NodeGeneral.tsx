import { useId } from "react";
import { UninstallCommand } from "./UninstallCommand";
import { lastContact, needsUpdate, roleLabel, statusLabel, versionNote } from "./AgentList";
import type { Agent, MetricsPoint } from "./api";
import { daysLeft } from "./CertificateBanner";
import { ChartHover, type HoverSample } from "./ChartHover";
import { DisksPanel } from "./DisksPanel";
import { formatBytes, formatDuration, formatRate } from "./format";
import { useT } from "./i18n";
import { useLiveAgent, useRoster } from "./LiveProvider";
import { useTelemetryPref } from "./nodePrefs";
import { PanelBoundary } from "./components";
import type { Translator } from "./widgets/registry";
import { diskPercent, metricCards, netRates, visibleCards, type MetricCard } from "./telemetry";

// General is the first part of the node window. It is built as design v3.2
// draws it (buildNodeGeneralTabHtml in docs/design-system/regulus-console-v3.2.html):
// real-time telemetry and the updates hub on the left; identity, hardware and
// security and the services on the right. What the hub does not know yet is
// left out or drawn empty, never invented (docs/design-system.md, "What the
// data does not give yet").
export function General({ agent, canSeeDisks }: { agent: Agent; canSeeDisks: boolean }) {
  const t = useT();
  // An agent connected only to be updated sends no metrics, and a stale one
  // sends none now: its cards are dimmed.
  const online = agent.status === "connected" && !agent.update_only;
  // Both switches are remembered in this browser, with a default in Settings (#614).
  const [mode, setMode] = useTelemetryPref("level");
  const [loadAvg, setLoadAvg] = useTelemetryPref("loadAvg");
  const view = useLiveAgent(agent.id);
  const live = view.status === "ready" && view.agent.id === agent.id ? view : null;
  const cards = metricCards(agent, live?.points ?? []);
  const shown = visibleCards(cards, mode, online);

  return (
    <div className="node-body">
      <div className="ws-column">
        <ConnectionNotice agent={agent} />
        <div>
          <div className="ws-section-head">
            <span className="ws-section-title">{t("nodes.general.telemetry")}</span>
            <div className="telemetry-controls">
              <div className="mini-seg" role="group" aria-label={t("nodes.general.level")}>
                {(["partial", "complete", "urgent"] as const).map((m) => (
                  <button key={m} type="button" className="mini-seg-btn" aria-pressed={mode === m} onClick={() => setMode(m)}>
                    {t(`nodes.general.level.${m}`)}
                  </button>
                ))}
              </div>
              <button type="button" className="mini-seg-btn alone" aria-pressed={loadAvg} title={t("nodes.general.loadAvgTitle")} onClick={() => setLoadAvg(!loadAvg)}>
                {t("nodes.general.loadAvg")}
              </button>
            </div>
          </div>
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
        <UpdatesHub agent={agent} online={online} />
      </div>
      <div className="ws-column">
        <div>
          <div className="ws-section-head">
            <span className="ws-section-title">{t("nodes.window.identity")}</span>
          </div>
          <Specs agent={agent} online={online} loadAvg={loadAvg} />
        </div>
        <div>
          <div className="ws-section-head">
            <span className="ws-section-title">{t("nodes.general.services")}</span>
          </div>
          <div className="services-list">
            <div className="service-row">{t("nodes.general.servicesNone")}</div>
          </div>
        </div>
        {canSeeDisks && (
          <PanelBoundary name="disks">
            <div className="node-disks-panel">
              <DisksPanel serverId={agent.id} />
            </div>
          </PanelBoundary>
        )}
      </div>
    </div>
  );
}

type Latest = MetricsPoint | undefined;

const CARD_LABEL = { cpu: "nodes.metric.cpu", ram: "nodes.metric.ram", disk: "nodes.metric.disk", net: "nodes.metric.net" } as const;

// TelemetryCard is one metric: its name and value, the history as a line and
// a one-line caption (design: .telemetry-card).
function TelemetryCard({ card, agent, online, latest }: { card: MetricCard; agent: Agent; online: boolean; latest: Latest }) {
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
        {card.urgent && online ? <span style={{ color: "var(--warn)" }}>{t("nodes.metric.high")}</span> : <span>{t("nodes.metric.live")}</span>}
      </div>
    </div>
  );
}

// readings are what the sparkline says at each of its points: the value of that
// report with its unit, and its time (#615).
function readings(card: MetricCard, t: Translator): { at: number; text: string }[] {
  return card.samples.map(({ at, report }) => {
    switch (card.id) {
      case "cpu":
        return { at, text: `${Math.round(report.cpu_percent ?? 0)}%` };
      case "ram": {
        const pct = report.memory_total_bytes > 0 ? Math.round((100 * report.memory_used_bytes) / report.memory_total_bytes) : 0;
        return { at, text: `${pct}% (${t("nodes.metric.ramSub", { used: formatBytes(report.memory_used_bytes), total: formatBytes(report.memory_total_bytes) })})` };
      }
      case "disk":
        return { at, text: `${Math.round(diskPercent(report) ?? 0)}%` };
      case "net": {
        const r = netRates(report);
        return { at, text: t("nodes.metric.netSub", { down: formatRate(r.down ?? 0), up: formatRate(r.up ?? 0) }) };
      }
    }
  });
}

function netValue(latest: Latest): string {
  if (!latest) return "—";
  const r = netRates(latest);
  return formatRate((r.down ?? 0) + (r.up ?? 0));
}

function caption(card: MetricCard, agent: Agent, latest: Latest, t: Translator): string {
  if (card.unreadable) return t("servers.metrics.notAvailable");
  if (!latest) return t("servers.widget.waiting");
  if (!card.available) return t("servers.metrics.notAvailable");
  switch (card.id) {
    case "cpu":
      return agent.cpu_count ? t("nodes.metric.cpuSub", { count: agent.cpu_count }) : "";
    case "ram":
      return t("nodes.metric.ramSub", { used: formatBytes(latest.memory_used_bytes), total: formatBytes(latest.memory_total_bytes) });
    case "disk":
      return t("nodes.metric.diskSub", { count: latest.disks.length });
    case "net": {
      const r = netRates(latest);
      return t("nodes.metric.netSub", { down: formatRate(r.down ?? 0), up: formatRate(r.up ?? 0) });
    }
  }
}

// Sparkline is the design's renderSparklineSvg: a smooth line over a faded
// area on a 220 x 48 canvas, values 0 to 100. An agent that is not sending is
// drawn flat and grey.
function Sparkline({ values, color, gradientId, online, samples, title }: { values: number[]; color: string; gradientId: string; online: boolean; samples: { at: number; text: string }[]; title: string }) {
  const pts = online && values.length > 0 ? values : [0, 0, 0, 0, 0, 0, 0, 0, 0, 0];
  const w = 220;
  const h = 48;
  const padTop = 6;
  const padBottom = 4;
  const stepX = w / Math.max(1, pts.length - 1);
  const coords = pts.map((v, i) => {
    const clamped = Math.max(0, Math.min(100, v));
    return { x: Number((i * stepX).toFixed(1)), y: Number((h - padBottom - (clamped / 100) * (h - padTop - padBottom)).toFixed(1)) };
  });
  let line = `M ${coords[0].x} ${coords[0].y}`;
  for (let i = 1; i < coords.length; i++) {
    const prev = coords[i - 1];
    const curr = coords[i];
    const mid = ((prev.x + curr.x) / 2).toFixed(1);
    line += ` C ${mid} ${prev.y}, ${mid} ${curr.y}, ${curr.x} ${curr.y}`;
  }
  const last = coords[coords.length - 1];
  const area = `${line} L ${last.x} ${h} L 0 ${h} Z`;
  const stroke = online ? color : "rgba(255,255,255,0.2)";
  // The same geometry as the line, as fractions of the box, for the point under the pointer.
  const hover: HoverSample[] = online
    ? samples.slice(0, coords.length).map((s, i) => ({ at: s.at, text: s.text, x: coords.length > 1 ? i / (coords.length - 1) : 0, marks: [{ y: coords[i].y / h, color: stroke }] }))
    : [];
  return (
    <ChartHover samples={hover} title={title} className="sparkline-plot">
    <svg className="sparkline-svg" viewBox={`0 0 ${w} ${h}`} preserveAspectRatio="none" aria-hidden="true" focusable="false">
      <defs>
        <linearGradient id={gradientId} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" style={{ stopColor: stroke }} stopOpacity="0.32" />
          <stop offset="100%" style={{ stopColor: stroke }} stopOpacity="0.01" />
        </linearGradient>
      </defs>
      <line x1="0" y1="16" x2={w} y2="16" stroke="var(--line)" strokeDasharray="3 3" />
      <line x1="0" y1="32" x2={w} y2="32" stroke="var(--line)" strokeDasharray="3 3" />
      <path d={area} fill={`url(#${gradientId})`} />
      <path d={line} fill="none" style={{ stroke }} strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
      {online && <circle cx={last.x} cy={last.y} r="3" fill={stroke} />}
    </svg>
    </ChartHover>
  );
}

// UpdatesHub is the design's "Hub aggiornamenti". The design draws three
// cards (APT packages, Ubuntu, Regulus Mesh); the hub has data for the last
// only (the agent runs an older release than the hub, or not), so that one is
// drawn and the other two are not. Its button opens the Updates page, which
// does the update.
function UpdatesHub({ agent, online }: { agent: Agent; online: boolean }) {
  const t = useT();
  const roster = useRoster();
  const hub = roster.find((a) => a.id === "local");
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
                <span className="dot-indicator" style={{ background: "#8b5cf6" }} />
                <span className="update-title">{t("nodes.updates.mesh")}</span>
                {behind ? (
                  <span className="upd-pill mesh">{hub?.version ? `${agent.version || "?"} → ${hub.version}` : t("nodes.badge.update")}</span>
                ) : (
                  <span className="upd-pill ok mono">{agent.version || t("nodes.badge.noVersion")}</span>
                )}
              </div>
              <p className="update-desc">{behind ? note || t("nodes.updates.behind") : note || t("nodes.updates.current")}</p>
            </div>
            {behind && online && (
              <a className="update-run-btn mesh" href="#/settings/updates">
                {t("nodes.updates.run")}
              </a>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}

// Specs is the design's .specs-panel: one row for each fact, in the design's
// order and wording. A row the hub has no data for is not drawn.
function Specs({ agent, online, loadAvg }: { agent: Agent; online: boolean; loadAvg: boolean }) {
  const t = useT();
  const view = useLiveAgent(agent.id);
  const latest = view.status === "ready" && view.agent.id === agent.id ? view.latest : undefined;
  const uptime = latest?.uptime_seconds ?? agent.uptime_seconds;
  const days = agent.cert_not_after ? daysLeft(agent.cert_not_after) : null;
  const rows: { key: string; value: string; color?: string }[] = [
    { key: t("nodes.spec.name"), value: agent.name || agent.hostname || agent.id },
    { key: t("servers.fact.role"), value: roleLabel(agent, t) },
    { key: t("servers.fact.status"), value: statusLabel(agent, t), color: online ? "var(--ok)" : "var(--crit)" },
    { key: t("servers.fact.system"), value: [agent.os_version ?? agent.os, agent.arch].filter(Boolean).join(" ") || "-" },
    { key: t("servers.fact.kernel"), value: agent.kernel || "-" },
    ...(agent.cpu_count ? [{ key: t("servers.fact.cpus"), value: String(agent.cpu_count) }] : []),
    ...(agent.memory_total_bytes ? [{ key: t("servers.fact.memory"), value: formatBytes(agent.memory_total_bytes) }] : []),
    { key: t("servers.fact.agentVersion"), value: agent.version || "-" },
    ...(agent.container ? [{ key: t("servers.fact.container"), value: agent.container }] : []),
    ...(loadAvg && latest && !(latest.unavailable ?? []).includes("load") ? [{ key: t("nodes.spec.load"), value: [latest.load_1, latest.load_5, latest.load_15].map((l) => l.toFixed(2)).join(" / ") }] : []),
    ...(uptime !== null && uptime !== undefined && !(latest?.unavailable ?? []).includes("uptime") ? [{ key: t("servers.fact.uptime"), value: formatDuration(uptime, t) }] : []),
    ...(agent.id !== "local" ? [{ key: t("servers.fact.certificate"), value: certificateEnd(agent.cert_not_after, t), color: days !== null && days <= 30 ? "var(--warn)" : "var(--ok)" }] : []),
    { key: t("servers.fact.lastContact"), value: lastContact(agent, t) },
  ];
  return (
    <div className="specs-panel">
      {rows.map((r) => (
        <div className="spec-row" key={r.key}>
          <span className="spec-key">{r.key}</span>
          <span className="spec-val" style={r.color ? { color: r.color } : undefined}>
            {r.value}
          </span>
        </div>
      ))}
    </div>
  );
}

// ConnectionNotice sits at the top of the page of a server that is not sending
// live data (#436). It says the state and since when, and that what follows
// is what the hub last knew. It is drawn as the design's offline banner.
function ConnectionNotice({ agent }: { agent: Agent }) {
  const t = useT();
  const stale = agent.status === "stale";
  const online = agent.status === "connected" && !agent.update_only;
  if (online) return null;

  const when = stale ? agent.last_heartbeat : (agent.last_seen_at ?? null);
  const since = when
    ? t("servers.server.lastContactAt", { date: new Date(when).toLocaleString(), ago: lastContact(agent, t) })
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
      {lastKnown && <p className="muted">{t("servers.server.lastKnown")}</p>}
    </div>
  );
}

// certificateEnd says when an agent's certificate ends (#245).
export function certificateEnd(notAfter: string | undefined, t: Translator): string {
  if (!notAfter) return t("servers.fact.certificateUnknown");
  const date = new Date(notAfter).toLocaleDateString();
  const days = daysLeft(notAfter);
  return days < 0 ? t("servers.fact.certificateEnded", { date }) : t("servers.fact.certificateIn", { date, days });
}
