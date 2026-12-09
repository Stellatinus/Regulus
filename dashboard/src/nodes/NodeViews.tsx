import { type ReactNode } from "react";
import { SelectBox } from "../components";
import type { Agent } from "../api";
import { displayName, lastContact, needsUpdate, statusLabel, versionNote } from "../AgentList";
import { StatusBadge } from "../components";
import { useT } from "../i18n";
import { isLimited } from "../limits";
import { NodeIcon, nodeTypeDef, type NodeTypeId } from "../nodeTypes";
import { serverHref } from "../route";
import { NodeProgressBar, type NodeProgress } from "./BulkUpdates";

// Pills about the state of the node's software: what to do, in a word; the
// whole sentence is the tooltip and is written in the node's window.
function UpdateBadges({ agent }: { agent: Agent }) {
  const t = useT();
  const pills: ReactNode[] = [];
  const note = versionNote(agent, t);
  if (needsUpdate(agent)) pills.push(<StatusBadge key="u" variant="pill" tone="mesh" title={note}>
        <span className="upd-full">{t("nodes.badge.update")}</span>
        <span className="upd-short" aria-hidden="true">↑</span>
      </StatusBadge>);
  else if (agent.compatibility === "ahead") pills.push(<StatusBadge key="a" variant="pill" tone="warn" title={note}>{t("nodes.badge.ahead")}</StatusBadge>);
  if (agent.status === "incompatible") pills.push(<StatusBadge key="i" variant="pill" tone="warn" title={note}>{t("nodes.badge.incompatible")}</StatusBadge>);
  if (isLimited(agent)) pills.push(<StatusBadge key="l" variant="pill" tone="warn">{t("servers.metrics.limited")}</StatusBadge>);
  if (pills.length === 0) {
    const live = agent.status === "connected" || agent.status === "stale";
    pills.push(
      <StatusBadge key="ok" variant="pill" tone="ok">
        {live ? t("nodes.badge.upToDate") : agent.version || t("nodes.badge.noVersion")}
      </StatusBadge>,
    );
  }
  return <div className="update-badges">{pills}</div>;
}

function StatusPill({ agent }: { agent: Agent }) {
  const t = useT();
  return (
    <StatusBadge variant="pill" state={agent.status}>
      <span className="status-label">{statusLabel(agent, t)}</span>
    </StatusBadge>
  );
}

// What sits under a node's name: its host name when that is not the name
// shown, else its id. Empty for the hub: then the line is not drawn at all, so
// the name centres on the axis of the row (#577).
const subtitle = (a: Agent) => (a.hostname && a.hostname !== displayName(a) ? a.hostname : a.id === "local" ? "" : a.id);

function Arrow() {
  return (
    <svg className="card-arrow" width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.8" aria-hidden="true" focusable="false">
      <path strokeLinecap="round" strokeLinejoin="round" d="M7.5 5l5 5-5 5" />
    </svg>
  );
}

// Selection is what a view needs to let a person tick nodes (#883): only drawn
// for those who may update. A node that a run works on shows its bar under it.
export interface Selection {
  selected: Set<string>;
  toggle: (id: string) => void;
  progressOf: (id: string) => NodeProgress | null;
}

// Selectable wraps a node's card or row with its tick and its progress bar. The
// tick is beside the link, not inside it: a control inside a link would open the node.
function Selectable({ agent, select, children }: { agent: Agent; select?: Selection; children: ReactNode }) {
  const t = useT();
  if (!select) return <>{children}</>;
  const progress = select.progressOf(agent.id);
  return (
    <div className={`select-item${select.selected.has(agent.id) ? " selected" : ""}`}>
      <SelectBox checked={select.selected.has(agent.id)} label={t("bulk.select", { name: displayName(agent) })} onChange={() => select.toggle(agent.id)} />
      {children}
      {progress && <NodeProgressBar progress={progress} />}
    </div>
  );
}

export function GridView({ agents, typeOf, select }: { agents: Agent[]; typeOf: (a: Agent) => NodeTypeId; select?: Selection }) {
  const t = useT();
  return (
    <div className="servers-grid">
      {agents.map((a) => {
        const type = typeOf(a);
        const online = a.status === "connected" || a.status === "stale";
        return (
          <Selectable key={a.id} agent={a} select={select}>
          <a className={`server-card${online ? "" : " offline-card"}`} href={serverHref(a.id)} aria-label={t("nodes.open", { name: displayName(a) })}>
            <div>
              <div className="card-top">
                <div className="card-identity">
                  <div className={`card-logo role-icon-box role-${type}`}>
                    <NodeIcon type={type} size={23} />
                  </div>
                  <div style={{ minWidth: 0 }}>
                    <div className="card-name">{displayName(a)}</div>
                    {subtitle(a) && <div className="card-sub">{subtitle(a)}</div>}
                  </div>
                </div>
                <StatusPill agent={a} />
              </div>
              <div className="card-meta-row">
                <StatusBadge variant="role" role={type}>{t(nodeTypeDef(type).label)}</StatusBadge>
                <span className="last-contact" title={t("servers.fact.lastContact")}>
                  {lastContact(a, t)}
                </span>
              </div>
            </div>
            <div className="card-footer">
              <UpdateBadges agent={a} />
              <Arrow />
            </div>
          </a>
          </Selectable>
        );
      })}
    </div>
  );
}

export function CompactView({ agents, typeOf, select }: { agents: Agent[]; typeOf: (a: Agent) => NodeTypeId; select?: Selection }) {
  const t = useT();
  return (
    <div className="servers-list">
      {agents.map((a) => {
        const type = typeOf(a);
        const online = a.status === "connected" || a.status === "stale";
        return (
          <Selectable key={a.id} agent={a} select={select}>
          <a className={`server-row${online ? "" : " offline-card"}`} href={serverHref(a.id)} aria-label={t("nodes.open", { name: displayName(a) })}>
            <div className="card-identity">
              <div className={`row-logo role-icon-box role-${type}`}>
                <NodeIcon type={type} size={19} />
              </div>
              <div style={{ minWidth: 0 }}>
                <div className="card-name">{displayName(a)}</div>
                {subtitle(a) && <div className="card-sub">{subtitle(a)}</div>}
              </div>
            </div>
            <div>
              <StatusBadge variant="role" role={type}>{t(nodeTypeDef(type).label)}</StatusBadge>
            </div>
            <div className="row-status-col">
              <StatusPill agent={a} />
              <span className="last-contact">{lastContact(a, t)}</span>
            </div>
            <UpdateBadges agent={a} />
            <Arrow />
          </a>
          </Selectable>
        );
      })}
    </div>
  );
}
