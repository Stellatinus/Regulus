import { afterEach, describe, expect, it, vi } from "vitest";
import {
  canChooseView,
  effectiveView,
  emptyLayout,
  loadLayout,
  mainTerms,
  moveTerm,
  neighbour,
  nextName,
  saveLayout,
  shiftTerm,
  validName,
  visibleIds,
  type Layout,
} from "./terminalLayout";

const terms = (...ids: string[]) => ids.map((id) => ({ id, name: id.toUpperCase() }));
const layout = (over: Partial<Layout> = {}): Layout => ({ ...emptyLayout(), terms: terms("a", "b", "c"), ...over });
const ids = (l: { id: string }[]) => l.map((x) => x.id).join("");

afterEach(() => vi.unstubAllGlobals());

describe("the view mode", () => {
  it("is shared for two terminals and single for three or more, until the user chooses", () => {
    expect(effectiveView(null, 1, false)).toBe("single");
    expect(effectiveView(null, 2, false)).toBe("shared");
    expect(effectiveView(null, 3, false)).toBe("single");
    expect(effectiveView("shared", 3, false)).toBe("shared");
    expect(effectiveView("shared", 4, false)).toBe("shared");
    expect(effectiveView("single", 2, false)).toBe("single");
  });

  it("falls back to single above four terminals and on a phone", () => {
    expect(effectiveView("shared", 5, false)).toBe("single");
    expect(effectiveView("shared", 2, true)).toBe("single");
    expect(canChooseView(2, true)).toBe(false);
    expect(canChooseView(5, false)).toBe(false);
    expect(canChooseView(1, false)).toBe(false);
    expect(canChooseView(3, false)).toBe(true);
  });

  it("shows every terminal of the main list when shared, only the selected one when single, and no parked one", () => {
    expect(visibleIds(layout({ view: "shared" }), false)).toEqual(["a", "b", "c"]);
    expect(visibleIds(layout({ view: "shared", parked: ["b"] }), false)).toEqual(["a", "c"]);
    expect(visibleIds(layout({ selected: "c" }), false)).toEqual(["c"]);
    expect(visibleIds(layout({ selected: "b", parked: ["b"], view: "single" }), false)).toEqual(["a"]);
    expect(visibleIds(layout({ view: "shared" }), true)).toEqual(["a"]);
    expect(visibleIds(layout({ terms: [] }), false)).toEqual([]);
  });
});

describe("the order of the tabs", () => {
  it("moves a terminal before another, or to the end", () => {
    expect(ids(moveTerm(terms("a", "b", "c"), "c", "a"))).toBe("cab");
    expect(ids(moveTerm(terms("a", "b", "c"), "a", null))).toBe("bca");
    expect(ids(moveTerm(terms("a", "b", "c"), "a", "a"))).toBe("abc");
    expect(ids(moveTerm(terms("a", "b", "c"), "a", "zz"))).toBe("abc");
  });

  it("shifts one place with the keyboard, within the main list", () => {
    expect(ids(shiftTerm(layout(), "b", -1))).toBe("bac");
    expect(ids(shiftTerm(layout(), "b", 1))).toBe("acb");
    expect(ids(shiftTerm(layout(), "a", -1))).toBe("abc");
    expect(ids(shiftTerm(layout(), "c", 1))).toBe("abc");
    // A parked terminal between the two does not count as a place.
    expect(ids(shiftTerm(layout({ parked: ["b"] }), "a", 1))).toBe("bca");
  });

  it("picks a neighbour when the selected terminal leaves", () => {
    expect(neighbour(layout(), "b")).toBe("c");
    expect(neighbour(layout(), "c")).toBe("b");
    expect(neighbour(layout({ parked: ["b"] }), "a")).toBe("c");
    expect(neighbour(layout({ terms: terms("a") }), "a")).toBeNull();
    expect(mainTerms(layout({ parked: ["a"] })).map((x) => x.id)).toEqual(["b", "c"]);
  });
});

describe("names", () => {
  it("numbers from the smallest free number", () => {
    expect(nextName([], "Terminal")).toBe("Terminal 1");
    expect(nextName([{ id: "x", name: "Terminal 1" }, { id: "y", name: "Terminal 3" }], "Terminal")).toBe("Terminal 2");
  });

  it("accepts 1 to 30 characters once trimmed", () => {
    expect(validName("")).toBe(false);
    expect(validName("   ")).toBe(false);
    expect(validName(" a ")).toBe(true);
    expect(validName("x".repeat(30))).toBe(true);
    expect(validName("x".repeat(31))).toBe(false);
  });
});

describe("what is kept in the browser", () => {
  it("round trips names, order, view, parked set and selection, per node", () => {
    const l = layout({ view: "shared", parked: ["b"], selected: "c" });
    saveLayout("n1", l);
    expect(loadLayout("n1")).toEqual(l);
    expect(loadLayout("n2")).toEqual(emptyLayout());
  });

  it("never keeps a session: only ids and names, no state, ticket or output", () => {
    saveLayout("n1", layout());
    const raw = window.localStorage.getItem("regulus.terminals.n1") ?? "";
    expect(Object.keys(JSON.parse(raw) as object).sort()).toEqual(["parked", "selected", "terms", "view"]);
    expect(raw).not.toMatch(/ticket|socket|state|live/i);
  });

  it("drops what does not belong: parked or selected ids that do not exist, odd views, odd entries", () => {
    window.localStorage.setItem("regulus.terminals.n1", JSON.stringify({ terms: [{ id: "a", name: "A" }, { id: "a", name: "again" }, 7, { id: "b" }], parked: ["a", "zz", 3], view: "tiles", selected: "zz" }));
    expect(loadLayout("n1")).toEqual({ terms: [{ id: "a", name: "A" }], parked: ["a"], view: null, selected: null });
    window.localStorage.setItem("regulus.terminals.n1", "not json");
    expect(loadLayout("n1")).toEqual(emptyLayout());
  });

  it("works without storage", () => {
    vi.stubGlobal("localStorage", {
      getItem: () => {
        throw new Error("blocked");
      },
      setItem: () => {
        throw new Error("blocked");
      },
      removeItem: () => {
        throw new Error("blocked");
      },
    });
    expect(() => saveLayout("n1", layout())).not.toThrow();
    expect(loadLayout("n1")).toEqual(emptyLayout());
  });
});
