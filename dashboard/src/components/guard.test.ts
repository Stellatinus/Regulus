// @ts-expect-error the dashboard has no Node type definitions; vitest runs in Node
import { readdirSync, readFileSync, statSync } from "node:fs";
// @ts-expect-error the same
import { join } from "node:path";
import { describe, expect, it } from "vitest";

// The components-first rule (AGENTS.md, docs/design-system.md, #825): what the
// interface repeats is a component in components/, with variants. These checks
// fail when a page writes by hand what a component already is.
// vitest runs from dashboard/ (as css.test.ts assumes).
const SRC = "src";

function files(dir: string): string[] {
  return (readdirSync(dir) as string[]).flatMap((n) => {
    const p = join(dir, n) as string;
    if (statSync(p).isDirectory() as boolean) return n === "components" ? [] : files(p);
    return /\.tsx$/.test(n) && !/\.test\.tsx$/.test(n) ? [p] : [];
  });
}

const RULES: [string, RegExp][] = [
  ["a Settings card written by hand: use <Card>", /className="settings-card[ "]/],
  ["a card head written by hand: use <Card>", /className="settings-card-head"/],
  ["a bare alert or status line: use <Notice>", /<p role="(alert|status)">/],
  ["a hint written by hand: use <Hint>", /<p className="hint">/],
  ["a page header written by hand: use <PageHeader>", /className="section-header"/],
  ["a status badge written by hand: use <StatusBadge>", /className=\{?[`"]status[ "`$]/],
  ["a control written by hand: use <Input>, <Select>, <Textarea>, <Checkbox> or <Radio>", /<(input|select|textarea)[\s>]/],
  ["a label written by hand: use <Field> (or <Checkbox>)", /<label[\s>]/],
  ["the V4 form classes written by hand: use <Field>, <Input>, <Select>, <FormGrid>", /className="form-(field|input|select|grid-2)/],
  ["a table written by hand: use <Table>", /<table[ >]/],
  ["a pill, tag or role badge written by hand: use <StatusBadge variant>", /className=\{?[`"](status-pill|upd-pill|pkg-tag|badge-role|role-pill)[ "`$]/],
  ["tabs written by hand: use <SegmentedTabs>", /className="(node-tabs-list|seg)"|<nav className="segmented-tabs"/],
  ["a dialog button row written by hand: use <DialogActions> or <Dialog>", /className="dialog-actions/],
  // StepUp keeps its own native <dialog> in its own layer (#425, StepUp.tsx).
  ["a native <dialog> written by hand: use <Dialog> or <Modal>", /<dialog[ >]/],
];

describe("components first", () => {
  for (const [why, re] of RULES) {
    it(`no page has ${why}`, () => {
      const bad = files(SRC).filter((f) => !f.endsWith("StepUp.tsx") && re.test(readFileSync(f, "utf8"))).map((f) => f.slice(SRC.length + 1));
      expect(bad, `${why}\n${bad.join("\n")}`).toEqual([]);
    });
  }
});
