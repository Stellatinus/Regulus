import { useCallback, useEffect, useRef, useState } from "react";
import { displayName, lastContact, statusLabel } from "./AgentList";
import {
  ApiError,
  can,
  fetchAgent,
  fetchPluginUIs,
  PLUGINS_CHANGED_EVENT,
  renameAgent,
  revokeAgent,
  type Agent,
  type PluginUI,
} from "./api";
import { serverIdFromHash } from "./route";
import { useSession } from "./session";
import { errorMessage } from "./useApiList";
import { ConfirmButton, Layer } from "./components";
import { UninstallCommand } from "./UninstallCommand";
import { daysLeft } from "./CertificateBanner";
import { General } from "./NodeGeneral";
import { PowerButtons } from "./NodePower";
import { FilesPart, TerminalPart } from "./NodeAccess";
import { useLanguage, useT, type MessageKey } from "./i18n";
import { PluginFrame } from "./PluginFrame";
import { usePluginsVersion } from "./LiveProvider";
import { NodeIcon, NODE_TYPES, nodeTypeDef, naturalType, savedNodeType, setNodeType, useNodeTypes, type NodeTypeId } from "./nodeTypes";

const REFRESH_MS = 5000;

type State =
  | { kind: "loading" }
  | { kind: "missing" }
  | { kind: "error"; message: string }
  | { kind: "ready"; agent: Agent };

// ServerPage is the window of one server, over the Nodes page, as design v3.2
// draws it: a header with the node's name, type, state and actions, the bar of
// its parts (General, the plugins' tabs, SSH terminal, File editor) and the
// part chosen. It loads the server itself and
// reads it again every few seconds.
export function ServerPage({
  id = serverIdFromHash(window.location.hash),
}: {
  id?: string;
}) {
  const t = useT();
  const session = useSession();
  const expired = session?.expired;
  const [state, setState] = useState<State>({ kind: "loading" });
  const [round, setRound] = useState(0);
  const reload = useCallback(() => setRound((n) => n + 1), []);

  useEffect(() => {
    const controller = new AbortController();
    const load = () =>
      fetchAgent(id, controller.signal).then(
        (agent) => setState({ kind: "ready", agent }),
        (err: unknown) => {
          if (controller.signal.aborted) return;
          if (err instanceof ApiError && err.status === 401) return expired?.();
          if (err instanceof ApiError && err.status === 404)
            return setState({ kind: "missing" });
          setState({ kind: "error", message: errorMessage(err) });
        },
      );
    void load();
    const timer = setInterval(() => void load(), REFRESH_MS);
    return () => {
      controller.abort();
      clearInterval(timer);
    };
  }, [id, round, expired]);

  const close = useCallback(() => {
    window.location.hash = "#/servers";
  }, []);
  const windowRef = useRef<HTMLDivElement>(null);

  // The window takes the keyboard: Escape closes it, the page behind does not
  // scroll, and focus goes back to where it was when it closes.
  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    windowRef.current?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !document.querySelector(".edit-backdrop")) close();
    };
    window.addEventListener("keydown", onKey);
    const overflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      window.removeEventListener("keydown", onKey);
      document.body.style.overflow = overflow;
      previous?.focus?.();
    };
  }, [close]);

  return (
    <Layer>
      <div
        className="node-backdrop"
        onMouseDown={(e) => {
          if (e.target === e.currentTarget) close();
        }}
      >
        <div ref={windowRef} className="node-window" role="dialog" aria-modal="true" aria-labelledby="server-heading" tabIndex={-1}>
          {state.kind === "ready" ? (
            <NodeWindow
              agent={state.agent}
              canManage={can(session?.user, "servers.manage")}
              canSeeDisks={can(session?.user, "inventory.read")}
              onChanged={reload}
              onClose={close}
            />
          ) : (
            <>
              <div className="node-head">
                <h2 id="server-heading" className="node-name">
                  {state.kind === "missing" ? t("servers.server.notFound") : t("nodes.window.loading")}
                </h2>
                <button type="button" className="node-close" aria-label={t("nodes.window.close")} title={t("nodes.window.close")} onClick={close}>
                  <CloseIcon />
                </button>
              </div>
              <div className="node-body single">
                {state.kind === "loading" && <p>{t("servers.loading")}</p>}
                {state.kind === "error" && <p role="alert">{t("servers.server.loadError", { message: state.message })}</p>}
                {state.kind === "missing" && <p>{t("servers.server.notFoundBody")}</p>}
              </div>
            </>
          )}
        </div>
      </div>
    </Layer>
  );
}

function CloseIcon() {
  return (
    <svg width="18" height="18" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.8" aria-hidden="true" focusable="false">
      <path strokeLinecap="round" d="M5 5l10 10M15 5L5 15" />
    </svg>
  );
}

// A tab is one of the node window's own parts, or a plugin's ("plugin:<id>", #21).
type Part = "general" | "terminal" | "files" | `plugin:${string}`;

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

function NodeWindow({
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
          <button type="button" className="node-edit" aria-label={t("nodes.edit.open")} title={t("nodes.edit.open")} onClick={() => setEditing(true)}>
            <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
              <path d="M12.5 4.5l3 3M4 16l.8-3.2L13.6 4a1.4 1.4 0 0 1 2 0l.4.4a1.4 1.4 0 0 1 0 2L7.2 15.2 4 16z" />
            </svg>
          </button>
          {can(session?.user, "servers.power") && <PowerButtons agent={agent} onChanged={onChanged} />}
          <button type="button" className="node-close" aria-label={t("nodes.window.close")} title={t("nodes.window.close")} onClick={onClose}>
            <CloseIcon />
          </button>
        </div>
      </div>
      <div className="node-tabs-bar">
        <div className="node-tabs-list" role="tablist" aria-label={t("nodes.part.label")}>
          {parts.map((p, i) => (
            <button
              key={p.id}
              ref={(el) => {
                tabs.current[i] = el;
              }}
              type="button"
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
            </button>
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
      {part === "terminal" && <TerminalPart agent={agent} />}
      {part === "files" && <FilesPart agent={agent} />}
      {editing && <EditNode agent={agent} canManage={canManage} onClose={() => setEditing(false)} onSaved={onChanged} />}
    </>
  );
}

// EditNode changes how a node is shown: its name (kept on the hub, for those
// who may manage servers) and its type (a look kept in this browser until the
// hub knows node types, #164). The name of the machine itself does not change.
function EditNode({ agent, canManage, onClose, onSaved }: { agent: Agent; canManage: boolean; onClose: () => void; onSaved: () => void }) {
  const t = useT();
  const natural = naturalType(agent);
  const fixed = natural === "hub" || natural === "hub-backup";
  const nameEditable = canManage && agent.id !== "local";
  const [name, setName] = useState(agent.name ?? "");
  const [type, setType] = useState<NodeTypeId | "auto">(savedNodeType(agent.id) ?? "auto");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  // Revoking is the one action the old Management section had besides the
  // rename (#515): it is here now, so the pencil is the only place to manage a
  // node. Not for the hub's own server, and not for one already revoked.
  const canRevoke = canManage && agent.id !== "local" && agent.status !== "revoked";

  const revoke = async () => {
    setError("");
    try {
      await revokeAgent(agent.id);
      onSaved();
      onClose();
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      if (nameEditable && name.trim() !== (agent.name ?? "")) await renameAgent(agent.id, name.trim());
      if (!fixed) setNodeType(agent.id, type);
      onSaved();
      onClose();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Layer>
      <div
        className="node-backdrop edit-backdrop"
        style={{ zIndex: 90 }}
        onMouseDown={(e) => {
          if (e.target === e.currentTarget) onClose();
        }}
        onKeyDown={(e) => {
          if (e.key === "Escape") onClose();
        }}
      >
        <form className="edit-dialog" role="dialog" aria-modal="true" aria-labelledby="edit-node-heading" onSubmit={(e) => void save(e)}>
          <h3 id="edit-node-heading">{t("nodes.edit.title", { name: displayName(agent) })}</h3>
          <label>
            {t("servers.server.nameLabel")}
            <input value={name} onChange={(e) => setName(e.target.value)} maxLength={64} placeholder={agent.hostname || agent.id} disabled={!nameEditable} autoFocus />
          </label>
          <p className="muted" style={{ marginTop: -6 }}>
            {nameEditable ? t("nodes.edit.nameHint") : t("nodes.edit.nameLocked")}
          </p>
          <span className="ws-section-title">{t("nodes.edit.type")}</span>
          {fixed ? (
            <p className="muted">{t("nodes.edit.typeFixed")}</p>
          ) : (
            <>
              <div className="type-grid" role="group" aria-label={t("nodes.edit.type")}>
                <button type="button" className="type-option" aria-pressed={type === "auto"} onClick={() => setType("auto")}>
                  <span className={`role-icon-box role-${natural}`}>
                    <NodeIcon type={natural} size={20} />
                  </span>
                  <span>{t("nodes.edit.typeAuto")}</span>
                </button>
                {NODE_TYPES.filter((n) => n.id !== "hub" && n.id !== "hub-backup").map((n) => (
                  <button key={n.id} type="button" className="type-option" aria-pressed={type === n.id} onClick={() => setType(n.id)}>
                    <span className={`role-icon-box role-${n.id}`}>
                      <NodeIcon type={n.id} size={20} />
                    </span>
                    <span>{t(n.label)}</span>
                  </button>
                ))}
              </div>
              <p className="muted">{t("nodes.edit.typeLocal")}</p>
            </>
          )}
          {canRevoke && (
            <>
              <span className="ws-section-title">{t("nodes.edit.danger")}</span>
              <p className="muted">{t("servers.server.revokeNote")}</p>
              <UninstallCommand />
              <ConfirmButton
                label={t("servers.server.revoke")}
                message={t("servers.server.revokeConfirm", { name: displayName(agent) })}
                confirmLabel={t("servers.server.revokeYes")}
                onConfirm={() => void revoke()}
              />
            </>
          )}
          {error && <p role="alert">{error}</p>}
          <div className="dialog-actions">
            <button type="button" onClick={onClose}>
              {t("ui.cancel")}
            </button>
            <button type="submit" disabled={busy}>
              {t("nodes.edit.save")}
            </button>
          </div>
        </form>
      </div>
    </Layer>
  );
}
