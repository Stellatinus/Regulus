// @ts-expect-error the dashboard has no Node type definitions; vitest runs in Node
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

// The hub of the test is the working directory: vitest runs from dashboard/.
const stylesheet = (): string => readFileSync("src/styles.css", "utf8") as string;

// An unclosed block in styles.css swallows every rule after it (#425: the
// step-up dialog lost its overlay and ended up at the bottom of the page).
// rule returns the declarations of the first rule with exactly this selector.
function rule(css: string, selector: string): string {
  const start = css.indexOf(`${selector} {`);
  expect(start, `rule ${selector}`).toBeGreaterThanOrEqual(0);
  return css.slice(start, css.indexOf("}", start));
}

describe("styles.css", () => {
  it("makes the widget title a drag handle that cannot be selected, in edit mode only (#430)", () => {
    const css = stylesheet();
    const handle = rule(css, ".grid.editing .widget-title");
    expect(handle).toContain("user-select: none");
    expect(handle).toContain("-webkit-user-select: none");
    expect(handle).toContain("cursor: grab");
    expect(rule(css, ".widget-title")).not.toContain("user-select");
    expect(rule(css, ".widget-body")).not.toContain("user-select");
  });

  // One blur for every window and modal, so they all look alike (#595, #611).
  it("blurs the page behind every modal and window with the same token", () => {
    const css = stylesheet();
    expect(rule(css, ":root")).toContain("--modal-blur: 12px");
    const shell = readFileSync("src/shell.css", "utf8") as string;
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
    const shell = readFileSync("src/shell.css", "utf8") as string;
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
    for (const file of ["src/styles.css", "src/shell.css"]) {
      expect(readFileSync(file, "utf8") as string, file).not.toMatch(/^\s*-webkit-backdrop-filter:/m);
    }
  });
});
