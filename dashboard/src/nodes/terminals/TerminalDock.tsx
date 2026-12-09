import { useT } from "../../i18n";
import { MAX_SHARED, type TermInfo } from "./terminalLayout";
import { Button } from "../../components";
import type { TabDrag } from "./useTabDrag";

// The strip under the terminals for the ones set aside: a drop target while a
// tab is dragged, and a chip per parked terminal that brings it back. A parked
// terminal keeps its session (the grid still draws it, hidden).
export function TerminalDock({ parked, activity, drag, onRestore }: { parked: TermInfo[]; activity: string[]; drag: TabDrag; onRestore: (id: string) => void }) {
  const t = useT();
  const { dragging, overDock, setOverDock, dropOnDock } = drag;

  return (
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
            <Button className="term-tab-btn" aria-label={t("nodes.terminal.dock.restore", { name: tm.name })} title={t("nodes.terminal.dock.restore", { name: tm.name })} onClick={() => onRestore(tm.id)}>
              <svg width="11" height="11" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
                <path d="M10 16V5M5 9l5-5 5 5" />
              </svg>
            </Button>
          </span>
        ))}
      </div>
  );
}
