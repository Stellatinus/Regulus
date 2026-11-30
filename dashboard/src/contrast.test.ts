// @ts-expect-error the dashboard has no Node type definitions; vitest runs in Node
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

// WCAG 2.x contrast over the colour tokens of styles.css, for the dark theme
// (the default) and the light one (#571). Colours are read from the stylesheet,
// so a token changed there is measured here.
const css = readFileSync("src/styles.css", "utf8") as string;

// The declarations of the block that starts with this selector.
function tokens(selector: string): Record<string, string> {
  const start = css.indexOf(`${selector} {`);
  expect(start, selector).toBeGreaterThanOrEqual(0);
  const out: Record<string, string> = {};
  for (const m of css.slice(start, css.indexOf("}", start)).matchAll(/(--[\w-]+):\s*([^;]+);/g)) out[m[1]] = m[2].trim();
  return out;
}

const themes: Record<string, Record<string, string>> = {
  dark: tokens(":root"),
  light: tokens(':root[data-theme="light"]'),
};

function channel(c: number): number {
  const v = c / 255;
  return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
}
function luminance(hex: string): number {
  expect(hex).toMatch(/^#[0-9a-f]{6}$/i);
  const [r, g, b] = [1, 3, 5].map((i) => channel(parseInt(hex.slice(i, i + 2), 16)));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
export function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

// The surfaces text is drawn on. --notch-bg and --glass are the top bar and the
// panes over --surface; --surface-deep is a well inside a card.
const SURFACES = ["--bg", "--surface", "--surface-2", "--surface-deep"];
// The text colours and the lowest ratio each must reach on every surface.
// Normal text needs 4.5:1 (AA). The status colours and --info are used for
// words and for icons that carry meaning, so they are held to 4.5 too.
const TEXT: [string, number][] = [
  ["--ink", 4.5],
  ["--muted", 4.5],
  ["--faint", 4.5],
  ["--off", 4.5],
  ["--ok", 4.5],
  ["--warn", 4.5],
  ["--crit", 4.5],
  ["--info", 4.5],
];

describe("colour tokens contrast (WCAG AA)", () => {
  for (const [theme, t] of Object.entries(themes)) {
    for (const [fg, min] of TEXT) {
      for (const bg of SURFACES) {
        it(`${theme}: ${fg} on ${bg} is at least ${min}:1`, () => {
          expect(contrast(t[fg], t[bg]), `${t[fg]} on ${t[bg]}`).toBeGreaterThanOrEqual(min);
        });
      }
    }
    // The primary action: --signal-ink on --signal.
    it(`${theme}: --signal-ink on --signal is at least 4.5:1`, () => {
      expect(contrast(t["--signal-ink"], t["--signal"])).toBeGreaterThanOrEqual(4.5);
    });
  }

  // Not checked, on purpose: --line, --line-2, --line-3 and --hover are
  // translucent borders and washes, not text; --accent-* and --series-* colour
  // chart lines and logos (3:1 is the bar for graphics, and the lines are not
  // the only carrier of a value). The two
  // theme blocks in styles.css (the system preference and the explicit choice)
  // are one set of values: the test below keeps them equal.
  it("keeps the light set of the system preference equal to the explicit light theme", () => {
    const preference = tokens(':root:not([data-theme="dark"])');
    for (const key of Object.keys(themes.light)) {
      if (key in preference) expect(preference[key], key).toBe(themes.light[key]);
    }
  });
});
