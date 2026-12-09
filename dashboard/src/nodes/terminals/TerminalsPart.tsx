import { useState } from "react";
import type { Agent } from "../../api";
import { useT } from "../../i18n";
import { Button, useMediaQuery } from "../../components";
import { QuickCommandsEditor } from "./QuickCommandsEditor";
import { TerminalBar } from "./TerminalBar";
import { TerminalDock } from "./TerminalDock";
import { TerminalGrid } from "./TerminalGrid";
import { useQuickCommands } from "./useQuickCommands";
import { useTabDrag } from "./useTabDrag";
import { useTerminals } from "./useTerminals";

// The phone width: always one terminal at a time.
export const PHONE = "(max-width: 640px)";

// The terminals of a node: a bar of tabs, the area they are drawn in, and the
// dock for the ones set aside. Every terminal keeps one TerminalSession for as
// long as it exists, in the order it was made (TerminalGrid); its place on
// screen is only CSS (order, hidden), so a reorder, parking or a change of view
// never remounts it and the session (socket and xterm instance) is not
// interrupted. This part wires the state (useTerminals) to the three views.
export function TerminalsPart({ agent }: { agent: Agent }) {
  const t = useT();
  const narrow = useMediaQuery(PHONE);
  const quick = useQuickCommands();
  const [editing, setEditing] = useState(false);
  const ts = useTerminals(agent, narrow);
  const drag = useTabDrag(ts.main, ts.update, ts.park);

  return (
    <div className="node-body fill term-part">
      {ts.addError !== null && (
        <div className="ssh-chain failed" role="alert">
          <span>{t("nodes.terminal.tabs.addError", { message: ts.addError })}</span>
          <Button className="ssh-chain-dismiss" onClick={() => ts.setAddError(null)}>
            {t("nodes.terminal.quick.dismiss")}
          </Button>
        </div>
      )}
      <TerminalBar
        layout={ts.layout}
        update={ts.update}
        main={ts.main}
        selectedId={ts.selectedId}
        activity={ts.activity}
        drag={drag}
        adding={ts.adding}
        narrow={narrow}
        view={ts.view}
        onSelect={ts.select}
        onPark={ts.park}
        onClose={ts.close}
        onAdd={() => void ts.add()}
        onView={ts.setView}
        onEditQuick={() => setEditing(true)}
      />
      <TerminalGrid
        agent={agent}
        layout={ts.layout}
        made={ts.made}
        shown={ts.shown}
        mainCount={ts.main.length}
        selectedId={ts.selectedId}
        view={ts.view}
        fresh={ts.fresh}
        tickets={ts.tickets}
        quick={quick}
        adding={ts.adding}
        onSelect={ts.select}
        onOutput={(id) => ts.setActivity((a) => (a.includes(id) ? a : [...a, id]))}
        onClose={ts.close}
        onAdd={() => void ts.add()}
      />
      {(ts.parked.length > 0 || drag.dragging !== null) && <TerminalDock parked={ts.parked} activity={ts.activity} drag={drag} onRestore={ts.restore} />}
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
