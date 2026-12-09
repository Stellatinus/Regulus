import { useCallback, useEffect, useMemo, useState } from "react";
import { ApiError, REAUTH_REQUIRED, apiErrorText, requestTerminalTicket, type Agent } from "../../api";
import { useT } from "../../i18n";
import {
  MAX_TERMINALS,
  effectiveView,
  loadLayout,
  mainTerms,
  neighbour,
  newId,
  nextName,
  parkedTerms,
  saveLayout,
  visibleIds,
  type Layout,
  type ViewMode,
} from "./terminalLayout";

// The state of the terminals of a node: the saved layout, the order they were
// made in, which ones open at once, the activity dots, and what the tabs do
// (add, close, park, restore, select, view). Nothing here mounts or unmounts a
// session: `made` only grows by `add` and shrinks by `close`, and the grid
// draws one session per id of it.
export function useTerminals(agent: Agent, narrow: boolean) {
  const t = useT();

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

  const shown = useMemo(() => visibleIds(layout, narrow), [layout, narrow]);
  const main = mainTerms(layout);
  const parked = parkedTerms(layout);
  const view = effectiveView(layout.view, main.length, narrow);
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

  return {
    layout,
    update,
    made,
    fresh,
    tickets,
    activity,
    setActivity,
    adding,
    addError,
    setAddError,
    main,
    parked,
    view,
    shown,
    selectedId,
    add,
    close,
    park,
    restore,
    select,
    setView,
  };
}
