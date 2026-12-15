// Side-by-side screenshots of the dashboard and design V4 (#901).
//
//   node scripts/design-audit/capture.mjs [--dashboard dist/regulus-dashboard.html] [--out docs/design-audit] [--only id,id]
//
// Needs Playwright (NODE_PATH="$(npm root -g)") and the dashboard as one HTML
// file with a fake hub inside (scripts/export-dashboard-html.sh). The design
// file is docs/design-system/regulus-console-v4.html, which has example data
// and is in Italian, so the dashboard runs in Italian too. Every screen is
// photographed at 1440 px and 390 px, in the dark theme (V4 draws no light
// theme). The pair is one image: the file on the left, the dashboard at the
// right. The fake hub is NOT a real hub: the numbers differ from the file's by
// design, and only the layout is compared.
import { createRequire } from "node:module";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const require = createRequire(import.meta.url);
const { chromium } = require("playwright");
const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const arg = (name, def) => {
  const i = process.argv.indexOf(`--${name}`);
  return i > 0 ? process.argv[i + 1] : def;
};
const dashboard = path.resolve(arg("dashboard", path.join(root, "dist/regulus-dashboard.html")));
const out = path.resolve(arg("out", path.join(root, "docs/design-audit")));
const only = arg("only", "")
  .split(",")
  .filter(Boolean);
const design = path.join(root, "docs/design-system/regulus-console-v4.html");
const VIEWPORTS = [
  { w: 1440, h: 900 },
  { w: 390, h: 844 },
];

// Each screen: how to reach it in the file (a function of the page) and in the
// dashboard (a hash and, if needed, a function). Text is Italian.
// jsClick clicks without waiting for the element to be visible: at phone width the file hides the name of the account, not the button.
const jsClick = (p, sel) => p.evaluate((q) => document.querySelector(q).click(), sel);
const clickText = async (p, sel, text) => p.locator(sel, { hasText: text }).first().click();
const SCREENS = [
  { id: "dashboard", rows: "Dashboard, Notch, Dock", file: (p) => p.click("[data-section=dashboard]"), dash: { hash: "#/" } },
  { id: "nodes-cards", rows: "Nodes, cards view", file: (p) => p.click("[data-section=nodi]"), dash: { hash: "#/servers", view: "cards" } },
  { id: "nodes-compact", rows: "Nodes, compact list", file: async (p) => { await p.click("[data-section=nodi]"); await p.click("#btnViewCompact"); }, dash: { hash: "#/servers", view: "list" } },
  { id: "nodes-map", rows: "Nodes, map of the mesh", file: async (p) => { await p.click("[data-section=nodi]"); await p.click("#btnViewTopology"); }, dash: { hash: "#/servers", view: "map" } },
  { id: "node-general", rows: "Node window, header and bar of parts; General; Update cards", file: async (p) => { await p.click("[data-section=nodi]"); await p.locator(".server-card").first().click(); }, dash: { hash: "#/servers/node-web-01" } },
  { id: "node-ssh", rows: "SSH terminal", file: async (p) => { await p.click("[data-section=nodi]"); await p.locator(".server-card").first().click(); await clickText(p, ".node-tab-btn", "Terminale"); }, dash: { hash: "#/servers/node-web-01/terminal" } },
  { id: "node-files", rows: "File editor", file: async (p) => { await p.click("[data-section=nodi]"); await p.locator(".server-card").first().click(); await clickText(p, ".node-tab-btn", "Editor"); }, dash: { hash: "#/servers/node-web-01/files" } },
  { id: "node-disks", rows: "Disks (plugin tab)", file: async (p) => { await p.click("[data-section=nodi]"); await p.locator(".server-card").first().click(); await clickText(p, ".node-tab-btn", "Dischi"); }, dash: { hash: "#/disks" } },
  { id: "services-installed", rows: "Services, Installed", file: async (p) => { await p.click("[data-section=servizi]"); await clickText(p, ".seg-tab", "Installati"); }, dash: { hash: "#/plugins" } },
  { id: "services-store", rows: "Services, store; store of apps", file: (p) => p.click("[data-section=servizi]"), dash: { hash: "#/plugins/store" } },
  { id: "applications", rows: "Applications launcher (#898)", file: (p) => p.click("[data-section=applicazioni]"), dash: { hash: "#/plugins" } },
  { id: "automations", rows: "Automations", file: (p) => p.click("[data-section=automazioni]"), dash: { hash: "#/automations" } },
  { id: "admin-accounts", rows: "Admin, Accounts", file: (p) => p.click("[data-section=admin]"), dash: { hash: "#/users" } },
  { id: "admin-roles", rows: "Admin, Roles and permissions", file: async (p) => { await p.click("[data-section=admin]"); await clickText(p, ".seg-tab", "Ruoli"); }, dash: { hash: "#/users/roles" } },
  { id: "admin-activity", rows: "Admin, Recent activity", file: async (p) => { await p.click("[data-section=admin]"); await clickText(p, ".seg-tab", "Attività"); }, dash: { hash: "#/users/activity" } },
  { id: "admin-new-user", rows: "Popovers and dialogs (add an account)", file: async (p) => { await p.click("[data-section=admin]"); await p.click("#btnToggleNewUser"); }, dash: { hash: "#/users", plus: "Aggiungi" } },
  { id: "settings-account", rows: "Settings, sidebar; Account", file: async (p) => { await jsClick(p, "#btnToggleAccount"); await jsClick(p, "#btnAccountSettings"); }, dash: { hash: "#/settings/account" } },
  { id: "settings-appearance", rows: "Settings, Appearance", file: async (p) => { await jsClick(p, "#btnToggleAccount"); await jsClick(p, "#btnAccountSettings"); await clickText(p, ".settings-nav-btn", "Aspetto"); }, dash: { hash: "#/settings/appearance" } },
  { id: "settings-timezone", rows: "Settings, Time zone (the file draws the zone in the profile head of Account)", file: async (p) => { await jsClick(p, "#btnToggleAccount"); await jsClick(p, "#btnAccountSettings");  }, dash: { hash: "#/settings/timezone" } },
  { id: "settings-updates", rows: "Settings, Mesh updates", file: async (p) => { await jsClick(p, "#btnToggleAccount"); await jsClick(p, "#btnAccountSettings"); await clickText(p, ".settings-nav-btn", "Aggiornamenti"); }, dash: { hash: "#/settings/updates" } },
];

const browser = await chromium.launch();
mkdirSync(out, { recursive: true });
const report = [];

async function shotFile(s, vp) {
  const ctx = await browser.newContext({ viewport: { width: vp.w, height: vp.h } });
  const p = await ctx.newPage();
  try {
    await p.goto(pathToFileURL(design).href);
    await p.waitForTimeout(600);
    await s.file(p);
    await p.waitForTimeout(500);
    return await p.screenshot({ type: "jpeg", quality: 80 });
  } catch (e) {
    return { error: String(e.message).split("\n")[0] };
  } finally {
    await ctx.close();
  }
}

async function shotDash(s, vp) {
  const ctx = await browser.newContext({ viewport: { width: vp.w, height: vp.h } });
  await ctx.addInitScript((view) => {
    window.localStorage.setItem("regulus.language", "it");
  }, "");
  const p = await ctx.newPage();
  try {
    await p.goto(pathToFileURL(dashboard).href + s.dash.hash);
    await p.waitForTimeout(1500);
    const VIEW = { cards: "Vista griglia", list: "Vista compatta", map: "Vista topologia" };
    if (s.dash.view) await p.getByRole("button", { name: new RegExp(VIEW[s.dash.view], "i") }).first().click();
    if (s.dash.plus) await p.getByRole("button", { name: new RegExp(s.dash.plus, "i") }).first().click();
    await p.waitForTimeout(400);
    return await p.screenshot({ type: "jpeg", quality: 80 });
  } catch (e) {
    return { error: String(e.message).split("\n")[0] };
  } finally {
    await ctx.close();
  }
}

// One image: the file at the left, the dashboard at the right, each with its label.
async function pair(left, right, vp, id) {
  const ctx = await browser.newContext({ viewport: { width: vp.w * 2 + 30, height: vp.h + 40 } });
  const p = await ctx.newPage();
  const b64 = (b) => `data:image/jpeg;base64,${b.toString("base64")}`;
  await p.setContent(`<body style="margin:0;background:#222;color:#eee;font:14px sans-serif">
    <div style="display:flex;gap:30px"><div><div style="padding:10px">Design V4</div><img src="${b64(left)}" width="${vp.w}"></div>
    <div><div style="padding:10px">Dashboard (fake hub)</div><img src="${b64(right)}" width="${vp.w}"></div></div></body>`);
  const file = path.join(out, `${id}-${vp.w}.jpg`);
  writeFileSync(file, await p.screenshot({ type: "jpeg", quality: 78 }));
  await ctx.close();
}

for (const s of SCREENS) {
  if (only.length && !only.includes(s.id)) continue;
  for (const vp of VIEWPORTS) {
    const [l, r] = [await shotFile(s, vp), await shotDash(s, vp)];
    if (l.error || r.error) {
      report.push({ id: s.id, w: vp.w, error: l.error ? `file: ${l.error}` : `dashboard: ${r.error}` });
      console.log("FAILED", s.id, vp.w, l.error ?? r.error);
      continue;
    }
    await pair(l, r, vp, s.id);
    report.push({ id: s.id, w: vp.w, rows: s.rows });
    console.log("ok", s.id, vp.w);
  }
}
writeFileSync(path.join(out, "report.json"), JSON.stringify(report, null, 1));
await browser.close();
