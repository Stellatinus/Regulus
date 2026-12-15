import { describe, expect, it } from "vitest";
import { shellCss, stylesCss } from "./test-css";

// The hub of the test is the working directory: vitest runs from dashboard/.
const stylesheet = (): string => stylesCss();

// An unclosed block in src/styles/ swallows every rule after it (#425: the
// step-up dialog lost its overlay and ended up at the bottom of the page).
// rule returns the declarations of the first rule with exactly this selector.
function rule(css: string, selector: string): string {
  const start = css.indexOf(`${selector} {`);
  expect(start, `rule ${selector}`).toBeGreaterThanOrEqual(0);
  return css.slice(start, css.indexOf("}", start));
}

describe("styles/", () => {
  // One blur for every window and modal, so they all look alike (#595, #611).
  it("blurs the page behind every modal and window with the same token", () => {
    const css = stylesheet();
    expect(rule(css, ":root")).toContain("--modal-blur: 12px");
    const shell = shellCss();
    for (const [sheet, selector] of [
      [css, "dialog.modal::backdrop"],
      [shell, ".store-detail::backdrop"],
      [shell, ".node-backdrop"],
    ] as const) {
      const body = rule(sheet, selector);
      expect(body, selector).toContain("backdrop-filter: blur(var(--modal-blur))");
      // Not written by hand: the minifier adds the prefix itself and keeps both; with a
      // hand-written pair it kept only the prefixed one and Chrome showed no blur (#637).
      expect(body, selector).not.toContain("-webkit-backdrop-filter");
    }
  });

  it("sizes the node window to the visible area on a phone, with no fixed height (#617)", () => {
    const shell = shellCss();
    const phone = shell.slice(shell.indexOf("No fixed height on a phone (#617)"));
    const body = rule(phone, ".node-window");
    expect(body).toContain("height: auto");
    expect(body).toContain("100dvh");
    expect(rule(shell, ".node-window")).toContain("height: 90dvh");
  });

  it("has balanced braces", () => {
    const css = stylesheet().replace(/\/\*[\s\S]*?\*\//g, "");
    let depth = 0;
    for (const ch of css) {
      if (ch === "{") depth++;
      if (ch === "}") depth--;
      expect(depth).toBeGreaterThanOrEqual(0);
    }
    expect(depth).toBe(0);
  });

  it("has no hand-written -webkit-backdrop-filter anywhere (#637)", () => {
    for (const [file, text] of [["src/styles/", stylesheet()], ["src/shell/", shellCss()]] as const) {
      expect(text, file).not.toMatch(/^\s*-webkit-backdrop-filter:/m);
    }
  });
});

// The automation designer (docs/automations-designer.md) is drawn from regulus-console-v4.html with
// the dashboard's tokens: no colour of its own in the stylesheet, every theme has a value for the
// board's tokens (#476).
describe("the automation designer's colours", () => {
  const flow = (): string => {
    const css = shellCss();
    const start = css.indexOf("/* ---------- The automation designer, as regulus-console-v4.html draws it");
    expect(start).toBeGreaterThanOrEqual(0);
    return css.slice(start, css.indexOf("---------- the dry run", start));
  };

  it("uses tokens: no hex colour in flow.css but the white of a hovered cta", () => {
    const body = flow().replace(/\/\*[\s\S]*?\*\//g, "");
    const hex = [...body.matchAll(/#[0-9a-fA-F]{3,8}\b/g)].map((m) => m[0]);
    expect(hex.filter((h) => h.toLowerCase() !== "#ffffff")).toEqual([]);
  });

  it("gives the board a value in the dark, the light and the two other dark themes", () => {
    const css = stylesheet();
    expect(rule(css, ":root")).toContain("--canvas: #101319");
    expect(rule(css, ":root")).toContain("--canvas-dot:");
    expect(rule(css, ':root[data-theme="light"]')).toContain("--canvas:");
    expect(rule(css, ':root[data-theme="light"]')).toContain("--canvas-dot:");
    expect(rule(css, ':root:not([data-theme="dark"])')).toContain("--canvas:");
    expect(rule(css, ':root[data-theme="dark"][data-style="obsidian"]')).toContain("--canvas:");
    expect(rule(css, ':root[data-theme="dark"][data-style="slate"]')).toContain("--canvas:");
  });
});
