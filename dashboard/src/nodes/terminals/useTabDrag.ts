import { useState, type DragEvent } from "react";
import { moveTerm, type Layout, type TermInfo } from "./terminalLayout";

// Drag and drop of the tabs: one tab at a time, over another tab (put it
// there), over the dock (park it).
export function useTabDrag(main: TermInfo[], update: (fn: (l: Layout) => Layout) => void, park: (id: string) => void) {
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

  return { dragging, setDragging, dropBefore, setDropBefore, overDock, setOverDock, endDrag, overTab, dropOnTabs, dropOnDock };
}

export type TabDrag = ReturnType<typeof useTabDrag>;
