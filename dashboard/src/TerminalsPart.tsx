import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent, type KeyboardEvent } from "react";
import { ApiError, REAUTH_REQUIRED, apiErrorText, fetchQuickCommands, requestTerminalTicket, type Agent, type QuickCommand } from "./api";
import { useT } from "./i18n";
import { QuickCommandsEditor } from "./QuickCommandsEditor";
import { TerminalSession } from "./TerminalSession";
import {
  MAX_SHARED,
  MAX_TERMINALS,
  NAME_MAX,
  canChooseView,
  effectiveView,
  loadLayout,
  mainTerms,
  moveTerm,
  neighbour,
  newId,
  nextName,
  parkedTerms,
  saveLayout,
  shiftTerm,
  validName,
  visibleIds,
  type Layout,
  type ViewMode,
} from "./terminalLayout";
import { useMediaQuery } from "./ui";

// The phone width: always one terminal at a time.
export const PHONE = "(max-width: 640px)";

// The quick commands of the signed-in user, loaded once for all the terminals.
function useQuickCommands() {
  const [commands, setCommands] = useState<QuickCommand[]>([]);
  const [error, setError] = useState<string | null>(null);
  const t = useT();
  useEffect(() => {
    const controller = new AbortController();
    fetchQuickCommands(controller.signal).then(
      (list) => setCommands(list),
      (err: unknown) => {
        if (!controller.signal.aborted) setError(apiErrorText(t, err));
      },
    );
    return () => controller.abort();
    // the message language does not reload the list
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return { commands, error, setCommands };
}

// The terminals of a node: a bar of tabs, the area they are drawn in, and the
// dock for the ones set aside. Every terminal keeps one TerminalSession for as
// long as it exists, in the order it was made; its place on screen is only CSS
// (order, hidden), so a reorder, parking or a change of view never remounts it
// and the session (socket and xterm instance) is not interrupted.
export function TerminalsPart({ agent, username }: { agent: Agent; username: string }) {
  const t = useT();
  const narrow = useMediaQuery(PHONE);
  const quick = useQuickCommands();
  const [editing, setEditing] = useState(false);

  // The saved layout; a node seen for the first time gets one terminal, opened
  // at once. The terminals of a saved layout wait for the button.
  const [initial] = useState(() => {
    const saved = loadLayout(agent.id);
    if (saved.terms.length > 0) return { layout: saved, fresh: [] as string[] };
    const id = newId();
    const layout: Layout = { terms: [{ id, name: `${t("nodes.terminal.tabs.defaultName")} 1` }], parked: [], view: null, selected: id };
    return { layout, fresh: [id] };
  });
  const [layout, setLayout] = useState<Layout>(initial.layout);
  // Ids in the order the terminals were made; never reordered.
  const [made, setMade] = useState<string[]>(() => initial.layout.terms.map((x) => x.id));
  const [fresh, setFresh] = useState<string[]>(initial.fresh);
  const [activity, setActivity] = useState<string[]>([]);

  useEffect(() => saveLayout(agent.id, layout), [agent.id, layout]);

  const main = mainTerms(layout);
  const parked = parkedTerms(layout);
  const view = effectiveView(layout.view, main.length, narrow);
  const shown = useMemo(() => visibleIds(layout, narrow), [layout, narrow]);
  const selectedId = main.find((x) => x.id === layout.selected)?.id ?? main[0]?.id ?? null;

  // What comes on screen has been seen: its dot goes (state adjusted while
  // rendering, as React advises for a value derived from another).
  const [prevShown, setPrevShown] = useState(shown);
  if (prevShown !== shown) {
    setPrevShown(shown);
    setActivity((a) => (a.some((id) => shown.includes(id)) ? a.filter((id) => !shown.includes(id)) : a));
  }

  const update = useCallback((fn: (l: Layout) => Layout) => setLayout((l) => fn(l)), []);

  // A new terminal: the identity is confirmed first (the ticket request asks
  // for the step-up when the proof is old), and the tab is made only after
  // that. Cancelling leaves the window as it was, with no tab and no error
  // (#701). The ticket is handed to the new tab, which uses it to connect.
  const [tickets, setTickets] = useState<Record<string, string>>({});
  const [adding, setAdding] = useState(false);
  const [addError, setAddError] = useState<string | null>(null);
  const add = async () => {
    if (adding || layout.terms.length >= MAX_TERMINALS) return;
    setAdding(true);
    setAddError(null);
    let ticket: string;
    try {
      ticket = await requestTerminalTicket(agent.id);
    } catch (err) {
      setAdding(false);
      if (!(err instanceof ApiError && err.code === REAUTH_REQUIRED)) setAddError(apiErrorText(t, err));
      return;
    }
    setAdding(false);
    const id = newId();
    const name = nextName(layout.terms, t("nodes.terminal.tabs.defaultName"));
    setTickets((m) => ({ ...m, [id]: ticket }));
    setMade((m) => [...m, id]);
    setFresh((f) => [...f, id]);
    update((l) => ({ ...l, terms: [...l.terms, { id, name }], selected: id }));
  };

  const close = (id: string) => {
    setMade((m) => m.filter((x) => x !== id));
    setActivity((a) => a.filter((x) => x !== id));
    update((l) => {
      const next = { ...l, terms: l.terms.filter((x) => x.id !== id), parked: l.parked.filter((x) => x !== id) };
      return l.selected === id ? { ...next, selected: neighbour(l, id) } : next;
    });
  };

  const park = (id: string) =>
    update((l) => {
      if (l.parked.includes(id)) return l;
      const next = { ...l, parked: [...l.parked, id] };
      return l.selected === id || l.selected === null ? { ...next, selected: neighbour(l, id) } : next;
    });

  const restore = (id: string) => update((l) => ({ ...l, parked: l.parked.filter((x) => x !== id), selected: id }));

  const select = (id: string) => update((l) => (l.selected === id ? l : { ...l, selected: id }));
  const setView = (v: ViewMode) => update((l) => ({ ...l, view: v }));

  // Renaming one tab at a time.
  const [renaming, setRenaming] = useState<string | null>(null);
  const [draft, setDraft] = useState("");
  const startRename = (id: string, name: string) => {
    setRenaming(id);
    setDraft(name);
  };
  const commitRename = () => {
    if (renaming !== null && validName(draft)) {
      const id = renaming;
      const name = draft.trim();
      update((l) => ({ ...l, terms: l.terms.map((x) => (x.id === id ? { ...x, name } : x)) }));
    }
    setRenaming(null);
  };

  // Drag and drop of the tabs: one tab at a time, over another tab (put it
  // there), over the dock (park it).
  const [dragging, setDragging] = useState<string | null>(null);
  // The id the dragged tab goes before; null = at the end of the main list.
  const [dropBefore, setDropBefore] = useState<string | null | undefined>(undefined);
  const [overDock, setOverDock] = useState(false);
  const endDrag = () => {
    setDragging(null);
    setDropBefore(undefined);
    setOverDock(false);
  };
  const overTab = (e: DragEvent, id: string) => {
    if (dragging === null) return;
    e.preventDefault();
    const box = e.currentTarget.getBoundingClientRect();
    const index = main.findIndex((x) => x.id === id);
    setDropBefore(e.clientX < box.left + box.width / 2 ? id : (main[index + 1]?.id ?? null));
  };
  const dropOnTabs = (e: DragEvent) => {
    if (dragging === null) return;
    e.preventDefault();
    const before = dropBefore === undefined ? null : dropBefore;
    update((l) => ({ ...l, terms: moveTerm(l.terms, dragging, before) }));
    endDrag();
  };
  const dropOnDock = (e: DragEvent) => {
    if (dragging === null) return;
    e.preventDefault();
    park(dragging);
    endDrag();
  };

  // Alt+Arrow keeps the focus on the moved tab.
  const tabButtons = useRef(new Map<string, HTMLButtonElement>());
  const refocus = useRef<string | null>(null);
  useEffect(() => {
    if (refocus.current !== null) {
      tabButtons.current.get(refocus.current)?.focus();
      refocus.current = null;
    }
  }, [layout]);

  const tabKey = (e: KeyboardEvent, id: string, name: string) => {
    const index = main.findIndex((x) => x.id === id);
    if (e.key === "F2") {
      e.preventDefault();
      startRename(id, name);
    } else if (e.altKey && (e.key === "ArrowLeft" || e.key === "ArrowRight")) {
      e.preventDefault();
      update((l) => ({ ...l, terms: shiftTerm(l, id, e.key === "ArrowLeft" ? -1 : 1) }));
      refocus.current = id;
    } else if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
      e.preventDefault();
      const to = main[(index + (e.key === "ArrowLeft" ? -1 : 1) + main.length) % main.length];
      select(to.id);
      refocus.current = to.id;
    }
  };

  const activeCount = main.length;
  const gridClass = view === "shared" ? `shared n${Math.min(activeCount, 4)}` : "single";

  return (
    <div className="node-body fill term-part">
      {addError !== null && (
        <div className="ssh-chain failed" role="alert">
          <span>{t("nodes.terminal.tabs.addError", { message: addError })}</span>
          <button type="button" className="ssh-chain-dismiss" onClick={() => setAddError(null)}>
            {t("nodes.terminal.quick.dismiss")}
          </button>
        </div>
      )}
      <div className="term-bar">
        <div
          className="term-tabs"
          role="tablist"
          aria-label={t("nodes.terminal.tabs.label")}
          title={t("nodes.terminal.tabs.reorderHint")}
          onDragOver={(e) => {
            if (dragging !== null && e.target === e.currentTarget) {
              e.preventDefault();
              setDropBefore(null);
            }
          }}
          onDrop={dropOnTabs}
        >
          {main.map((tm) => {
            const selected = tm.id === selectedId;
            const marker = dragging !== null && dropBefore === tm.id ? " drop-before" : "";
            const lastMarker = dragging !== null && dropBefore === null && main[main.length - 1].id === tm.id ? " drop-after" : "";
            return (
              <div
                key={tm.id}
                className={`term-tab${selected ? " selected" : ""}${dragging === tm.id ? " dragging" : ""}${marker}${lastMarker}`}
                draggable={renaming !== tm.id}
                onDragStart={(e) => {
                  setDragging(tm.id);
                  if (e.dataTransfer) {
                    e.dataTransfer.effectAllowed = "move";
                    e.dataTransfer.setData("text/plain", tm.id);
                  }
                }}
                onDragOver={(e) => overTab(e, tm.id)}
                onDrop={dropOnTabs}
                onDragEnd={endDrag}
              >
                {renaming === tm.id ? (
                  <input
                    className="term-tab-input"
                    value={draft}
                    maxLength={NAME_MAX}
                    autoFocus
                    aria-label={t("nodes.terminal.tabs.renameField", { max: NAME_MAX })}
                    aria-invalid={!validName(draft)}
                    onChange={(e) => setDraft(e.target.value)}
                    onFocus={(e) => e.currentTarget.select()}
                    onBlur={commitRename}
                    onKeyDown={(e) => {
                      if (e.key === "Enter") {
                        e.preventDefault();
                        commitRename();
                      } else if (e.key === "Escape") {
                        e.preventDefault();
                        e.stopPropagation();
                        setRenaming(null);
                      }
                    }}
                  />
                ) : (
                  <button
                    ref={(el) => {
                      if (el) tabButtons.current.set(tm.id, el);
                      else tabButtons.current.delete(tm.id);
                    }}
                    type="button"
                    role="tab"
                    className="term-tab-name"
                    aria-selected={selected}
                    tabIndex={selected ? 0 : -1}
                    onClick={() => select(tm.id)}
                    onDoubleClick={() => startRename(tm.id, tm.name)}
                    onKeyDown={(e) => tabKey(e, tm.id, tm.name)}
                  >
                    {tm.name}
                    {activity.includes(tm.id) && <span className="term-activity" role="img" aria-label={t("nodes.terminal.tabs.activity")} />}
                  </button>
                )}
                <button type="button" className="term-tab-btn" tabIndex={selected ? 0 : -1} aria-label={t("nodes.terminal.tabs.rename", { name: tm.name })} title={t("nodes.terminal.tabs.rename", { name: tm.name })} onClick={() => startRename(tm.id, tm.name)}>
                  <svg width="11" height="11" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
                    <path d="M12.5 4.5l3 3M4 16l.8-3.2L13.6 4a1.4 1.4 0 0 1 2 0l.4.4a1.4 1.4 0 0 1 0 2L7.2 15.2 4 16z" />
                  </svg>
                </button>
                <button type="button" className="term-tab-btn" tabIndex={selected ? 0 : -1} aria-label={t("nodes.terminal.tabs.park", { name: tm.name })} title={t("nodes.terminal.tabs.parkHint", { name: tm.name, max: MAX_SHARED })} onClick={() => park(tm.id)}>
                  <svg width="11" height="11" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
                    <path d="M10 4v11M5 11l5 5 5-5" />
                  </svg>
                </button>
                <button type="button" className="term-tab-btn" tabIndex={selected ? 0 : -1} aria-label={t("nodes.terminal.tabs.close", { name: tm.name })} title={t("nodes.terminal.tabs.close", { name: tm.name })} onClick={() => close(tm.id)}>
                  <svg width="11" height="11" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" aria-hidden="true" focusable="false">
                    <path d="M5 5l10 10M15 5L5 15" />
                  </svg>
                </button>
              </div>
            );
          })}
          <button
            type="button"
            className="term-tab-add"
            aria-label={t("nodes.terminal.tabs.new")}
            title={layout.terms.length >= MAX_TERMINALS ? t("nodes.terminal.tabs.max", { count: MAX_TERMINALS }) : t("nodes.terminal.tabs.new")}
            disabled={adding || layout.terms.length >= MAX_TERMINALS}
            onClick={() => void add()}
          >
            <svg width="13" height="13" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true" focusable="false">
              <path d="M10 4v12M4 10h12" />
            </svg>
          </button>
        </div>
        <div className="term-bar-right">
          {canChooseView(main.length, narrow) && (
            <div className="term-view" role="group" aria-label={t("nodes.terminal.view.label")}>
              <button type="button" aria-pressed={view === "shared"} title={t("nodes.terminal.view.sharedHint")} onClick={() => setView("shared")}>
                {t("nodes.terminal.view.shared")}
              </button>
              <button type="button" aria-pressed={view === "single"} title={t("nodes.terminal.view.singleHint")} onClick={() => setView("single")}>
                {t("nodes.terminal.view.single")}
              </button>
            </div>
          )}
          <button type="button" className="term-quick-edit" onClick={() => setEditing(true)}>
            {t("nodes.terminal.quick.edit")}
          </button>
        </div>
      </div>

      <div className={`term-stage ${gridClass}`} data-view={view} data-count={shown.length}>
        {made.map((id) => {
          const tm = layout.terms.find((x) => x.id === id);
          if (!tm) return null;
          const at = shown.indexOf(id);
          const visible = at >= 0;
          return (
            <div
              key={id}
              className={`term-pane${id === selectedId && view === "shared" && shown.length > 1 ? " active" : ""}`}
              hidden={!visible}
              data-terminal={tm.name}
              style={visible ? { order: at, gridColumn: view === "shared" && shown.length === 3 && at === 2 ? "1 / -1" : undefined } : undefined}
              onMouseDown={() => select(id)}
            >
              <TerminalSession
                agent={agent}
                username={username}
                name={tm.name}
                visible={visible}
                autoOpen={fresh.includes(id)}
                initialTicket={tickets[id]}
                quick={quick.commands}
                quickError={quick.error}
                onOutput={() => setActivity((a) => (a.includes(id) ? a : [...a, id]))}
                onClose={() => close(id)}
              />
            </div>
          );
        })}
        {layout.terms.length === 0 && (
          <div className="term-empty" role="status">
            <p>{t("nodes.terminal.tabs.empty")}</p>
            <button type="button" className="primary-cta-btn" disabled={adding} onClick={() => void add()}>
              {t("nodes.terminal.tabs.new")}
            </button>
          </div>
        )}
        {layout.terms.length > 0 && main.length === 0 && (
          <div className="term-empty" role="status">
            <p>{t("nodes.terminal.tabs.allParked")}</p>
          </div>
        )}
      </div>

      {(parked.length > 0 || dragging !== null) && (
        <div
          className={`term-dock${overDock ? " over" : ""}${dragging !== null ? " dragging" : ""}`}
          role="region"
          aria-label={t("nodes.terminal.dock.label")}
          onDragOver={(e) => {
            if (dragging === null) return;
            e.preventDefault();
            setOverDock(true);
          }}
          onDragLeave={() => setOverDock(false)}
          onDrop={dropOnDock}
        >
          <span className="term-dock-title" title={t("nodes.terminal.dock.explain", { max: MAX_SHARED })}>{t("nodes.terminal.dock.title")}</span>
          {parked.length === 0 && <span className="term-dock-drop">{t("nodes.terminal.dock.drop")}</span>}
          {parked.map((tm) => (
            <span key={tm.id} className="term-dock-chip" data-testid="dock-chip">
              <span className="term-dock-name">{tm.name}</span>
              {activity.includes(tm.id) && <span className="term-activity" role="img" aria-label={t("nodes.terminal.dock.activity", { name: tm.name })} />}
              <button type="button" className="term-tab-btn" aria-label={t("nodes.terminal.dock.restore", { name: tm.name })} title={t("nodes.terminal.dock.restore", { name: tm.name })} onClick={() => restore(tm.id)}>
                <svg width="11" height="11" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
                  <path d="M10 16V5M5 9l5-5 5 5" />
                </svg>
              </button>
            </span>
          ))}
        </div>
      )}

      {editing && (
        <QuickCommandsEditor
          commands={quick.commands}
          onClose={() => setEditing(false)}
          onSaved={(list) => {
            quick.setCommands(list);
            setEditing(false);
          }}
        />
      )}
    </div>
  );
}
