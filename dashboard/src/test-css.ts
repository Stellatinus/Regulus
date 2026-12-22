// @ts-expect-error the dashboard has no Node type definitions; vitest runs in Node
import { readdirSync, readFileSync } from "node:fs";

// The stylesheets of the dashboard in the order they load: the imports of
// src/styles/index.css, which has two parts (the shared styles, then the shell,
// the nodes and the pages). It fails when a .css file anywhere under src/ is not
// imported (it would never load) or an import has no file. fonts.css is loaded
// by main.tsx on its own.
const SECOND_PART = "/* == The shell";

function part(n: 0 | 1): string {
  const index = readFileSync("src/styles/index.css", "utf8") as string;
  const imports = (text: string) => [...text.matchAll(/@import "([^"]+\.css)";/g)].map((m) => new URL(m[1], "file:///src/styles/").pathname.slice(1));
  const imported = imports(index);
  const present = (readdirSync("src", { recursive: true }) as string[])
    .filter((f) => f.endsWith(".css") && f !== "fonts.css" && f !== "styles/index.css")
    .map((f) => `src/${f}`);
  const missing = present.filter((f) => !imported.includes(f));
  const gone = imported.filter((f) => !present.includes(f));
  if (missing.length || gone.length) {
    throw new Error(`src/styles/index.css: not imported: ${missing.join(", ") || "none"}; imported but not there: ${gone.join(", ") || "none"}`);
  }
  const at = index.indexOf(SECOND_PART);
  if (at < 0) throw new Error("src/styles/index.css: the line between its two parts is gone");
  return imports(n === 0 ? index.slice(0, at) : index.slice(at)).map((f) => readFileSync(f, "utf8") as string).join("\n");
}

export const stylesCss = (): string => part(0);
export const shellCss = (): string => part(1);
