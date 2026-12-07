import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";
// @ts-expect-error a plain JS module without types
import { inlineSingleFile } from "./vite-inline.js";

// The single-file demo build: the dashboard with a fake hub (demo/mock.ts),
// scripts, styles and fonts all inside one HTML file. Run it with
// scripts/export-dashboard-html.sh; it never touches internal/webui/dist.
export default defineConfig({
  plugins: [react(), inlineSingleFile()],
  build: {
    outDir: "dist-demo",
    emptyOutDir: true,
    assetsInlineLimit: Number.MAX_SAFE_INTEGER,
    cssCodeSplit: false,
    rollupOptions: {
      input: "demo.html",
      output: { inlineDynamicImports: true },
    },
  },
});
