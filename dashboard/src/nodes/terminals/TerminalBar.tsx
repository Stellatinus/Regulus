import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { useT } from "../../i18n";
import { MAX_SHARED, MAX_TERMINALS, NAME_MAX, canChooseView, shiftTerm, validName, type Layout, type TermInfo, type ViewMode } from "./terminalLayout";
import { Button, Input } from "../../components";
import type { TabDrag } from "./useTabDrag";

interface Props {
  layout: Layout;
  update: (fn: (l: Layout) => Layout) => void;
  main: TermInfo[];
  selectedId: string | null;
  activity: string[];
  drag: TabDrag;
  adding: boolean;
  narrow: boolean;
  view: ViewMode;
  onSelect: (id: string) => void;
  onPark: (id: string) => void;
  onClose: (id: string) => void;
  onAdd: () => void;
  onView: (v: ViewMode) => void;
  onEditQuick: () => void;
}

// The bar over the terminals: the tabs (select, rename, drag, park, close,
// add), the view switch and the button of the quick-commands editor. It only
// draws and edits the layout; the sessions are not its business.
export function TerminalBar({ layout, update, main, selectedId, activity, drag, adding, narrow, view, onSelect, onPark, onClose, onAdd, onView, onEditQuick }: Props) {
  const t = useT();
  const { dragging, setDragging, dropBefore, setDropBefore, endDrag, overTab, dropOnTabs } = drag;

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
      onSelect(to.id);
      refocus.current = to.id;
    }
  };

  return (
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
                  <Input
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
                  <Button
                    ref={(el) => {
                      if (el) tabButtons.current.set(tm.id, el);
                      else tabButtons.current.delete(tm.id);
                    }}
                    role="tab"
                    className="term-tab-name"
                    aria-selected={selected}
                    tabIndex={selected ? 0 : -1}
                    onClick={() => onSelect(tm.id)}
                    onDoubleClick={() => startRename(tm.id, tm.name)}
                    onKeyDown={(e) => tabKey(e, tm.id, tm.name)}
                  >
                    {tm.name}
                    {activity.includes(tm.id) && <span className="term-activity" role="img" aria-label={t("nodes.terminal.tabs.activity")} />}
                  </Button>
                )}
                <Button className="term-tab-btn" tabIndex={selected ? 0 : -1} aria-label={t("nodes.terminal.tabs.rename", { name: tm.name })} title={t("nodes.terminal.tabs.rename", { name: tm.name })} onClick={() => startRename(tm.id, tm.name)}>
                  <svg width="11" height="11" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
                    <path d="M12.5 4.5l3 3M4 16l.8-3.2L13.6 4a1.4 1.4 0 0 1 2 0l.4.4a1.4 1.4 0 0 1 0 2L7.2 15.2 4 16z" />
                  </svg>
                </Button>
                <Button className="term-tab-btn" tabIndex={selected ? 0 : -1} aria-label={t("nodes.terminal.tabs.park", { name: tm.name })} title={t("nodes.terminal.tabs.parkHint", { name: tm.name, max: MAX_SHARED })} onClick={() => onPark(tm.id)}>
                  <svg width="11" height="11" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
                    <path d="M10 4v11M5 11l5 5 5-5" />
                  </svg>
                </Button>
                <Button className="term-tab-btn" tabIndex={selected ? 0 : -1} aria-label={t("nodes.terminal.tabs.close", { name: tm.name })} title={t("nodes.terminal.tabs.close", { name: tm.name })} onClick={() => onClose(tm.id)}>
                  <svg width="11" height="11" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" aria-hidden="true" focusable="false">
                    <path d="M5 5l10 10M15 5L5 15" />
                  </svg>
                </Button>
              </div>
            );
          })}
          <Button
            className="term-tab-add"
            aria-label={t("nodes.terminal.tabs.new")}
            title={layout.terms.length >= MAX_TERMINALS ? t("nodes.terminal.tabs.max", { count: MAX_TERMINALS }) : t("nodes.terminal.tabs.new")}
            disabled={adding || layout.terms.length >= MAX_TERMINALS}
            onClick={onAdd}
          >
            <svg width="13" height="13" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true" focusable="false">
              <path d="M10 4v12M4 10h12" />
            </svg>
          </Button>
        </div>
        <div className="term-bar-right">
          {canChooseView(main.length, narrow) && (
            <div className="term-view" role="group" aria-label={t("nodes.terminal.view.label")}>
              <Button aria-pressed={view === "shared"} title={t("nodes.terminal.view.sharedHint")} onClick={() => onView("shared")}>
                {t("nodes.terminal.view.shared")}
              </Button>
              <Button aria-pressed={view === "single"} title={t("nodes.terminal.view.singleHint")} onClick={() => onView("single")}>
                {t("nodes.terminal.view.single")}
              </Button>
            </div>
          )}
          <Button className="term-quick-edit" onClick={onEditQuick}>
            {t("nodes.terminal.quick.edit")}
          </Button>
        </div>
      </div>
  );
}
