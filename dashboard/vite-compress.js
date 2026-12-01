// A Vite plugin that writes a brotli (.br) and a gzip (.gz) copy next to every
// script, style sheet, page, image and manifest of the build (#602). The hub
// embeds them and sends the one the browser accepts (internal/hub/static.go),
// so nothing is compressed at run time. A copy is written only when it is
// smaller than the file.
import { readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { brotliCompressSync, constants, gzipSync } from "node:zlib";

const COMPRESSIBLE = new Set([".js", ".css", ".html", ".svg", ".json"]);

function* walk(dir) {
  for (const name of readdirSync(dir)) {
    const full = join(dir, name);
    if (statSync(full).isDirectory()) yield* walk(full);
    else yield full;
  }
}

export function compressBuild() {
  let outDir = "";
  return {
    name: "regulus-compress",
    apply: "build",
    configResolved(config) {
      outDir = join(config.root, config.build.outDir);
    },
    closeBundle() {
      for (const file of walk(outDir)) {
        const dot = file.lastIndexOf(".");
        if (dot < 0 || !COMPRESSIBLE.has(file.slice(dot))) continue;
        const data = readFileSync(file);
        const br = brotliCompressSync(data, { params: { [constants.BROTLI_PARAM_QUALITY]: 11 } });
        if (br.length < data.length) writeFileSync(`${file}.br`, br);
        const gz = gzipSync(data, { level: 9 });
        if (gz.length < data.length) writeFileSync(`${file}.gz`, gz);
      }
    },
  };
}
