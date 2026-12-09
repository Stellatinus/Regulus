// @ts-expect-error the dashboard has no Node type definitions; vitest runs in Node
import { readFileSync } from "node:fs";
import { shellCss } from "../../test-css";
import { describe, expect, it } from "vitest";

// The look of the terminal part (docs/design-system.md, "Terminal"): it fills
// the node window, the terminals are dark in both themes, and the hub's CSP
// (no inline <style>) is respected.
const shell = shellCss();
const session = readFileSync("src/nodes/terminals/useXterm.ts", "utf8") as string;

// The declarations of the first rule with exactly this selector.
function rule(selector: string, css = shell): string {
  const start = css.indexOf(`\n${selector} {`);
  expect(start, `rule ${selector}`).toBeGreaterThanOrEqual(0);
  return css.slice(start, css.indexOf("}", start));
}

function channel(c: number): number {
  const v = c / 255;
  return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
}
const luminance = (hex: string) => {
  const [r, g, b] = [1, 3, 5].map((i) => channel(parseInt(hex.slice(i, i + 2), 16)));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const contrast = (a: string, b: string) => {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
};

describe("the terminal part fills the node window", () => {
  it("is a column that does not scroll, with no padding wasted and no fixed height for the terminal", () => {
    const fill = rule(".node-body.fill");
    expect(fill).toContain("display: flex");
    expect(fill).toContain("flex-direction: column");
    expect(fill).toContain("overflow: hidden");
    expect(fill).toContain("min-height: 0");
    expect(rule(".ssh-shell")).not.toMatch(/min-height:\s*\d+px/);
    expect(rule(".ssh-shell")).toContain("flex: 1");
  });

  it("gives the area of the terminals all the room that is left, in one cell or a grid", () => {
    const stage = rule(".term-stage");
    expect(stage).toContain("flex: 1");
    expect(stage).toContain("min-height: 0");
    expect(stage).toContain("display: grid");
    expect(rule(".term-stage.shared.n2")).toContain("repeat(2, minmax(0, 1fr))");
    expect(rule(".term-stage.shared.n3,\n.term-stage.shared.n4")).toContain("grid-template-rows: repeat(2, minmax(0, 1fr))");
    expect(rule(".term-pane[hidden]")).toContain("display: none");
    expect(rule(".term-screen")).toContain("flex: 1");
    expect(rule(".term-host")).toContain("inset: 0");
  });

  it("gives the window a height of its own on a phone, so the terminal has room", () => {
    expect(rule(".node-window:has(.node-body.fill)")).toContain("90dvh");
    const phone = shell.slice(shell.indexOf("@media (max-width: 680px) {\n  .node-body.fill"));
    expect(phone).toContain(".node-window:has(.node-body.fill) {\n    height: calc(100dvh - 16px);");
  });

  it("lets the tabs scroll sideways instead of wrapping or overflowing the window", () => {
    expect(rule(".term-tabs")).toContain("overflow-x: auto");
    expect(rule(".term-tabs")).toContain("min-width: 0");
    expect(rule(".term-dock")).toContain("overflow-x: auto");
  });
});

describe("the colours of the terminal", () => {
  it("keeps every text colour of the dark terminal at 4.5:1 on its darkest and lightest surface", () => {
    const text = new Set<string>();
    for (const m of shell.matchAll(/\n(\.ssh-[\w .:>-]+|\.term-overlay|\.ssh-chain[\w.]*)\s*\{([^}]*)\}/g)) {
      const color = /(?:^|;|\s)color:\s*(#[0-9a-f]{6})/i.exec(m[2]);
      if (color) text.add(color[1].toLowerCase());
    }
    expect(text.size).toBeGreaterThan(5);
    for (const c of text) {
      for (const bg of ["#0a0c10", "#12151d", "#1c1f27"]) expect(contrast(c, bg), `${c} on ${bg}`).toBeGreaterThanOrEqual(4.5);
    }
  });

  it("draws the pill of the dark bar with the dark theme's status colours in the light theme too", () => {
    const pill = rule(".ssh-topbar .status-pill");
    expect(pill).toContain("--ok: #34d399");
    expect(pill).toContain("--crit: #f87171");
  });
});

describe("the hub's CSP (default-src 'self': no inline style)", () => {
  it("loads the stylesheet of xterm as a file bundled by Vite, never inline or from a CDN", () => {
    expect(session).toContain('import "@xterm/xterm/css/xterm.css";');
    expect(session).not.toMatch(/xterm\.css\?(inline|raw)/);
    expect(session).not.toMatch(/https?:\/\//);
  });

  it("draws with the canvas renderer, since the DOM renderer injects <style> elements", () => {
    expect(session).toContain("new CanvasAddon()");
    expect(session).not.toContain("createElement(\"style\")");
  });

  it("does not turn on the clipboard or the links addons", () => {
    expect(session).not.toMatch(/addon-clipboard|addon-web-links/);
    expect(session).toContain("registerOscHandler(52");
  });
});
