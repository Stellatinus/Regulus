import { Linter } from "eslint";
import tseslint from "typescript-eslint";
import { describe, expect, it } from "vitest";
// @ts-expect-error a plain JS module without types
import componentsFirst from "../../eslint-components-first.js";

// The ESLint rules of the components-first rule (#861) refuse what a page must
// not write. `npm run lint` applies them to every page.
const lint = (code: string) =>
  new Linter()
    .verify(
      code,
      [
        {
          files: ["**/*.tsx"],
          languageOptions: { parser: tseslint.parser as Linter.Parser, parserOptions: { ecmaFeatures: { jsx: true } } },
          plugins: { regulus: componentsFirst },
          rules: { "regulus/raw-element": "error", "regulus/owned-class": "error", "regulus/inline-style": "error" },
        },
      ],
      { filename: "Page.tsx" },
    )
    .map((m) => m.ruleId);

describe("components-first lint rules", () => {
  it.each([
    ["a raw button", "<button>Go</button>"],
    ["a raw input", "<input />"],
    ["a raw select", "<select />"],
    ["a raw textarea", "<textarea />"],
    ["a raw label", "<label>Name</label>"],
    ["a raw table", "<table />"],
    ["a raw dialog", "<dialog />"],
  ])("refuses %s", (_, jsx) => {
    expect(lint(`const x = ${jsx};`)).toEqual(["regulus/raw-element"]);
  });

  it.each([
    ["a hand-made card", '<section className="settings-card">x</section>'],
    ["a hand-made panel", '<div className="panel">x</div>'],
    ["a note", '<p className="note warn">x</p>'],
    ["a callout", '<div className="callout">x</div>'],
    ["a notice", '<p className={bad ? "notice error" : ""}>x</p>'],
    ["a pill in a template", "<span className={`status-pill ${tone}`}>x</span>"],
    ["a dialog button row", '<div className="dialog-actions">x</div>'],
  ])("refuses %s", (_, jsx) => {
    expect(lint(`const x = ${jsx};`)).toEqual(["regulus/owned-class"]);
  });

  it("accepts the components and a class that only contains such a word", () => {
    expect(lint('const x = <Button><section className="apps-panel footnote">x</section></Button>;')).toEqual([]);
  });

  it("wants a reason for an inline style", () => {
    expect(lint('const x = <div style={{ gap: 8 }}>x</div>;')).toEqual(["regulus/inline-style"]);
    expect(lint("// The width is computed.\nconst x = <div style={{ width: w }} />;")).toEqual([]);
  });
});
