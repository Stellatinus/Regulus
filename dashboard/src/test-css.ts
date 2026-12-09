// @ts-expect-error the dashboard has no Node type definitions; vitest runs in Node
import { readdirSync, readFileSync } from "node:fs";

// folderCss is the files of a folder in the order of its index.css. It fails when
// a file in the folder is not imported (it would never load) or an import has no file.
function folderCss(dir: string): string {
  const index = readFileSync(`${dir}/index.css`, "utf8") as string;
  const imported = [...index.matchAll(/@import "\.\/([\w-]+\.css)";/g)].map((m) => m[1]);
  const present = (readdirSync(dir) as string[]).filter((f) => f.endsWith(".css") && f !== "index.css").sort();
  if (JSON.stringify([...imported].sort()) !== JSON.stringify(present)) {
    throw new Error(`${dir}/index.css imports ${imported.join(", ")} but the folder has ${present.join(", ")}`);
  }
  return imported.map((f) => readFileSync(`${dir}/${f}`, "utf8") as string).join("\n");
}

// shellCss is the whole of what used to be shell.css: the files of src/shell/.
export const shellCss = (): string => folderCss("src/shell");

// stylesCss is the whole of what used to be styles.css: the tokens, the base
// elements and the shared pieces of src/styles/.
export const stylesCss = (): string => folderCss("src/styles");
