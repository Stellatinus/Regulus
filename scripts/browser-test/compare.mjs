#!/usr/bin/env node
// Visual comparison of the dashboard between a git revision and the working
// tree (#847). `make visual-compare REV=<rev>` or
// `node scripts/browser-test/compare.mjs --rev <rev>`; see docs/development.md
// ("Visual comparison") for what it covers, what it does not and how to read it.
//
// What it does:
//  1. builds the BEFORE dashboard and binary from <rev> in a separate git
//     worktree and the AFTER ones from the working tree (the build folder
//     internal/webui/dist/assets is emptied first: vite does not empty it);
//  2. for each binary starts a real hub and ONE real agent (harness.mjs),
//     creates the admin through the setup page and signs in;
//  3. takes a full-page screenshot of every page in PAGES, at 1440x900 and
//     390x844 (touch), dark and light, with a fixed clock, no animation and the
//     live parts (metrics, uptime, ids, times) masked;
//  4. compares the two sets pixel by pixel (a pixel differs when the summed
//     channel difference is above --threshold, default 24) and writes
//     visual-compare-artifacts/{before,after,diff}/*.png plus report.md and
//     report.json. The exit status is 1 when a page differs.
//
// The same file is also the capture step, started as a child process of itself
// with --capture (harness.mjs reads the binary from REGULUS_BIN at import time,
// so each binary needs a process of its own).
import { execFileSync, spawnSync } from "node:child_process";
import { createRequire } from "node:module";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { basename, dirname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const HERE = dirname(fileURLToPath(import.meta.url));
const ROOT = resolve(HERE, "../..");

const USAGE = `Usage: node scripts/browser-test/compare.mjs --rev <git revision> [flags]

  --rev <rev>          the BEFORE revision (a branch, tag or commit); the AFTER is the working tree
  --out <dir>          where the result goes (default visual-compare-artifacts)
  --only <regex>       only the pages whose id matches (see --list)
  --viewports <list>   desktop,mobile (default both)
  --themes <list>      dark,light (default both)
  --threshold <n>      summed channel difference above which a pixel differs (default 24)
  --tolerance <pct>    a page passes when at most this share (%) of its pixels differs (default 0.002: a few stray pixels)
  --before-bin <path>  use a binary that already has the BEFORE dashboard in it (skips that build)
  --after-bin <path>   the same for the AFTER
  --keep               keep the temporary worktree of the BEFORE revision
  --list               print the pages and exit
  --help               this text

Needs Go, Node with npm, git and the playwright package with a Chromium
(found through NODE_PATH, as for make browser-test). Exit status: 0 when every
page is within the tolerance, 1 when one is not, 2 on an error.`;

// ---------------------------------------------------------------------------
// The pages. Each has an id (the file name of its screenshots), a hash route,
// and optionally steps: what to click once the route is open. A step that
// fails is written in the capture log and the page is still photographed, so
// a screen that stops opening shows as a difference instead of ending the run.
// `ignore` lists CSS selectors of live parts that are hidden before the
// screenshot (see LIVE); a page adds its own to the shared ones. `mock` maps
// an API path to the answer of a GET, for a screen that a fresh hub with one
// agent cannot fill (no disks, no app helper); both builds get the same one.
// ---------------------------------------------------------------------------
const settings = (c) => ({ id: `settings-${c}`, route: `#/settings/${c}` });

const openNode = async (page) => {
  await page.getByRole("link", { name: /^Open the node / }).first().click();
  await page.getByRole("button", { name: "Close the node window" }).waitFor();
};
const nodeTab = (name) => async (page) => {
  await openNode(page);
  await page.getByRole("tab", { name }).click(); // by role: the class of the tabs changed in #851
};

const click = (name) => (p) => p.getByRole("button", { name, exact: true }).click();

// One made-up disk, and an app helper that is ready with one installed app.
const DISK = {
  key: "wwn:5000c500a1b2c3d4", kind: "disk", identifiable: true, conflict: false, contested: false, agent: "local", device: "sda",
  vendor: "ATA", model: "Example 4TB", serial: "EX123456", wwn: "5000c500a1b2c3d4", transport: "sata", size_bytes: 4000787030016,
  virtual: false, present: true, first_seen: "2025-01-15T10:00:00Z", last_seen: "2026-01-15T10:00:00Z", status: "active", age_days: 365,
};
const DISKS = {
  "/api/disks": {
    disks: [DISK],
    reports: {
      total_disks: 1, active_disks: 1, not_seen_disks: 0, retired_disks: 0, failed_disks: 0, avg_lifetime_days: 0,
      replacement_rate_per_year: 0, projected_cost_next_year_cents: 0, total_spent_cents: 0, currency: "EUR",
    },
  },
};
const APPS = {
  "/api/apps": {
    helper: "ready",
    runtime: { backend: "docker", installed: true, compose: true, running: true, checked: true, ready: true, missing: [], install: { supported: true } },
    apps: [{ id: "example", title: "Example app", custom: true, installed_at: "2026-01-10T10:00:00Z", status: "running" }],
  },
};
const openDisk = (p) => p.getByRole("button", { name: /Example 4TB/ }).click();
const userProfile = async (p) => {
  await p.getByRole("button", { name: "Actions for admin" }).click();
  await click("View profile")(p);
};
const editNode = async (p) => {
  await openNode(p);
  await click("Edit the node")(p);
};

// `signedOut` pages are opened without a session: the sign-in form, and (with
// `fresh`, photographed before the admin exists) the first-run setup page.
export const PAGES = [
  { id: "setup", route: "#/", signedOut: true, fresh: true },
  { id: "sign-in", route: "#/", signedOut: true },
  { id: "dashboard", route: "#/" },
  { id: "nodes", route: "#/servers" },
  { id: "node-general", route: "#/servers", steps: openNode },
  { id: "node-ssh", route: "#/servers", steps: nodeTab("SSH terminal") },
  { id: "node-files", route: "#/servers", steps: nodeTab("File editor") },
  { id: "services", route: "#/plugins" }, // also holds the Apps panel
  { id: "store", route: "#/plugins/store" },
  { id: "automations", route: "#/automations" },
  { id: "admin-accounts", route: "#/users" },
  { id: "admin-roles", route: "#/users/roles" },
  { id: "admin-activity", route: "#/users/activity" },
  { id: "updates", route: "#/updates" },
  { id: "account", route: "#/account" },
  // The form that sets up two-factor; the step with the QR code is random, so not photographed.
  { id: "account-two-factor", route: "#/account", steps: (p) => p.getByRole("switch", { name: "Two-factor authentication" }).click() },
  ...["account", "appearance", "lab", "features", "network", "security", "notifications", "database", "metrics", "backup", "updates"].map(settings),
  { id: "nodes-filter-panel", route: "#/servers", steps: (p) => p.getByRole("button", { name: "Filter", exact: true }).click() },
  { id: "nodes-add-panel", route: "#/servers", steps: (p) => p.getByRole("button", { name: "Add a server", exact: true }).click() },
  { id: "account-menu", route: "#/", steps: (p) => p.getByRole("button", { name: /^Account: / }).click() },
  // The disks page, empty and with a disk, and the automated app builder (#1264).
  { id: "disks", route: "#/disks" },
  { id: "disks-filled", route: "#/disks", mock: DISKS },
  { id: "services-apps", route: "#/plugins", mock: APPS },
  { id: "app-builder", route: "#/plugins", mock: APPS, steps: click("Add an automated app") },
  // Dialogs.
  { id: "dialog-disk", route: "#/disks", mock: DISKS, steps: openDisk },
  { id: "dialog-custom-app", route: "#/plugins", mock: APPS, steps: click("Add a custom app") },
  { id: "dialog-add-user", route: "#/users", steps: click("Add a user") },
  { id: "dialog-user-profile", route: "#/users", steps: userProfile },
  { id: "dialog-add-role", route: "#/users/roles", steps: click("Add a role") },
  { id: "dialog-edit-node", route: "#/servers", steps: editNode },
  { id: "dialog-add-ntfy", route: "#/settings/notifications", steps: click("Add an ntfy channel") },
];

// Not covered (docs/development.md): dialogs and menus other than the ones
// above, a hub with several agents, Italian, the Store with a real catalogue,
// runs in progress, the terminal in use, a hub with HTTPS.

const VIEWPORTS = {
  desktop: { viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 },
  mobile: { viewport: { width: 390, height: 844 }, deviceScaleFactor: 1, isMobile: true, hasTouch: true },
};

// The live parts: they change between two runs of the same build (metric
// values, load, uptime, "5s ago", ids, charts). Before every screenshot they are
// hidden with `visibility: hidden` (the box stays, so the layout does not move)
// and their text becomes "0", so a longer value does not widen a table column. Two ways to find them, both applied to BOTH builds:
//  - LIVE: CSS selectors of whole areas (charts, telemetry cards);
//  - LIVE_TEXT: a text that matches one of these patterns, found on the element
//    that holds it, so the list does not depend on class names that change
//    when the dashboard is restructured.
// Add to them when a clean run (same revision before and after) reports a
// difference that live data causes.
const LIVE = [
  "[data-live]", // an element can mark itself
  "time",
  ".status-dot", // the pulsing dot
  "canvas",
  "[class*='chart']",
  "[class*='sparkline']",
  ".telemetry-card", // values, and a highlight that depends on them
];
const LIVE_TEXT = [
  "\\bagent-[0-9a-f]{6,}", // agent ids
  "\\b[0-9a-f]{16,}\\b", // other ids and fingerprints
  "\\d\\s?%", // percentages
  "\\d\\s?[KMGT]?i?B/s", // rates
  "\\b\\d+(\\.\\d+)?\\s?[smhd]\\b", // uptime, "5s ago", "1824d"
  "\\bago\\b",
  "\\bnow\\b", // "just now"
  "\\d{1,2}:\\d{2}", // clock times
  "\\d{4}-\\d{2}-\\d{2}", // dates
  "\\d+\\.\\d+\\s*[·/]\\s*\\d", // load average
  "\\bport \\d{4,5}\\b", // the agent listener port is random
  "127\\.0\\.0\\.1:\\d+", // so is the hub's
  "\\d+/\\d+/\\d{4}", // dates (a certificate's end)
  "\\bdays\\b",
  "\\d\\s?[KMGT]iB\\b", // memory and disk sizes ("1.6 GiB of 13.4 GiB used")
  "^\\s*(received|sent)\\s*$", // headers of the network table: its columns follow the live rates
];

// hideLive runs in the page.
function hideLive({ selectors, patterns }) {
  const re = patterns.map((p) => new RegExp(p, "i"));
  const hide = (el) => {
    el.textContent = "0"; // the same text in both runs, so a table column has the same width
    el.style.setProperty("visibility", "hidden", "important");
  };
  for (const el of document.querySelectorAll("body *")) {
    if (el.closest("svg") && el.tagName !== "svg") continue;
    if (el.children.length === 0 && re.some((r) => r.test(el.textContent || ""))) hide(el);
  }
  for (const el of document.querySelectorAll(selectors.join(","))) el.style.setProperty("visibility", "hidden", "important");
}

// Pinned before the page loads, so two runs start in the same state.
const FIXED_TIME = new Date("2026-01-15T10:00:00Z");
const FREEZE_CSS = "*,*::before,*::after{animation:none!important;transition:none!important;caret-color:transparent!important}";

// ---------------------------------------------------------------------------
// Arguments
// ---------------------------------------------------------------------------
function parseArgs(argv) {
  const o = {
    out: "visual-compare-artifacts", viewports: ["desktop", "mobile"], themes: ["dark", "light"],
    threshold: 24, tolerance: 0.002, only: null, keep: false, capture: false, list: false,
  };
  const need = (i) => {
    if (i + 1 >= argv.length) throw new Error(`${argv[i]} needs a value`);
    return argv[i + 1];
  };
  for (let i = 0; i < argv.length; i++) {
    switch (argv[i]) {
      case "--rev": o.rev = need(i++); break;
      case "--out": o.out = need(i++); break;
      case "--only": o.only = need(i++); break;
      case "--viewports": o.viewports = need(i++).split(","); break;
      case "--themes": o.themes = need(i++).split(","); break;
      case "--threshold": o.threshold = Number(need(i++)); break;
      case "--tolerance": o.tolerance = Number(need(i++)); break;
      case "--before-bin": o.beforeBin = resolve(need(i++)); break;
      case "--after-bin": o.afterBin = resolve(need(i++)); break;
      case "--bin": o.bin = resolve(need(i++)); break;
      case "--dir": o.dir = resolve(need(i++)); break;
      case "--keep": o.keep = true; break;
      case "--capture": o.capture = true; break;
      case "--list": o.list = true; break;
      case "--help": case "-h": o.help = true; break;
      default: throw new Error(`unknown flag ${argv[i]}`);
    }
  }
  for (const v of o.viewports) if (!VIEWPORTS[v]) throw new Error(`unknown viewport ${v} (desktop, mobile)`);
  for (const t of o.themes) if (!["dark", "light"].includes(t)) throw new Error(`unknown theme ${t} (dark, light)`);
  if (!Number.isFinite(o.threshold) || !Number.isFinite(o.tolerance)) throw new Error("--threshold and --tolerance are numbers");
  return o;
}

const selected = (o) => PAGES.filter((p) => !o.only || new RegExp(o.only).test(p.id));
const shotName = (page, vp, theme) => `${page.id}.${vp}.${theme}`;

// ---------------------------------------------------------------------------
// Build
// ---------------------------------------------------------------------------
function run(cmd, args, cwd, what) {
  console.log(`  ${what}`);
  const r = spawnSync(cmd, args, { cwd, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"], maxBuffer: 1 << 28 });
  if (r.status !== 0) throw new Error(`${what} failed (${cmd} ${args.join(" ")} in ${cwd}):\n${r.stdout}\n${r.stderr}`);
}

// build makes the dashboard and the binary of the source tree in dir.
function build(dir, bin, label) {
  console.log(`Building the ${label} (${dir})`);
  // vite builds into internal/webui/dist, outside the dashboard project, and
  // does not empty it: old hashed files would pile up.
  rmSync(join(dir, "internal/webui/dist/assets"), { recursive: true, force: true });
  run("npm", ["ci", "--ignore-scripts"], join(dir, "dashboard"), "npm ci");
  run("npm", ["run", "build"], join(dir, "dashboard"), "npm run build");
  // No version flag: both binaries show the same version text.
  run("go", ["build", "-o", bin, "./cmd/regulus"], dir, "go build");
}

// ---------------------------------------------------------------------------
// Capture (child process: one binary, one hub, one agent)
// ---------------------------------------------------------------------------
async function capture(o) {
  const { PASSWORD, chromium, startAgent, startHub } = await import("./harness.mjs");
  const pages = selected(o);
  mkdirSync(o.dir, { recursive: true });
  const log = [];
  const hub = await startHub();
  const browser = await chromium.launch({ executablePath: process.env.REGULUS_BROWSER || undefined });
  const shootAll = async (wanted, state) => {
    for (const vp of o.viewports) {
      for (const theme of o.themes) {
        for (const page of wanted) {
          const name = shotName(page, vp, theme);
          log.push(await shoot(browser, hub, page.signedOut ? undefined : state, page, vp, theme, join(o.dir, `${name}.png`)));
        }
      }
    }
  };
  try {
    // The setup page exists only while there is no admin.
    await shootAll(pages.filter((p) => p.fresh));
    // The admin is made through the setup page, then ONE agent is enrolled: with
    // two, the cards swap places between runs.
    const setup = await browser.newContext({ baseURL: hub.base, bypassCSP: true, reducedMotion: "reduce" });
    const p = await setup.newPage();
    await p.goto("/");
    await p.getByLabel("Username").fill("admin");
    await p.getByLabel("Password (at least 10 characters)").fill(PASSWORD);
    await p.getByLabel("Repeat the password").fill(PASSWORD);
    await p.getByLabel("Setup token").fill(hub.setupToken);
    await p.getByRole("button", { name: "Create the admin" }).click();
    await p.getByRole("link", { name: "Nodes" }).waitFor();
    await setup.request.post("/api/account/reauth", { data: { password: PASSWORD } });
    const res = await setup.request.post("/api/enrollment-tokens", { data: { name: "web1" } });
    if (res.status() !== 201) throw new Error(`enrollment token: ${res.status()} ${await res.text()}`);
    await startAgent(hub, "web1", (await res.json()).token);
    const state = await setup.storageState();
    await setup.close();

    await shootAll(pages.filter((p) => !p.fresh), state);
  } finally {
    await browser.close();
    await hub.cleanup();
    writeFileSync(join(o.dir, "capture.log"), log.map((l) => `${l.name}\t${l.note}`).join("\n") + "\n");
  }
}

async function shoot(browser, hub, state, page, vpName, theme, file) {
  const context = await browser.newContext({
    baseURL: hub.base, storageState: state, bypassCSP: true, reducedMotion: "reduce", colorScheme: theme, ...VIEWPORTS[vpName],
  });
  const notes = [];
  try {
    await context.addInitScript((t) => {
      localStorage.setItem("regulus.theme", t);
      for (const f of ["automations", "apps", "plugins"]) localStorage.setItem(`regulus.feature.${f}`, "on");
    }, theme);
    await context.clock.setFixedTime(FIXED_TIME);
    for (const [path, json] of Object.entries(page.mock ?? {})) {
      await context.route(
        (url) => url.pathname === path,
        (route) => (route.request().method() === "GET" ? route.fulfill({ json }) : route.continue()),
      );
    }
    const p = await context.newPage();
    p.setDefaultTimeout(10000);
    p.on("pageerror", (e) => notes.push(`pageerror: ${e.message}`));
    await p.goto("/");
    await p.evaluate((h) => { location.hash = h; }, page.route);
    await p.addStyleTag({ content: FREEZE_CSS });
    const shown = page.signedOut ? p.locator("main.auth form") : p.getByRole("link", { name: "Nodes" }).first();
    await shown.waitFor({ timeout: 30000 });
    // The agent is online before the first page is photographed.
    if (page.route === "#/servers") await p.getByRole("link", { name: /^Open the node / }).first().waitFor({ timeout: 30000 });
    try {
      await page.steps?.(p);
    } catch (e) {
      notes.push(`step failed: ${String(e.message).split("\n")[0]}`);
    }
    await settle(p);
    await p.evaluate(hideLive, { selectors: LIVE, patterns: LIVE_TEXT });
    await p.screenshot({ path: file, fullPage: true });
  } catch (e) {
    notes.push(`capture failed: ${String(e.message).split("\n")[0]}`);
  } finally {
    await context.close();
  }
  return { name: basename(file, ".png"), note: notes.join("; ") || "ok" };
}

// settle waits for fonts and for the layout to stop moving: the widget grid
// of the dashboard places its cells after the first paint.
async function settle(p) {
  await p.evaluate(() => document.fonts.ready);
  let last = "";
  let same = 0;
  for (let i = 0; i < 50 && same < 3; i++) {
    const sig = await p.evaluate(() =>
      `${document.documentElement.scrollHeight}x${document.documentElement.scrollWidth}:` +
      [...document.querySelectorAll("main *")].slice(0, 400).map((e) => { const r = e.getBoundingClientRect(); return `${r.x | 0},${r.y | 0},${r.width | 0},${r.height | 0}`; }).join(";"));
    same = sig === last ? same + 1 : 0;
    last = sig;
    await p.waitForTimeout(150);
  }
  await p.waitForTimeout(200);
}

// ---------------------------------------------------------------------------
// Compare
// ---------------------------------------------------------------------------
function comparePair(PNG, beforeFile, afterFile, diffFile, threshold) {
  const a = existsSync(beforeFile) ? PNG.sync.read(readFileSync(beforeFile)) : null;
  const b = existsSync(afterFile) ? PNG.sync.read(readFileSync(afterFile)) : null;
  if (!a || !b) return { status: "missing", side: !a ? "before" : "after", share: 100 };
  const w = Math.max(a.width, b.width);
  const h = Math.max(a.height, b.height);
  const sizeDiffers = a.width !== b.width || a.height !== b.height;
  const diff = new PNG({ width: w, height: h });
  let count = 0;
  const px = (img, x, y) => (x < img.width && y < img.height ? (y * img.width + x) * 4 : -1);
  for (let y = 0; y < h; y++) {
    for (let x = 0; x < w; x++) {
      const i = (y * w + x) * 4;
      const ia = px(a, x, y);
      const ib = px(b, x, y);
      let differs;
      if (ia < 0 || ib < 0) differs = true; // outside one of the two images
      else differs = Math.abs(a.data[ia] - b.data[ib]) + Math.abs(a.data[ia + 1] - b.data[ib + 1]) + Math.abs(a.data[ia + 2] - b.data[ib + 2]) > threshold;
      if (differs) {
        count++;
        diff.data[i] = 255; diff.data[i + 1] = 0; diff.data[i + 2] = 60; diff.data[i + 3] = 255;
      } else {
        // The page, faded, so the red shows where on the page it is.
        const v = ib >= 0 ? b.data[ib] : 0;
        const g = ib >= 0 ? Math.round(255 - (255 - ((v + b.data[ib + 1] + b.data[ib + 2]) / 3)) * 0.25) : 255;
        diff.data[i] = diff.data[i + 1] = diff.data[i + 2] = g; diff.data[i + 3] = 255;
      }
    }
  }
  const share = (count / (w * h)) * 100;
  if (count > 0 || sizeDiffers) writeFileSync(diffFile, PNG.sync.write(diff));
  return {
    status: sizeDiffers ? "size" : count > 0 ? "pixels" : "identical",
    count, share, before: `${a.width}x${a.height}`, after: `${b.width}x${b.height}`,
  };
}

function compareAll(o, outDir) {
  const { PNG } = createRequire(join(HERE, "package.json"))("pngjs");
  mkdirSync(join(outDir, "diff"), { recursive: true });
  const notes = (side) => {
    const f = join(outDir, side, "capture.log");
    return existsSync(f) ? Object.fromEntries(readFileSync(f, "utf8").trim().split("\n").map((l) => l.split("\t"))) : {};
  };
  const nb = notes("before");
  const na = notes("after");
  const results = [];
  for (const page of selected(o)) {
    for (const vp of o.viewports) {
      for (const theme of o.themes) {
        const name = shotName(page, vp, theme);
        const r = comparePair(PNG, join(outDir, "before", `${name}.png`), join(outDir, "after", `${name}.png`), join(outDir, "diff", `${name}.png`), o.threshold);
        r.name = name;
        r.note = [nb[name] && nb[name] !== "ok" ? `before: ${nb[name]}` : "", na[name] && na[name] !== "ok" ? `after: ${na[name]}` : ""].filter(Boolean).join("; ");
        r.pass = r.status === "identical" || (r.status === "pixels" && r.share <= o.tolerance);
        results.push(r);
      }
    }
  }
  return results;
}

function report(o, outDir, results, revLabel) {
  const failed = results.filter((r) => !r.pass);
  const pct = (r) => `${r.share.toFixed(r.share < 0.1 ? 3 : 2)}%`;
  const lines = [
    "# Visual comparison", "",
    `Before: \`${revLabel}\`. After: the working tree. ${results.length} screenshots (${o.viewports.join(", ")}; ${o.themes.join(", ")}).`,
    `A pixel differs when the summed channel difference is above ${o.threshold}; a page passes at ${o.tolerance}% or less.`, "",
    `**${failed.length} of ${results.length} differ.**`, "",
  ];
  if (failed.length) {
    lines.push("| Screenshot | Result | Share | Size before / after | Diff |", "|---|---|---|---|---|");
    const order = { missing: 0, size: 1, pixels: 2 };
    for (const r of [...failed].sort((x, y) => order[x.status] - order[y.status] || y.share - x.share)) {
      const label = r.status === "size" ? "size differs (look first)" : r.status === "missing" ? `missing in ${r.side}` : "pixels differ";
      lines.push(`| ${r.name} | ${label} | ${pct(r)} | ${r.before ?? "-"} / ${r.after ?? "-"} | ${r.status === "missing" ? "-" : `[diff](diff/${r.name}.png)`} |`);
    }
    lines.push("");
  }
  const noted = results.filter((r) => r.note);
  if (noted.length) {
    lines.push("## Steps that did not complete", "");
    for (const r of noted) lines.push(`- ${r.name}: ${r.note}`);
    lines.push("");
  }
  const within = results.filter((r) => r.pass && r.status !== "identical");
  if (within.length) lines.push(`${within.length} screenshot(s) differ within the tolerance: ${within.map((r) => r.name).join(", ")}.`, "");
  lines.push("Not covered: a hub with several agents, Italian, the Store with a real catalogue, dialogs and menus other than the ones in PAGES, runs in progress, the terminal in use, a hub with HTTPS. See docs/development.md.", "");
  writeFileSync(join(outDir, "report.md"), lines.join("\n"));
  writeFileSync(join(outDir, "report.json"), JSON.stringify({ rev: revLabel, threshold: o.threshold, tolerance: o.tolerance, differing: failed.length, total: results.length, results }, null, 2) + "\n");
  return failed;
}

// ---------------------------------------------------------------------------
async function main() {
  const o = parseArgs(process.argv.slice(2));
  if (o.help) return console.log(USAGE);
  if (o.list) return console.log(selected(o).map((p) => `${p.id}\t${p.route}`).join("\n"));
  if (o.capture) {
    return capture(o);
  }
  if (!o.rev && !(o.beforeBin && o.afterBin)) throw new Error(`--rev is required\n\n${USAGE}`);
  if (selected(o).length === 0) throw new Error(`--only ${o.only} matches no page (see --list)`);

  const outDir = resolve(o.out);
  rmSync(outDir, { recursive: true, force: true });
  mkdirSync(outDir, { recursive: true });
  const work = mkdtempSync(join(tmpdir(), "regulus-visual-"));
  const worktree = join(work, "before");
  let made = false;
  try {
    let beforeBin = o.beforeBin;
    let afterBin = o.afterBin;
    if (!beforeBin) {
      execFileSync("git", ["worktree", "add", "--detach", worktree, o.rev], { cwd: ROOT, stdio: "pipe" });
      made = true;
      beforeBin = join(work, "regulus-before");
      build(worktree, beforeBin, `BEFORE dashboard from ${o.rev}`);
    }
    if (!afterBin) {
      afterBin = join(work, "regulus-after");
      build(ROOT, afterBin, "AFTER dashboard from the working tree");
    }
    const passthrough = ["--viewports", o.viewports.join(","), "--themes", o.themes.join(","), ...(o.only ? ["--only", o.only] : [])];
    for (const [side, bin] of [["before", beforeBin], ["after", afterBin]]) {
      console.log(`Capturing ${side}`);
      const r = spawnSync(process.execPath, [fileURLToPath(import.meta.url), "--capture", "--bin", bin, "--dir", join(outDir, side), ...passthrough], {
        stdio: "inherit",
        env: { ...process.env, REGULUS_BIN: bin, NODE_PATH: process.env.NODE_PATH || execFileSync("npm", ["root", "-g"], { encoding: "utf8" }).trim() },
      });
      if (r.status !== 0) throw new Error(`capturing the ${side} dashboard failed`);
    }
    const results = compareAll(o, outDir);
    const failed = report(o, outDir, results, o.rev ?? o.beforeBin);
    console.log(`\n${failed.length} of ${results.length} screenshots differ. Report: ${relative(process.cwd(), join(outDir, "report.md")) || "report.md"}`);
    for (const r of failed.slice(0, 40)) console.log(`  ${r.name}: ${r.status}${r.share !== undefined ? ` ${r.share.toFixed(2)}%` : ""}`);
    process.exitCode = failed.length ? 1 : 0;
  } finally {
    if (made && !o.keep) {
      try {
        execFileSync("git", ["worktree", "remove", "--force", worktree], { cwd: ROOT, stdio: "pipe" });
      } catch {
        // the directory is removed below
      }
    }
    if (!o.keep) rmSync(work, { recursive: true, force: true });
    else console.log(`Kept ${work}`);
    if (made && !o.keep) {
      try {
        execFileSync("git", ["worktree", "prune"], { cwd: ROOT, stdio: "pipe" });
      } catch {
        // nothing to prune
      }
    }
  }
}

if (import.meta.url === `file://${process.argv[1]}` || process.argv[1]?.endsWith("compare.mjs")) {
  main().catch((e) => {
    console.error(e.message ?? e);
    process.exit(2);
  });
}
