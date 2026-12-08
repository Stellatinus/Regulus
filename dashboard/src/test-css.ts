// @ts-expect-error the dashboard has no Node type definitions; vitest runs in Node
import { readdirSync, readFileSync } from "node:fs";

// shellCss is the whole of what used to be shell.css: the files of src/shell/ in
// the order of shell/index.css. It fails when a file in the folder is not
// imported (it would never load) or an import has no file.
export function shellCss(): string {
  const index = readFileSync("src/shell/index.css", "utf8") as string;
  const imported = [...index.matchAll(/@import "\.\/([\w-]+\.css)";/g)].map((m) => m[1]);
  const present = (readdirSync("src/shell") as string[]).filter((f) => f.endsWith(".css") && f !== "index.css").sort();
  if (JSON.stringify([...imported].sort()) !== JSON.stringify(present)) {
    throw new Error(`src/shell/index.css imports ${imported.join(", ")} but the folder has ${present.join(", ")}`);
  }
  return imported.map((f) => readFileSync(`src/shell/${f}`, "utf8") as string).join("\n");
}
