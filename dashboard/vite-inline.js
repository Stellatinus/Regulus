// A Vite plugin for the demo build: after the bundle is written it puts the
// script and the style sheet inside the HTML page, so the output is one file.
// Fonts are already data: URIs (assetsInlineLimit in vite.demo.config.ts).
import { readFileSync, writeFileSync, rmSync, readdirSync } from "node:fs";
import { join } from "node:path";

export function inlineSingleFile() {
  let outDir = "";
  return {
    name: "regulus-inline-single-file",
    apply: "build",
    configResolved(config) {
      outDir = join(config.root, config.build.outDir);
    },
    closeBundle() {
      const page = join(outDir, "demo.html");
      let html = readFileSync(page, "utf8");
      const read = (href) => readFileSync(join(outDir, href.replace(/^\.?\//, "")), "utf8");
      // A function replacement keeps "$&" and friends in the code literal.
      html = html.replace(/<link rel="stylesheet"[^>]*href="([^"]+)"[^>]*>/g, (_, href) => `<style>${read(href)}</style>`);
      html = html.replace(/<script type="module"[^>]*src="([^"]+)"[^>]*><\/script>/g, (_, src) => {
        const code = read(src).replace(/<\/script/gi, "<\\/script");
        return `<script type="module">${code}</script>`;
      });
      writeFileSync(join(outDir, "regulus-dashboard.html"), html);
      rmSync(page);
      rmSync(join(outDir, "assets"), { recursive: true, force: true });
      for (const f of readdirSync(outDir)) if (f !== "regulus-dashboard.html") rmSync(join(outDir, f), { recursive: true, force: true });
    },
  };
}
