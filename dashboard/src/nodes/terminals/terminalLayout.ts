// The layout of the terminals of a node window: their names, their order, the
// view mode and the terminals parked in the dock. It is kept per node in the
// browser (localStorage) and never holds a session: a reload reopens fresh
// terminals. Everything here is plain data and pure functions.

export type ViewMode = "shared" | "single";

export interface TermInfo {
  id: string;
  name: string;
}

export interface Layout {
  // All the terminals, in the order of the tab bar; parked ones keep their
  // place in this list too.
  terms: TermInfo[];
  parked: string[];
  // What the user chose; null follows the default (shared for 2, single for 3+).
  view: ViewMode | null;
  selected: string | null;
}

export const NAME_MAX = 30;
export const MAX_TERMINALS = 8;
// More terminals than this in the main list fall back to the single view.
export const MAX_SHARED = 4;

export const emptyLayout = (): Layout => ({ terms: [], parked: [], view: null, selected: null });

const key = (node: string) => `regulus.terminals.${node}`;

const isTerm = (v: unknown): v is TermInfo =>
  typeof v === "object" && v !== null && typeof (v as TermInfo).id === "string" && typeof (v as TermInfo).name === "string";

// loadLayout reads what was saved for a node; a missing, blocked or odd value
// gives an empty layout.
export function loadLayout(node: string): Layout {
  try {
    const raw = window.localStorage.getItem(key(node));
    if (!raw) return emptyLayout();
    const data = JSON.parse(raw) as Partial<Layout>;
    const terms = Array.isArray(data.terms)
      ? data.terms
          .filter(isTerm)
          .filter((t, i, all) => all.findIndex((x) => x.id === t.id) === i)
          .slice(0, MAX_TERMINALS)
          .map((t) => ({ id: t.id, name: t.name.slice(0, NAME_MAX) }))
      : [];
    const ids = new Set(terms.map((t) => t.id));
    const parked = Array.isArray(data.parked) ? data.parked.filter((p): p is string => typeof p === "string" && ids.has(p)) : [];
    const view = data.view === "shared" || data.view === "single" ? data.view : null;
    const selected = typeof data.selected === "string" && ids.has(data.selected) ? data.selected : null;
    return { terms, parked, view, selected };
  } catch {
    return emptyLayout();
  }
}

export function saveLayout(node: string, layout: Layout): void {
  try {
    if (layout.terms.length === 0) window.localStorage.removeItem(key(node));
    else window.localStorage.setItem(key(node), JSON.stringify(layout));
  } catch {
    // no storage: the layout lasts until the window closes
  }
}

// newId is a short random id; it only has to differ between the terminals of one node.
export const newId = (): string => Math.random().toString(36).slice(2, 10) + Date.now().toString(36).slice(-3);

// nextName is "Terminal N" with the smallest N not used by another terminal.
export function nextName(terms: TermInfo[], base: string): string {
  const used = new Set(terms.map((t) => t.name));
  for (let n = 1; ; n++) if (!used.has(`${base} ${n}`)) return `${base} ${n}`;
}

// The terminals of the main list, in order, without the parked ones.
export const mainTerms = (l: Layout): TermInfo[] => l.terms.filter((t) => !l.parked.includes(t.id));
export const parkedTerms = (l: Layout): TermInfo[] => l.terms.filter((t) => l.parked.includes(t.id));

// effectiveView is what is drawn: a phone is always single, more than four
// terminals fall back to single, and without a choice two are shared and three
// or more single.
export function effectiveView(view: ViewMode | null, mainCount: number, narrow: boolean): ViewMode {
  if (narrow || mainCount < 2 || mainCount > MAX_SHARED) return "single";
  return view ?? (mainCount === 2 ? "shared" : "single");
}

// Whether the view switch is useful.
export const canChooseView = (mainCount: number, narrow: boolean): boolean => !narrow && mainCount >= 2 && mainCount <= MAX_SHARED;

// visibleIds are the terminals drawn now.
export function visibleIds(l: Layout, narrow: boolean): string[] {
  const main = mainTerms(l);
  if (main.length === 0) return [];
  if (effectiveView(l.view, main.length, narrow) === "shared") return main.map((t) => t.id);
  const sel = main.find((t) => t.id === l.selected) ?? main[0];
  return [sel.id];
}

// moveTerm puts the terminal `id` before `before` (null = at the end). Parked
// terminals keep their relative place.
export function moveTerm(terms: TermInfo[], id: string, before: string | null): TermInfo[] {
  const item = terms.find((t) => t.id === id);
  if (!item || before === id) return terms;
  const rest = terms.filter((t) => t.id !== id);
  const at = before === null ? rest.length : rest.findIndex((t) => t.id === before);
  if (at < 0) return terms;
  return [...rest.slice(0, at), item, ...rest.slice(at)];
}

// shiftTerm moves a terminal one place within the main list (Alt+Arrow).
export function shiftTerm(l: Layout, id: string, delta: -1 | 1): TermInfo[] {
  const main = mainTerms(l);
  const i = main.findIndex((t) => t.id === id);
  const j = i + delta;
  if (i < 0 || j < 0 || j >= main.length) return l.terms;
  if (delta === -1) return moveTerm(l.terms, id, main[j].id);
  return moveTerm(l.terms, id, main[j + 1]?.id ?? null);
}

// Where the selection goes when the selected terminal leaves the main list.
export function neighbour(l: Layout, id: string): string | null {
  const main = mainTerms(l);
  const i = main.findIndex((t) => t.id === id);
  const rest = main.filter((t) => t.id !== id);
  if (rest.length === 0) return null;
  return rest[Math.min(Math.max(i, 0), rest.length - 1)].id;
}

// validName: one to thirty characters once trimmed.
export const validName = (name: string): boolean => name.trim().length >= 1 && name.trim().length <= NAME_MAX;
