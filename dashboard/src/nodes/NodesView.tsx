import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import type { Agent } from "../api";
import { agentRole, displayName, needsUpdate } from "../AgentList";
import { useT, type MessageKey } from "../i18n";
import { NODE_TYPES, NodeIcon, nodeTypeDef, useNodeTypes, type NodeTypeId } from "../nodeTypes";
import { BulkBar, Button, icons, Input, Dot, Box, Text, EmptyState } from "../components";
import { useCan } from "../session";
import { Topology } from "../NodesTopology";
import { BulkActions, BulkStatus, useBulkUpdates } from "./BulkUpdates";
import { CompactView, GridView } from "./NodeViews";

// Over 300 lines on purpose: one control bar and its three views share the search, the
// filters and the chosen view.

// The Nodes page of the design system v3: one control bar (search, how many
// nodes are shown, filter, three views) and the nodes as cards, as a compact
// list or as the map of the mesh. A node opens in a window over the page.

export type ViewMode = "grid" | "compact" | "topology";

const VIEW_KEY = "regulus.nodesView";

function savedView(): ViewMode {
  try {
    const v = window.localStorage.getItem(VIEW_KEY);
    if (v === "grid" || v === "compact" || v === "topology") return v;
  } catch {
    // no storage
  }
  return "grid";
}

type StatusFilter = "all" | Agent["status"] | "update";

const STATUS_OPTIONS: { id: StatusFilter; label: MessageKey; dot?: string }[] = [
  { id: "all", label: "nodes.filter.all" },
  { id: "connected", label: "servers.status.online" },
  { id: "stale", label: "servers.status.stale" },
  { id: "offline", label: "servers.status.offline" },
  { id: "incompatible", label: "servers.status.incompatible" },
  { id: "revoked", label: "servers.status.revoked" },
  { id: "update", label: "nodes.filter.update", dot: "var(--accent-mesh)" },
];

interface Filters {
  search: string;
  status: StatusFilter;
  type: NodeTypeId | "all";
}

const NO_FILTERS: Filters = { search: "", status: "all", type: "all" };

// NodesView is the control bar and the three views. It does not load
// anything: the page gives it the servers.
export function NodesView({ agents, actions, belowControls }: { agents: Agent[]; actions?: ReactNode; belowControls?: ReactNode }) {
  const t = useT();
  const typeOf = useNodeTypes();
  const [view, setViewState] = useState<ViewMode>(savedView);
  const [filters, setFilters] = useState<Filters>(NO_FILTERS);
  const [filterOpen, setFilterOpen] = useState(false);
  const searchRef = useRef<HTMLInputElement>(null);
  const filterWrapper = useRef<HTMLDivElement>(null);
  // The nodes ticked for a group action (#883). It needs core.update; without
  // it no checkbox is drawn. It survives a change of filter or view.
  const canUpdate = useCan("core.update");
  const [picked, setSelected] = useState<Set<string>>(() => new Set());
  const clearSelection = () => setSelected((cur) => (cur.size === 0 ? cur : new Set()));
  // A node that is gone cannot stay ticked.
  const selected = useMemo(() => {
    const ids = new Set(agents.map((a) => a.id));
    return new Set([...picked].filter((id) => ids.has(id)));
  }, [picked, agents]);

  const setView = (v: ViewMode) => {
    setViewState(v);
    try {
      window.localStorage.setItem(VIEW_KEY, v);
    } catch {
      // not saved
    }
  };

  // "/" jumps to the search box, as the design says.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const el = document.activeElement;
      const typing = el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement || el instanceof HTMLSelectElement;
      if (e.key === "/" && !typing && !document.querySelector("[role='dialog']")) {
        e.preventDefault();
        searchRef.current?.focus();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  useEffect(() => {
    if (!filterOpen) return;
    const onDown = (e: MouseEvent) => {
      if (filterWrapper.current && !filterWrapper.current.contains(e.target as Node)) setFilterOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setFilterOpen(false);
    };
    document.addEventListener("mousedown", onDown);
    window.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      window.removeEventListener("keydown", onKey);
    };
  }, [filterOpen]);

  // Escape clears the selection, unless it is closing something else.
  useEffect(() => {
    if (selected.size === 0) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || filterOpen || document.querySelector("[role='dialog']")) return;
      const el = document.activeElement;
      if ((el instanceof HTMLInputElement && el.type !== "checkbox") || el instanceof HTMLTextAreaElement || el instanceof HTMLSelectElement) return;
      setSelected(new Set());
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [selected.size, filterOpen]);

  const matches = (a: Agent): boolean => {
    const q = filters.search.trim().toLowerCase();
    if (q) {
      const type = typeOf(a);
      const hay = [displayName(a), a.id, a.hostname, a.os_version ?? a.os, t(nodeTypeDef(type).label), agentRole(a)].join(" ").toLowerCase();
      if (!hay.includes(q)) return false;
    }
    if (filters.status === "update") {
      if (!needsUpdate(a)) return false;
    } else if (filters.status !== "all" && a.status !== filters.status) return false;
    if (filters.type !== "all" && typeOf(a) !== filters.type) return false;
    return true;
  };

  const shown = agents.filter(matches);
  const bulk = useBulkUpdates({ agents, enabled: canUpdate, selected, clear: clearSelection });
  const shownSelected = shown.filter((a) => selected.has(a.id)).length;
  const toggle = (id: string) =>
    setSelected((cur) => {
      const next = new Set(cur);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  const toggleAll = () =>
    setSelected((cur) => {
      const next = new Set(cur);
      if (shownSelected === shown.length) for (const a of shown) next.delete(a.id);
      else for (const a of shown) next.add(a.id);
      return next;
    });
  const select = canUpdate ? { selected, toggle, progressOf: bulk.progressOf } : undefined;
  const activeFilters = (filters.status !== "all" ? 1 : 0) + (filters.type !== "all" ? 1 : 0);
  const typeCounts = new Map<NodeTypeId, number>();
  for (const a of agents) typeCounts.set(typeOf(a), (typeCounts.get(typeOf(a)) ?? 0) + 1);

  const viewButton = (id: ViewMode, label: MessageKey, svg: ReactNode) => (
    <Button className="view-btn" aria-pressed={view === id} aria-label={t(label)} title={t(label)} onClick={() => setView(id)}>
      {svg}
    </Button>
  );
  const viewIcon = (d: ReactNode) => (
    <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" aria-hidden="true" focusable="false">
      {d}
    </svg>
  );

  return (
    <>
      <section className="control-bar nodes-bar" aria-label={t("nodes.controls")}>
        <div className="search-box">
          <span className="search-icon" aria-hidden="true">
            {viewIcon(
              <>
                <circle cx="9" cy="9" r="5.5" />
                <path d="M13.5 13.5L17 17" />
              </>,
            )}
          </span>
          <Input
            ref={searchRef}
            className="search-input"
            type="search"
            role="searchbox"
            aria-label={t("nodes.search")}
            placeholder={t("nodes.search")}
            autoComplete="off"
            value={filters.search}
            onChange={(e) => setFilters({ ...filters, search: e.target.value })}
          />
          {filters.search ? (
            <Button className="clear-search-btn" aria-label={t("nodes.clearSearch")} title={t("nodes.clearSearch")} onClick={() => setFilters({ ...filters, search: "" })}>
              {viewIcon(<path d="M6 6l8 8M14 6l-8 8" />)}
            </Button>
          ) : (
            <kbd className="shortcut-kbd" aria-hidden="true">
              /
            </kbd>
          )}
          <span className="search-sep" aria-hidden="true" />
          <div className="filter-wrapper" ref={filterWrapper}>
            <Button
              className={`icon-btn search-filter-btn${filterOpen || activeFilters > 0 ? " active" : ""}`}
              aria-haspopup="true"
              aria-expanded={filterOpen}
              aria-controls={filterOpen ? "nodes-filter" : undefined}
              aria-label={t("nodes.filter.button")}
              title={t("nodes.filter.title")}
              onClick={() => setFilterOpen((v) => !v)}
            >
              {viewIcon(<path d="M3 4.5h14l-5.2 6.2v4.3l-3.6 1.5v-5.8L3 4.5Z" />)}
              {activeFilters > 0 && <span className="filter-badge">{activeFilters}</span>}
            </Button>
            {filterOpen && (
            <div id="nodes-filter" className="floating-menu filter-popover open" role="group" aria-label={t("nodes.filter.title")}>
              <span className="popover-title">{t("nodes.filter.status")}</span>
              <div className="status-chips-grid">
                {STATUS_OPTIONS.map((o) => (
                  <Button key={o.id} className="filter-chip" aria-pressed={filters.status === o.id} onClick={() => setFilters({ ...filters, status: o.id })}>
                    {o.dot && <Dot color={o.dot} />}
                    <span>{t(o.label)}</span>
                  </Button>
                ))}
              </div>
              <Box className="menu-divider" mt={14} mb={14} />
              <span className="popover-title">{t("nodes.filter.type")}</span>
              <div className="role-list">
                <Button className="role-option" aria-pressed={filters.type === "all"} onClick={() => setFilters({ ...filters, type: "all" })}>
                  <span className="role-option-left">
                    <span className="role-mini-icon role-icon-box neutral">
                      {icons.nodes}
                    </span>
                    <span>{t("nodes.filter.allTypes")}</span>
                  </span>
                  <span className="count">{agents.length}</span>
                </Button>
                {NODE_TYPES.map((n) => (
                  <Button key={n.id} className="role-option" aria-pressed={filters.type === n.id} onClick={() => setFilters({ ...filters, type: n.id })}>
                    <span className="role-option-left">
                      <span className={`role-mini-icon role-icon-box role-${n.id}`}>
                        <NodeIcon type={n.id} size={15} />
                      </span>
                      <span>{t(n.label)}</span>
                    </span>
                    <span className="count">{typeCounts.get(n.id) ?? 0}</span>
                  </Button>
                ))}
              </div>
              {activeFilters > 0 && (
                <Button className="popover-reset-btn" onClick={() => setFilters({ ...filters, status: "all", type: "all" })}>
                  {t("nodes.filter.reset")}
                </Button>
              )}
            </div>
            )}
          </div>
        </div>

        <div className="control-actions">
          <div className="counter-chip" title={t("nodes.counterTitle")} role="status" aria-label={t("nodes.counter", { shown: shown.length, total: agents.length })}>
            <strong>{shown.length}</strong>
            <span aria-hidden="true">/</span>
            <span aria-hidden="true">{agents.length}</span>
            <span className="counter-label" aria-hidden="true">
              {t("nodes.counterLabel")}
            </span>
          </div>

          <div className="view-switcher" role="group" aria-label={t("nodes.view")}>
            {viewButton(
              "grid",
              "nodes.view.grid",
              viewIcon(
                <>
                  <rect x="3" y="3" width="6" height="6" rx="1.3" />
                  <rect x="11" y="3" width="6" height="6" rx="1.3" />
                  <rect x="3" y="11" width="6" height="6" rx="1.3" />
                  <rect x="11" y="11" width="6" height="6" rx="1.3" />
                </>,
              ),
            )}
            {viewButton("compact", "nodes.view.compact", viewIcon(<path d="M3.5 5.5h13M3.5 10h13M3.5 14.5h13" />))}
            {viewButton(
              "topology",
              "nodes.view.topology",
              viewIcon(
                <>
                  <circle cx="4.5" cy="10" r="2" />
                  <circle cx="15" cy="5" r="2" />
                  <circle cx="15" cy="15" r="2" />
                  <path d="M6.4 9.1L13.1 5.9M6.4 10.9L13.1 14.1" />
                </>,
              ),
            )}
          </div>
          {actions}
        </div>
      </section>
      {belowControls}
      {canUpdate && view !== "topology" && shown.length > 0 && (
        <BulkBar
          label={t("bulk.toolbar")}
          selectAll={t("bulk.selectAll")}
          allChecked={shownSelected === shown.length}
          someChecked={shownSelected > 0}
          onToggleAll={toggleAll}
          count={selected.size}
          countText={selected.size > shownSelected ? t("bulk.selectedHidden", { count: selected.size, hidden: selected.size - shownSelected }) : t("bulk.selected", { count: selected.size })}
          clearText={t("bulk.clear")}
          onClear={clearSelection}
        >
          <BulkActions bulk={bulk} />
        </BulkBar>
      )}
      {canUpdate && <BulkStatus bulk={bulk} />}
      {canUpdate && bulk.dialogs()}

      <section id="nodes-container" aria-live="polite" aria-label={t("nodes.title")}>
        {agents.length === 0 ? (
          <p>{t("servers.list.noServers")}</p>
        ) : view === "topology" ? (
          <Topology agents={agents} matches={activeFilters === 0 && !filters.search.trim() ? null : matches} typeOf={typeOf} />
        ) : shown.length === 0 && agents.length > 0 ? (
          <EmptyState
            icon={viewIcon(<><circle cx="9" cy="9" r="5.5" /><path d="M13.5 13.5L17 17" /></>)}
            action={
              <Button onClick={() => setFilters(NO_FILTERS)}>
                {t("nodes.filter.reset")}
              </Button>
            }
          >
            <Text as="div" size={14} weight={600}>{t("nodes.empty.title")}</Text>
            <Text as="div" className="empty-body">{t("nodes.empty.body")}</Text>
          </EmptyState>
        ) : view === "compact" ? (
          <CompactView agents={shown} typeOf={typeOf} select={select} />
        ) : (
          <GridView agents={shown} typeOf={typeOf} select={select} />
        )}
      </section>
    </>
  );
}
