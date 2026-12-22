import type { Agent, QuickCommand } from "../../api";
import { useT } from "../../i18n";
import type { Layout, ViewMode } from "./terminalLayout";
import { Button, EmptyState } from "../../components";
import { TerminalSession } from "./TerminalSession";

interface Props {
  agent: Agent;
  layout: Layout;
  // Ids in the order the terminals were made; never reordered.
  made: string[];
  // The ids on screen now, in screen order.
  shown: string[];
  mainCount: number;
  selectedId: string | null;
  view: ViewMode;
  fresh: string[];
  tickets: Record<string, string>;
  quick: { commands: QuickCommand[]; error: string | null };
  adding: boolean;
  onSelect: (id: string) => void;
  onOutput: (id: string) => void;
  onClose: (id: string) => void;
  onAdd: () => void;
}

// The area the terminals are drawn in. THE CONSTRAINT: one TerminalSession per
// id of `made`, keyed by the id, always in creation order and always inside
// the same pane element. A terminal that is parked, not selected or moved
// is only given `hidden` or another `order` (CSS), never a different place in
// the tree, so its session (socket and xterm) is not remounted.
export function TerminalGrid({ agent, layout, made, shown, mainCount, selectedId, view, fresh, tickets, quick, adding, onSelect, onOutput, onClose, onAdd }: Props) {
  const t = useT();
  const gridClass = view === "shared" ? `shared n${Math.min(mainCount, 4)}` : "single";

  return (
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
              // The place of a terminal in the grid is computed from the view.
              style={visible ? { order: at, gridColumn: view === "shared" && shown.length === 3 && at === 2 ? "1 / -1" : undefined } : undefined}
              onMouseDown={() => onSelect(id)}
            >
              <TerminalSession
                agent={agent}
                name={tm.name}
                visible={visible}
                autoOpen={fresh.includes(id)}
                initialTicket={tickets[id]}
                quick={quick.commands}
                quickError={quick.error}
                onOutput={() => onOutput(id)}
                onClose={() => onClose(id)}
              />
            </div>
          );
        })}
        {layout.terms.length === 0 && (
          <div className="term-empty" role="status">
            <EmptyState
              action={
                <Button variant="cta" disabled={adding} onClick={onAdd}>
                  {t("nodes.terminal.tabs.new")}
                </Button>
              }
            >
              {t("nodes.terminal.tabs.empty")}
            </EmptyState>
          </div>
        )}
        {layout.terms.length > 0 && mainCount === 0 && (
          <div className="term-empty" role="status">
            <EmptyState>{t("nodes.terminal.tabs.allParked")}</EmptyState>
          </div>
        )}
      </div>
  );
}
