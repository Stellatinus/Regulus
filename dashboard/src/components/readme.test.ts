// @ts-expect-error the dashboard has no Node type definitions; vitest runs in Node
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

// Every component has a row in components/README.md and is named in the
// "Components" section of docs/design-system.md (#861, #825).
const read = (path: string) => readFileSync(path, "utf8") as string;

const exported = [...read("src/components/index.ts").matchAll(/^export \{([^}]*)\} from/gm)]
  .flatMap((m) => m[1].split(","))
  .map((n) => n.trim())
  .filter((n) => n && !n.startsWith("type "));

describe("the list of components", () => {
  it.each([
    ["components/README.md", read("src/components/README.md")],
    ['docs/design-system.md, "Components"', read("../docs/design-system.md").split("\n## Components\n")[1]?.split("\n## ")[0] ?? ""],
  ])("%s names every export of components/index.ts", (_, text) => {
    const named = new Set([...text.matchAll(/`([A-Za-z_]+)`/g)].map((m) => m[1]));
    expect(exported.filter((n) => !named.has(n))).toEqual([]);
  });
});
