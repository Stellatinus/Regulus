// The dashboard in a real browser, against the real hub binary and real agents
// (#390). Run it with `make browser-test`; see docs/development.md for what it
// covers and what stays manual.
//
// The scenarios share one hub and run in order: the first creates the admin
// through the page, the others sign in as that admin. Each scenario gets a
// browser context of its own, with a Playwright trace; a failed one leaves a
// screenshot, the trace and the console in browser-test-artifacts/ (a CI
// artifact), a passing one leaves nothing.
import assert from "node:assert/strict";
import { after, before, describe, it } from "node:test";
import { BIN, BROWSER, ENGINE, PASSWORD, keepFailure, startAgent, startHub, totp } from "./harness.mjs";

let hub;
let browser;
let secret; // the two-factor secret, once the scenario that makes it has run
const cspViolations = [];

before(async () => {
  hub = await startHub();
  browser = await BROWSER.launch({ executablePath: process.env.REGULUS_BROWSER || undefined });
});

after(async () => {
  await browser?.close();
  await hub?.cleanup();
});

// Firefox does not support Playwright's isMobile option (#393): its phone
// contexts keep the viewport and touch, which is what the layout checks need.
function contextOptions(options) {
  if (ENGINE !== "firefox") return options;
  const rest = { ...options };
  delete rest.isMobile;
  return rest;
}

// scenario runs fn(page, context) in a fresh context. options are the context
// options (viewport, locale…).
async function scenario(name, fn, options = {}) {
  const context = await browser.newContext({ baseURL: hub.base, ...contextOptions(options) });
  await context.tracing.start({ screenshots: true, snapshots: true });
  const page = await context.newPage();
  const consoleLines = [];
  page.on("console", (m) => {
    consoleLines.push(`${m.type()}: ${m.text()}`);
    if (/content security policy/i.test(m.text())) cspViolations.push(`${name}: ${m.text()}`);
  });
  page.on("pageerror", (e) => consoleLines.push(`pageerror: ${e.message}`));
  try {
    await fn(page, context);
    await context.tracing.stop();
  } catch (error) {
    await keepFailure(name, context, page, consoleLines, error);
    throw error;
  } finally {
    await context.close();
  }
}

async function signIn(page, code) {
  await page.goto("/");
  await page.getByLabel("Username").fill("admin");
  await page.getByLabel("Password").fill(PASSWORD);
  await page.getByRole("button", { name: "Sign in" }).click();
  if (code) {
    await page.getByLabel("Authentication code").fill(code);
    await page.getByRole("button", { name: "Verify" }).click();
  }
  await page.getByRole("link", { name: "Nodes" }).waitFor();
}

async function openSettings(page) {
  await page.getByRole("button", { name: /^Account: admin/ }).click();
  await page.getByRole("menuitem", { name: "Settings" }).click();
  await page.getByRole("link", { name: "Appearance and language" }).click();
}

const luminance = (rgb) => {
  const [r, g, b] = rgb.match(/\d+/g).map(Number);
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};

describe("the dashboard in a real browser", { concurrency: false }, () => {
  it("creates the first admin from the setup token", () =>
    scenario("first admin", async (page) => {
      await page.goto("/");
      await page.getByRole("heading", { name: "Create the admin account" }).waitFor();
      await page.getByLabel("Username").fill("admin");
      await page.getByLabel("Password (at least 10 characters)").fill(PASSWORD);
      await page.getByLabel("Repeat the password").fill(PASSWORD);
      // A wrong token is refused with a sentence, and nothing is created.
      await page.getByLabel("Setup token").fill("not-the-token");
      await page.getByRole("button", { name: "Create the admin" }).click();
      await page.getByText("The setup token is not valid").waitFor();
      await page.getByLabel("Setup token").fill(hub.setupToken);
      await page.getByRole("button", { name: "Create the admin" }).click();
      await page.getByRole("link", { name: "Nodes" }).waitFor();
    }));

  it("shows a connected agent live, without a reload", () =>
    scenario("live stream", async (page, context) => {
      await signIn(page);
      await page.goto("/#/servers");
      await page.getByRole("heading", { name: "Nodes" }).first().waitFor();
      assert.equal(await page.getByRole("link", { name: "Open the node web1" }).count(), 0, "no server yet");
      // The page is open on a live stream (a WebSocket) before the agent exists.
      await page.getByText(/^\d+\/\d+ Online$/).waitFor();

      await context.request.post("/api/account/reauth", { data: { password: PASSWORD } });
      const res = await context.request.post("/api/enrollment-tokens", { data: { name: "web1" } });
      assert.equal(res.status(), 201, await res.text());
      const { token } = await res.json();
      await startAgent(hub, "web1", token);

      // The card appears and turns online by itself: the page was not reloaded.
      await page.getByRole("link", { name: "Open the node web1" }).waitFor({ timeout: 30000 });
      await page.getByText("online", { exact: true }).waitFor({ timeout: 30000 });
    }));

  // #692: a lost connection must not wipe what the administrator was reading.
  // The browser is cut off from the hub (offline), the Updates page, the node
  // window and the Recent activity list are watched for more than 60 seconds,
  // and each must still show what it showed, marked as old; when the hub is
  // reachable again the marking goes and the data is read again.
  it("keeps what is on screen when the connection to the hub is lost", () =>
    scenario("lost connection", async (page, context) => {
      // Going offline does not end a WebSocket that is already open, so the
      // live stream goes through a route that can be cut, as a stopped hub would.
      let cut = false;
      let stream = null;
      await page.routeWebSocket(/\/api\/stream/, (ws) => {
        if (cut) {
          ws.close();
          return;
        }
        ws.connectToServer();
        stream = ws;
      });
      await signIn(page);
      await page.goto("/#/servers");
      await page.getByRole("link", { name: "Open the node web1" }).first().waitFor({ timeout: 30000 });
      const nodeHref = await page.getByRole("link", { name: "Open the node web1" }).first().getAttribute("href");
      const stale = page.getByTestId("stale-notice");

      const pages = [
        ["Updates", "/#/settings/updates", () => page.getByRole("region", { name: "Regulus Mesh on this hub" })],
        ["node window", `/${nodeHref}`, () => page.getByRole("dialog").or(page.locator(".node-window")).first()],
        // The heading with #audit-heading is gone (#910): the tab above the page
        // names it, and the section keeps the name for screen readers. The
        // toolbar of the panel is the element that stays.
        ["Recent activity", "/#/users/activity", () => page.locator("section.panel:has(.audit-bar)")],
      ];
      // "Reported 1s ago" and the live numbers move on their own; the rest must stay as it was.
      // A live number is its value and its unit: a quiet network reads "0 B/s"
      // after a busy one read "2.1 KiB/s", so the unit of a rate, a size or a
      // percentage is ignored too, as the visual comparison does (#847).
      const text = (t) => ((t || "").trim())
        .replace(/(\b\d+\s*(seconds?|minutes?|hours?|days?|s|m|h|d)\s+)+ago\b/g, "N ago")
        .replace(/\d[\d.,]*\s?[KMGT]?i?B\/s/g, "#/s")
        .replace(/\d[\d.,]*\s?[KMGT]?i?B\b/g, "# size")
        .replace(/\d[\d.,]*\s?%/g, "#%")
        .replace(/\b(?:High threshold|Critical threshold|live)\b/g, "state")
        .replace(/[\d.]+/g, "#");
      // Each page is on screen when the hub goes away (a page opened while the
      // hub is already down has nothing to show: that is #903). The first one
      // stays cut for longer than the 60 seconds after which the pill turns red.
      let first = true;
      for (const [name, url, find] of pages) {
        await page.goto(url);
        await find().waitFor({ timeout: 30000 });
        // The disks of the node window come from a request of their own and
        // start as "Loading the disks…". Take the "before" picture only once
        // that panel has its final text, or its arrival after the snapshot
        // reads as a change made by the lost connection.
        if (name === "node window") {
          await page.getByText("Loading the disks…").waitFor({ state: "detached", timeout: 30000 });
        }
        const before = text(await find().innerText());
        assert.ok(before.length > 0, `${name} shows something`);
        cut = true;
        await context.setOffline(true);
        await stream?.close();
        await stale.waitFor({ timeout: 30000 });
        await page.waitForTimeout(first ? 65000 : 3000);
        first = false;
        assert.equal(text(await find().innerText()), before, `${name} keeps its content while the hub is unreachable`);
        await stale.waitFor();
        // The hub is reachable again: the marking goes and the content is still there.
        cut = false;
        await context.setOffline(false);
        await stale.waitFor({ state: "detached", timeout: 60000 });
        assert.equal(text(await find().innerText()), before, `${name} still shows its content when the hub is back`);
      }
    }));

  it("switches between English and Italian", () =>
    scenario("language", async (page) => {
      await signIn(page);
      // The language is chosen in Settings, in the account menu of the notch.
      await openSettings(page);
      await page.getByLabel("Language", { exact: true }).selectOption("it");
      await page.getByRole("link", { name: "Nodi" }).waitFor();
      assert.equal(await page.getByRole("link", { name: "Nodes" }).count(), 0);
      assert.equal(await page.locator("html").getAttribute("lang"), "it");
      await page.getByLabel("Lingua", { exact: true }).selectOption("en");
      await page.getByRole("link", { name: "Nodes" }).waitFor();
      assert.equal(await page.locator("html").getAttribute("lang"), "en");
    }));

  it("has a light and a dark theme", () =>
    scenario("themes", async (page) => {
      await signIn(page);
      await openSettings(page);
      const background = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
      await page.getByRole("button", { name: "Light", exact: true }).click();
      assert.equal(await page.locator("html").getAttribute("data-theme"), "light");
      const light = luminance(await background());
      await page.getByRole("button", { name: "Dark", exact: true }).click();
      assert.equal(await page.locator("html").getAttribute("data-theme"), "dark");
      const dark = luminance(await background());
      assert.ok(light > 200 && dark < 80 && light > dark, `light ${light}, dark ${dark}`);
    }));

  it("fits a phone screen without a horizontal scrollbar", () =>
    scenario(
      "phone layout",
      async (page) => {
        await signIn(page);
        const routes = ["/", "/servers", "/plugins", "/plugins/store", "/users", "/users/roles", "/users/activity", "/updates", "/automations", "/settings", "/settings/appearance", "/settings/features", "/settings/updates"];
        for (const r of routes) {
          await page.goto(`/#${r}`);
          await page.waitForLoadState("networkidle");
          const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
          assert.ok(over <= 0, `${r}: the page is ${over}px wider than the screen`);
        }
        // The page of a server too, with its charts.
        await page.goto("/#/servers");
        await page.getByRole("link", { name: "Open the node web1" }).click();
        // The CPU telemetry card of the design (.telemetry-card); its label is
        // a caption, not a heading.
        await page.locator('.telemetry-card[data-metric="cpu"]').waitFor({ timeout: 30000 });
        // Measure the settled page, as for the other routes: the disks panel
        // (and its badges) arrives from its own request.
        await page.waitForLoadState("networkidle");
        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(over <= 0, `the server page is ${over}px wider than the screen`);
      },
      { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true },
    ));

  // A phone, and a phone on its side, in both languages and both themes (#637):
  // what #617 and #619 fixed by hand and checked with screenshots is checked
  // here against the real hub: no sideways scroll, the top bar spans the
  // window, the compact list is one line a row, the node window fits the screen
  // with its header and close button in view and its body scrolling, and a
  // window blurs the page behind it, which is inert.
  const phones = [
    { name: "phone 360x640", viewport: { width: 360, height: 640 } },
    { name: "phone on its side 780x360", viewport: { width: 780, height: 360 } },
  ];
  for (const phone of phones) {
    for (const [locale, scheme] of [["en-US", "dark"], ["it-IT", "light"], ["en-US", "light"], ["it-IT", "dark"]]) {
      it(`keeps the dashboard usable on a ${phone.name} (${locale}, ${scheme})`, () =>
        scenario(
          `phone ${phone.viewport.width}x${phone.viewport.height} ${locale} ${scheme}`,
          async (page) => {
            const it = locale === "it-IT";
            await signIn(page); // the sign-in form is in English: the language is chosen after it
            if (it) {
              await openSettings(page);
              await page.getByLabel("Language", { exact: true }).selectOption("it");
              await page.getByRole("link", { name: "Nodi" }).waitFor();
            }
            const overflow = () => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
            for (const route of ["/servers", "/users", "/settings/appearance"]) {
              await page.goto(`/#${route}`);
              await page.waitForLoadState("networkidle");
              assert.ok((await overflow()) <= 0, `${route}: the page is ${await overflow()}px wider than the screen`);
            }

            // The top bar spans the window.
            await page.goto("/#/servers");
            await page.getByRole("link", { name: it ? "Apri il nodo web1" : "Open the node web1" }).waitFor({ timeout: 30000 });
            const header = await page.locator(".top-header").boundingBox();
            assert.ok(header && header.x <= 1 && Math.abs(header.width - phone.viewport.width) <= 2, `the top bar is ${header?.width}px wide on a ${phone.viewport.width}px screen`);

            // The compact list: one line a row.
            await page.getByRole("button", { name: it ? "Vista compatta (elenco)" : "Compact view (list)" }).click();
            const row = await page.locator(".server-row").first().boundingBox();
            assert.ok(row, "no row in the compact list");
            const lineHeight = await page.locator(".server-row .card-name").first().evaluate((el) => parseFloat(getComputedStyle(el).lineHeight) || parseFloat(getComputedStyle(el).fontSize) * 1.4);
            assert.ok(row.height <= lineHeight * 4.5, `a compact row is ${row.height}px high (a line is ${lineHeight}px)`);
            assert.ok((await overflow()) <= 0, "the compact list scrolls sideways");

            // The node window fits the screen; its header and close button are in view.
            await page.locator(".server-row").first().click();
            const win = page.locator(".node-window");
            await win.waitFor();
            const box = await win.boundingBox();
            assert.ok(box && box.x >= -1 && box.y >= -1 && box.x + box.width <= phone.viewport.width + 1 && box.y + box.height <= phone.viewport.height + 1,
              `the node window is ${JSON.stringify(box)} on a ${phone.viewport.width}x${phone.viewport.height} screen`);
            const close = await page.getByRole("button", { name: it ? "Chiudi la finestra del nodo" : "Close the node window" }).boundingBox();
            assert.ok(close && close.y >= 0 && close.y + close.height <= phone.viewport.height && close.x + close.width <= phone.viewport.width, "the close button is not in view");
            const headBox = await page.locator(".node-head").boundingBox();
            assert.ok(headBox && headBox.y >= -1 && headBox.y + headBox.height <= phone.viewport.height, "the header of the window is not in view");
            const bodyScroll = await page.locator(".node-window .node-body").first().evaluate((el) => getComputedStyle(el).overflowY);
            assert.ok(["auto", "scroll"].includes(bodyScroll), `the body of the window does not scroll (overflow-y: ${bodyScroll})`);

            // A window blurs the page behind it, and the page is inert.
            const blurInfo = await page.locator(".node-backdrop").first().evaluate((el) => {
              const cs = getComputedStyle(el);
              return { cls: el.className, blur: cs.backdropFilter, webkit: cs.webkitBackdropFilter, token: cs.getPropertyValue("--modal-blur"), display: cs.display };
            });
            assert.ok(blurInfo.blur && blurInfo.blur !== "none", `the page behind the window is not blurred: ${JSON.stringify(blurInfo)}`);
            const inert = await page.evaluate(() => [...document.body.children].filter((el) => el.hasAttribute("inert")).length);
            assert.ok(inert >= 1, "the page behind the window is not inert");

            // Closing gives the page back.
            await page.getByRole("button", { name: it ? "Chiudi la finestra del nodo" : "Close the node window" }).click();
            await page.locator(".node-window").waitFor({ state: "detached" });
            assert.equal(await page.evaluate(() => [...document.body.children].filter((el) => el.hasAttribute("inert")).length), 0, "the page stayed inert");

            if (it) {
              await page.goto("/#/settings/appearance");
              await page.getByLabel("Lingua", { exact: true }).selectOption("en");
              await page.getByRole("link", { name: "Nodes" }).waitFor();
            }
          },
          { viewport: phone.viewport, isMobile: true, hasTouch: true, locale: "en-US", colorScheme: scheme },
        ));
    }
  }

  it("shows a refused sign-in in Italian, then lets the next try through", () =>
    scenario(
      "sign-in errors",
      async (page) => {
        await page.addInitScript(() => localStorage.setItem("regulus.language", "it"));
        // The hub says "too many attempts, wait two minutes" (429).
        await page.route("**/api/auth/login", (route) =>
          route.fulfill({ status: 429, headers: { "Retry-After": "120" }, contentType: "application/json", body: JSON.stringify({ error: "too many failed attempts", code: "too_many_attempts" }) }),
        );
        await page.goto("/");
        await page.getByLabel("Nome utente").fill("admin");
        await page.getByLabel("Password").fill(PASSWORD);
        await page.getByRole("button", { name: "Accedi" }).click();
        await page.getByText("Troppi tentativi non riusciti. Riprova tra 2 minuti.").waitFor();
        await page.unroute("**/api/auth/login");

        // A wrong password through the real hub: a sentence in Italian.
        await page.getByLabel("Password").fill("not the password");
        await page.getByRole("button", { name: "Accedi" }).click();
        await page.getByText("Nome utente o password errati.").waitFor();

        // The hub is busy (503 with Retry-After): the page says so, waits, and
        // asks again by itself; the second answer is the real one.
        let calls = 0;
        await page.route("**/api/auth/login", (route) => {
          calls++;
          if (calls === 1) {
            return route.fulfill({ status: 503, headers: { "Retry-After": "1" }, contentType: "application/json", body: JSON.stringify({ error: "busy", code: "login_busy" }) });
          }
          return route.continue();
        });
        await page.getByLabel("Password").fill(PASSWORD);
        await page.getByRole("button", { name: "Accedi" }).click();
        await page.getByText("L'hub è occupato a verificare le password.").waitFor();
        await page.getByRole("link", { name: /^(Nodes|Nodi)$/ }).waitFor({ timeout: 30000 });
        assert.equal(calls, 2, "the page asked again once");
      },
      { locale: "en-US" },
    ));

  it("asks for the two-factor code at sign-in", () =>
    scenario("two-factor", async (page) => {
      await signIn(page);
      await page.goto("/#/account");
      // Two-factor is a switch in Settings (design V4): the password step appears once it is on.
      await page.getByRole("switch", { name: "Two-factor authentication" }).click();
      await page.getByLabel("Your password", { exact: true }).fill(PASSWORD);
      await page.getByRole("button", { name: "Set up two-factor authentication" }).click();
      secret = (await page.getByLabel("Secret key").textContent()).trim();
      await page.getByLabel("2. Enter the 6-digit code the app shows").fill(totp(secret));
      await page.getByRole("button", { name: "Turn on two-factor authentication" }).click();
      await page.getByText("Recovery codes", { exact: false }).first().waitFor();

      await page.getByRole("button", { name: /^Account: admin/ }).click();
      await page.getByRole("menuitem", { name: "Sign out" }).click();
      // Password alone is not enough; the next step of the clock gives a code
      // that was not used to turn it on.
      await page.getByLabel("Username").fill("admin");
      await page.getByLabel("Password").fill(PASSWORD);
      await page.getByRole("button", { name: "Sign in" }).click();
      await page.getByRole("heading", { name: "Two-factor authentication" }).waitFor();
      await page.getByLabel("Authentication code").fill("000000");
      await page.getByRole("button", { name: "Verify" }).click();
      await page.getByText("The code is not valid").waitFor();
      await page.getByLabel("Authentication code").fill(totp(secret, Date.now() + 30000));
      await page.getByRole("button", { name: "Verify" }).click();
      await page.getByRole("link", { name: "Nodes" }).waitFor();
    }));

  it("raised no Content-Security-Policy violation in any page it visited", () => {
    assert.deepEqual(cspViolations, []);
    assert.ok(BIN);
  });
});
