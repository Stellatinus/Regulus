import { useEffect, useRef, useState } from "react";
import { displayName, lastContact, statusLabel } from "../AgentList";
import { can, fetchPluginUIs, PLUGINS_CHANGED_EVENT, type Agent, type PluginUI } from "../api";
import { useSession } from "../session";
import { Button } from "../components";
import { daysLeft } from "../CertificateBanner";
import { General } from "../NodeGeneral";
import { PowerButtons } from "../NodePower";
import { FilesPart, TerminalPart } from "../NodeAccess";
import { InventoryPart } from "../NodeInventory";
import { useLanguage, useT, type MessageKey } from "../i18n";
import { PluginFrame } from "../PluginFrame";
import { usePluginsVersion } from "../LiveProvider";
import { NodeIcon, nodeTypeDef, useNodeTypes } from "../nodeTypes";
import { EditNode } from "./EditNode";
import { CloseIcon } from "./ServerPage";

// A tab is one of the node window's own parts, or a plugin's ("plugin:<id>", #21).
type Part = "general" | "inventory" | "terminal" | "files" | `plugin:${string}`;

// The plugins that add a tab to the node window. A failed or odd answer is no
// plugin: the window must work without them.
function usePluginTabs(): PluginUI[] {
  const [plugins, setPlugins] = useState<PluginUI[]>([]);
  // The store sends PLUGINS_CHANGED_EVENT after an install, update or removal:
  // the tabs follow without a reload.
  const [version, setVersion] = useState(0);
  // The hub also says over the live stream that the plugins changed (#521): a
  // window open during an install in another window or by another
  // administrator reads the tabs again.
  const livePlugins = usePluginsVersion();
  useEffect(() => {
    const again = () => setVersion((n) => n + 1);
    window.addEventListener(PLUGINS_CHANGED_EVENT, again);
    return () => window.removeEventListener(PLUGINS_CHANGED_EVENT, again);
  }, []);
  useEffect(() => {
    const controller = new AbortController();
    fetchPluginUIs(controller.signal).then(
      (list) => setPlugins(Array.isArray(list) ? list.filter((p) => p.node_tab) : []),
      () => undefined,
    );
    return () => controller.abort();
  }, [version, livePlugins]);
  return plugins;
}

// The Disks plugin replaces the core's Physical disks panel (#497): with it
// installed the panel is not drawn, so the same disks are not shown twice.
const hasDisksPlugin = (plugins: PluginUI[]) => plugins.some((p) => p.id === "disks" && p.node_tab?.id === "disks");

export function NodeWindow({
  agent,
  canManage,
  canSeeDisks,
  onChanged,
  onClose,
}: {
  agent: Agent;
  canManage: boolean;
  canSeeDisks: boolean;
  onChanged: () => void;
  onClose: () => void;
}) {
  const t = useT();
  const typeOf = useNodeTypes();
  const type = typeOf(agent);
  const { lang } = useLanguage();
  const session = useSession();
  const allTabs = usePluginTabs();
  // A tab that needs a permission the person lacks is not drawn (#629); the
  // hub refuses its calls anyway.
  const pluginTabs = allTabs.filter((p) => !p.node_tab?.permission || can(session?.user, p.node_tab.permission));
  const [part, setPart] = useState<Part>("general");
  const [editing, setEditing] = useState(false);
  const parts: { id: Part; label?: MessageKey; text?: string; icon: React.ReactNode }[] = [
    { id: "general", label: "nodes.part.general", icon: <><rect x="3" y="3" width="6" height="6" rx="1.3" /><rect x="11" y="3" width="6" height="6" rx="1.3" /><rect x="3" y="11" width="6" height="6" rx="1.3" /><rect x="11" y="11" width="6" height="6" rx="1.3" /></> },
    ...pluginTabs.map((p) => ({
      id: `plugin:${p.id}` as Part,
      text: (lang === "it" ? p.node_tab?.title.it : p.node_tab?.title.en) ?? p.id,
      icon: <><rect x="3.5" y="4" width="13" height="4.5" rx="1.3" /><rect x="3.5" y="11.5" width="13" height="4.5" rx="1.3" /><circle cx="6.5" cy="6.25" r="0.8" fill="currentColor" /><circle cx="6.5" cy="13.75" r="0.8" fill="currentColor" /></>,
    })),
    // The inventory (#62) is only drawn for a role with inventory.system.
    ...(can(session?.user, "inventory.system")
      ? [{ id: "inventory" as Part, label: "nodes.part.inventory" as MessageKey, icon: <><rect x="4" y="3" width="12" height="14" rx="1.6" /><path strokeLinecap="round" d="M7 7h6M7 10h6M7 13h4" /></> }]
      : []),
    { id: "terminal", label: "nodes.part.terminal", icon: <><rect x="3" y="4" width="14" height="12" rx="2" /><path strokeLinecap="round" strokeLinejoin="round" d="M6.5 8.5L9 10.5 6.5 12.5M10.5 12.5h3" /></> },
    { id: "files", label: "nodes.part.files", icon: <path strokeLinejoin="round" d="M3 5.5A1.5 1.5 0 0 1 4.5 4h3.6l1.5 1.7h5.9A1.5 1.5 0 0 1 17 7.2v7.3a1.5 1.5 0 0 1-1.5 1.5h-11A1.5 1.5 0 0 1 3 14.5v-9Z" /> },
  ];
  const certDays = agent.cert_not_after ? daysLeft(agent.cert_not_after) : null;
  const tabs = useRef<(HTMLButtonElement | null)[]>([]);
  // The tabs are a roving group: arrows move between them, Home and End go to the ends.
  const onTabKey = (e: React.KeyboardEvent, index: number) => {
    const to = e.key === "ArrowRight" ? index + 1 : e.key === "ArrowLeft" ? index - 1 : e.key === "Home" ? 0 : e.key === "End" ? parts.length - 1 : null;
    if (to === null) return;
    e.preventDefault();
    const next = (to + parts.length) % parts.length;
    setPart(parts[next].id);
    tabs.current[next]?.focus();
  };
  return (
    <>
      <div className="node-head">
        <div className="node-head-left">
          <div className={`node-logo role-icon-box role-${type}`}>
            <NodeIcon type={type} size={28} />
          </div>
          <div style={{ minWidth: 0 }}>
            <div className="node-title-row">
              <h2 id="server-heading" className="node-name">
                {displayName(agent)}
              </h2>
              <span className={`role-pill role-${type}`}>{t(nodeTypeDef(type).label)}</span>
              <span className={`status-pill ${agent.status}`}>
                <span className={`status-dot ${agent.status}`} aria-hidden="true" />
                {statusLabel(agent, t)}
              </span>
            </div>
            <div className="node-sub-row">
              {agent.hostname && (
                <>
                  <span className="mono">{agent.hostname}</span>
                  <span aria-hidden="true">·</span>
                </>
              )}
              <span>
                {t("servers.fact.lastContact")}: <strong style={{ color: "var(--ink)", fontWeight: 500 }}>{lastContact(agent, t)}</strong>
              </span>
            </div>
          </div>
        </div>
        <div className="node-head-right">
          <Button className="node-edit" aria-label={t("nodes.edit.open")} title={t("nodes.edit.open")} onClick={() => setEditing(true)}>
            <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
              <path d="M12.5 4.5l3 3M4 16l.8-3.2L13.6 4a1.4 1.4 0 0 1 2 0l.4.4a1.4 1.4 0 0 1 0 2L7.2 15.2 4 16z" />
            </svg>
          </Button>
          {can(session?.user, "servers.power") && <PowerButtons agent={agent} onChanged={onChanged} />}
          <Button className="node-close" aria-label={t("nodes.window.close")} title={t("nodes.window.close")} onClick={onClose}>
            <CloseIcon />
          </Button>
        </div>
      </div>
      <div className="node-tabs-bar">
        <div className="node-tabs-list" role="tablist" aria-label={t("nodes.part.label")}>
          {parts.map((p, i) => (
            <Button
              key={p.id}
              ref={(el) => {
                tabs.current[i] = el;
              }}
              role="tab"
              className="node-tab-btn"
              aria-selected={part === p.id}
              tabIndex={part === p.id ? 0 : -1}
              onClick={() => setPart(p.id)}
              onKeyDown={(e) => onTabKey(e, i)}
            >
              <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" aria-hidden="true" focusable="false">
                {p.icon}
              </svg>
              <span>{p.text ?? (p.label ? t(p.label) : "")}</span>
            </Button>
          ))}
        </div>
        {agent.version && (
          <span className="node-tabs-note">
            {certDays !== null && agent.id !== "local" ? t("nodes.tabs.agentCert", { version: agent.version, days: certDays }) : t("nodes.tabs.agent", { version: agent.version })}
          </span>
        )}
      </div>
      {part === "general" && <General agent={agent} canSeeDisks={canSeeDisks && !hasDisksPlugin(allTabs)} />}
      {pluginTabs.map((p) => part === `plugin:${p.id}` && <PluginFrame key={p.id} plugin={p} node={agent.id} />)}
      {part === "inventory" && <InventoryPart agentId={agent.id} />}
      {part === "terminal" && <TerminalPart agent={agent} />}
      {part === "files" && <FilesPart agent={agent} />}
      {editing && <EditNode agent={agent} canManage={canManage} onClose={() => setEditing(false)} onSaved={onChanged} />}
    </>
  );
}
