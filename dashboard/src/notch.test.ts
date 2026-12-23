// @ts-expect-error the dashboard has no Node type definitions; vitest runs in Node
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

// The notch is ONE shape (#491, docs/design-system.md): the centre has no border
// of its own along the curves, because a border there showed as a seam.
const css = (): string => readFileSync("src/chrome/notch.css", "utf8") as string;

// body returns the declarations of the first rule with exactly this selector.
function body(sheet: string, selector: string): string {
  const start = sheet.indexOf(`\n${selector} {`);
  expect(start, `rule ${selector}`).toBeGreaterThanOrEqual(0);
  return sheet.slice(start, sheet.indexOf("}", start));
}

describe("the notch outline", () => {
  it("has a centre whose own borders are transparent, so no line runs beside a curve", () => {
    const centre = body(css(), ".organic-notch");
    expect(centre).toContain("border: 1px solid transparent");
    expect(centre).not.toMatch(/border-(left|right)\s*:\s*1px solid var/);
    expect(centre).not.toMatch(/border-bottom\s*:\s*1px solid var/);
  });

  it("draws the side and bottom lines once, starting where the curves end", () => {
    const line = body(css(), ".organic-notch::before");
    expect(line).toContain("border: 1px solid var(--line)");
    expect(line).toContain("mask-size: 100% calc(100% - var(--fillet))");
    expect(line).toContain("mask-position: bottom");
    expect(body(css(), ".notch-fillet")).toContain("height: var(--fillet)");
  });

  it("keeps the curves from adding a second line over the centre's", () => {
    const sheet = css();
    expect(body(sheet, ".notch-fillet.left")).toContain("margin-right: -1px");
    expect(body(sheet, ".notch-fillet.right")).toContain("margin-left: -1px");
  });

  it("has no curves and no side lines on a phone", () => {
    const sheet = css();
    const phone = sheet.slice(sheet.indexOf("@media (max-width: 680px)"));
    expect(phone).toContain(".organic-notch::before");
    expect(phone).toContain("display: none");
    expect(phone).toContain("border-bottom-color: var(--line-2)");
  });
});
