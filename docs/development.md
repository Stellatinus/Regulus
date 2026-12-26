# Development

Requirements: Go 1.26+, Node.js 22+.

```sh
make build            # builds the dashboard, then bin/regulus
./bin/regulus hub     # serves the dashboard on 127.0.0.1:8080
make test             # go vet, go test -race, dashboard typecheck and tests
make test-postgres    # the database tests on PostgreSQL too (needs REGULUS_TEST_DATABASE_URL, see the Makefile)
make lint             # golangci-lint and ESLint
make smoke            # start bin/regulus and check it end to end (after make build)
make e2e              # hub and remote agent binaries end to end over mTLS (a few minutes, downloads releases; no dashboard build needed)
make browser-test     # the dashboard in Chromium, Firefox and WebKit against the real hub and agents (builds first; needs Playwright, see below)
make fuzz             # run each fuzz target for 30s (FUZZTIME=2m for longer)
scripts/test-install.sh   # tests of the install script (also part of make test)
```

For dashboard work, run `npm run dev` in `dashboard/` (proxies `/api` to the hub on `127.0.0.1:8080`).

## How the dashboard is built and compressed (#602)

`make dashboard` runs `npm run build`, which writes into `internal/webui/dist`, and the hub embeds that directory. The build also writes a **brotli (`.br`) and a gzip (`.gz`) copy** of every script, style sheet, page, SVG and JSON file next to it (`dashboard/vite-compress.js`, a Vite plugin with no dependency: Node's `zlib`), only when the copy is smaller. The hub (`internal/hub/static.go`) sends the copy the browser's `Accept-Encoding` allows (brotli first), the original otherwise, with `Vary: Accept-Encoding`; nothing is compressed at run time, which is the point on a small machine. Fonts and images are not touched (they are compressed already). The pages a first visit does not open (Nodes, Settings, Admin, Services, Automations) are loaded on demand (`React.lazy` in `chrome/Page.tsx`), so the first paint carries the shell and the dashboard only. JetBrains Mono is declared in `fonts.css` as `woff2` only (the `.woff` copies are gone), and the two font packages the code never imported are removed from `package.json`.

Measured with `npm run build` (2026-12-01): the first script went from **720 KB** (201 KB gzip) in one file to **567 KB** (166 KB gzip) plus page chunks loaded on demand; with brotli the first script is about **130 KB** on the wire instead of 720 KB; the `.woff` copies were 66 KB. **Not done:** a screenshot comparison of the look (no browser here; nothing visual changed by construction), `make browser-test` was not run, and the size of the Go binary was not measured.

## The dashboard as one HTML file (demo build)

`make dashboard-html` (or `scripts/export-dashboard-html.sh [file]`) writes `dist/regulus-dashboard.html`: the real dashboard, with scripts, styles and fonts inlined, and a **fake hub** in the page (`dashboard/demo/mock.ts`). The mock replaces `fetch` for `/api/*` and `WebSocket` for `/api/stream`, so the file opens from disk with no server: five invented servers (one stale), live-looking metrics every second, users, roles, updates and settings. It exists to hand the interface alone to a designer or an AI tool, without the rest of the repository.

- It is built by `dashboard/vite.demo.config.ts` from `dashboard/demo.html`; `dashboard/vite-inline.js` does the inlining. It never touches `internal/webui/dist` and is not served by the hub.
- The mock answers only what the pages read. An endpoint it does not know gives a 404 and a `[demo]` line in the console: add its fake data to `route()` in `mock.ts` when a new page needs it. Writes are accepted and forgotten, the terminal is not a real shell, and plugins and the store are empty.
- Nothing in the file is real: the data is invented and no request leaves the page.

## Fuzz tests

The /proc parsers of the agent and the network rates of the hub have fuzz targets (`func Fuzz…` in `internal/agent/collector_fuzz_test.go` and `internal/hub/rate_fuzz_test.go`). `go test` runs their seed inputs every time; `make fuzz` and the nightly **Fuzz** workflow look for new inputs. When a fuzzer fails it saves the input under `testdata/fuzz/<Target>` of the package: fix the code and commit that file (or turn it into a named test) with the fix.

## End-to-end test (hub and remote agent)

`make e2e` (the **End-to-end** job of CI, on every pull request) runs `internal/e2e`: it builds `regulus` with the race detector, starts the hub as its own process on random ports with a temporary data directory and the remote-agent listener on, and runs `regulus agent` processes against it. A plain `go test ./...` skips it (it needs `REGULUS_E2E=1`); `REGULUS_E2E_BIN=path` uses a binary you built. It covers, in order:

1. **Pinning at enrollment:** a wrong CA fingerprint fails, saves nothing, and the token never reaches the hub (it still works afterwards).
2. **Enrollment over the network** with a token from `POST /api/enrollment-tokens`; the agent connects over mTLS, shows as `connected` in `GET /api/agents` and its metrics appear in `GET /api/agents/{id}/metrics`. The token is single use.
3. **Protocol version:** a Hello with a newer, and with an older, protocol than the hub speaks (sent by the test with the agent's real certificate) gets `Reject` with `REASON_UNSUPPORTED_PROTOCOL_VERSION`.
4. **Client certificates:** one for the same agent id signed by another CA, and an expired one signed by the hub's own CA, are refused.
5. **Hub restart:** the running agent reconnects by itself and reports again.
6. **Pinning on every connection:** the agent's credentials pointed at another hub (another CA) do not connect.
7. **Cloned identity:** a copy of the agent's data directory takes the connection over; the original logs that the identity is in use and backs off (at most 3 connections in about 5 seconds).
8. **Revocation:** `DELETE /api/agents/{id}` closes the live stream and the agent exits with status 3; after a hub restart the revoked agent is refused at once and listed as `revoked`.

A second test, `TestAgentOfAnOlderRelease` (#341), downloads the agent of the highest published version (any channel) from the project's releases, verifies it the way a hub verifies a release (the Sigstore signature of `checksums.txt` for that tag, then the archive against it; a download that does not verify fails the test and is never run), and connects it to a hub built from this source with a release version made up for the purpose:

9. **One minor ahead of the old agent:** the agent connects as a normal agent, its metrics appear, and the API says its release is `behind`.
10. **Two minors ahead:** the real old binary is admitted to an update-only session (#212): the API says `too_old` and `update_only`, and no metrics are kept.

It skips, saying why, when there is no release to download (no network, GitHub's rate limit, a repository without releases); CI passes `GITHUB_TOKEN` to avoid the limit and accepts this one skip as a warning. `REGULUS_E2E_OLD_BIN` and `REGULUS_E2E_OLD_VERSION` (for example `0.2.0-alpha.1`) run it with a binary you have, offline.

A third test, `TestPreviousReleaseServesOnTheCurrentSchema` (#383), runs the **program** of that same release on a database that this source migrated, the way a rollback does (the migration tests in `internal/storage` run only the old release's migrations):

11. **The old release starts** on an empty database, then **this source** starts on it, migrates it and creates the first account, then the old release starts **again** on the migrated database. If every migration since is expand-only for it (`reader_min` not above the old release's schema version) it must serve: `/healthz` answers and the account signs in. If one is strict, the old release must refuse with "created by a newer version", and the test logs which migrations are strict (a rollback past them needs the backup). It runs on SQLite, and on PostgreSQL when `REGULUS_TEST_DATABASE_URL` is set (CI sets it with a PostgreSQL 16 service; each run uses a schema of its own). It skips with the same reasons and the same override as the one above, and the PostgreSQL part skips when the variable is not set. Both outcomes were run by hand against real binaries built from older commits; the PostgreSQL part has not run on a real machine (#239).

A fourth test, `TestUpdateOfAnOlderAgentOverMTLS` (#341, #384), **installs** an update over the stream. A hub built from this source with the highest published version connects to the real agent of an older release, in two cases: the previous release (a normal session) and the newest release two minors behind or more (an update-only session, #212). A rollout makes the hub download the newer release and check its Sigstore signature; the old agent fetches it over mTLS, verifies it and leaves its request for the helper. The test then runs that old binary's own `update-apply --agent` as root, as `regulus-update.service` does: it verifies the release again, replaces the executable (a copy in a temporary directory), restarts the agent and waits for it to stay connected. The new agent reconnects as a normal agent, reports metrics, and the rollout ends `done`.

The binaries are the published ones, with no test seam: the only stand-in is a `systemctl` script first on `PATH`, for a unit that does not exist, which hands the restart to the test (`internal/e2e/update_helper_test.go`). The helper needs root: the test is run as root, or with `sudo -n` (the CI runners). Without either it skips after the hand-over, saying why, and fails instead when `CI` is set. It also skips with fewer than two releases, or with no release two minors behind (that case only). `update-apply --recover`, which the unit runs next and which brings the machine up to date (`host-sync`), is **not** run, and neither is systemd itself.

Every process log is printed when the test fails, and a `DATA RACE` in any of them fails it. Breaking the pinning (`verifyPinned` accepting anything), the revocation of the live stream (`agentServer.disconnect`) or the revocation check at connection (`requireAgent` without `fleet.Authorize`) makes it fail; this was checked by hand when the test was written.

**Not covered:** the systemd units around the update (`regulus-update.path`, the `--recover` step after the helper) and a rollback of a failed update with real releases, a hub CA that has expired, PostgreSQL as the hub database (except the schema test above), and anything that needs systemd (the restart policy on status 3 is only asserted as the exit status). Nothing here replaces a run on a real machine (#81).

## Browser tests (the dashboard in a real browser, #390)

`make browser-test` (the **Browser tests** job of CI, on every pull request) builds the binary with the dashboard in it and runs `scripts/browser-test/dashboard.test.mjs` with Node's test runner and Playwright, once in each of **Chromium, Firefox and WebKit** (#393). Each engine runs in its own process, one after the other; `BROWSER_ENGINES="chromium"` (a make variable, or the environment variable of the same name) runs one engine only. The hub is the real binary on loopback with a temporary data directory, and the agents are real `regulus agent` processes enrolled through the API, as in `internal/e2e`. The scenarios share one hub and run in order; each has a browser context of its own with a Playwright trace:

1. **First admin:** the setup page refuses a wrong setup token with a sentence, then creates the admin with the right one.
2. **Live stream:** the Servers page is open on the live stream (**Live** in the top bar) before any server exists; an agent that is started and enrolled afterwards appears and turns `online` without a reload.
3. **Language:** the language select switches to Italian (navigation and `<html lang>`) and back.
4. **Themes:** Light and Dark set `data-theme` on `<html>` and give a light and a dark page background.
5. **Phone:** at 390 by 844 with touch, no page scrolls sideways (Dashboard, Servers, a server, Plugins, Users, Updates, Account).
6. **Refused sign-ins:** with the page in Italian, a `429` shows "Troppi tentativi non riusciti. Riprova tra 2 minuti.", a wrong password through the real hub shows "Nome utente o password errati.", and a `503` with `Retry-After` shows the busy note, waits, asks once more by itself and signs in. (The `429` and the first `503` are made by the test's network interception, not by the hub: the hub's own limits are tested in Go.)
7. **Two-factor:** turn it on in Account with a code computed in the test (RFC 6238), sign out, and see that sign-in needs the code: a wrong one is refused and the right one signs in.
8. **No Content-Security-Policy violation** in the console of any page the scenarios visited.

A failed scenario leaves `browser-test-artifacts/<engine>-<scenario>.png` (full-page screenshot), `.trace.zip` (open it with `npx playwright show-trace`) and `.txt` (the error and the page's console); the engine is in the name so three runs cannot overwrite each other. CI uploads that directory as an artifact only when the job fails. A passing scenario leaves nothing.

**Playwright is not a dependency of the dashboard.** The test uses the `playwright` package that is installed on its own (`npm install --global playwright@1.63.0 && playwright install --with-deps chromium firefox webkit`, as the CI job does; the cloud session of the agents has them), found through `NODE_PATH` as `scripts/browser-load.mjs` does, so `package.json` and its lockfile carry no browser downloader and `make test` is as light as before. The cost is a second place that names the version (the Makefile comment and `ci.yml`). `REGULUS_BROWSER_ENGINE` selects `chromium`, `firefox` or `webkit`, `REGULUS_BROWSER` points at another Chromium, and `REGULUS_BIN` at another binary.

**The phone scenarios (#637).** Eight scenarios run the dashboard at **360x640** and at **780x360** (a phone on its side), in **English and Italian** and in the **dark and the light theme**, against the real hub: no horizontal scroll on Nodes, Admin and Settings; the top bar (`.top-header`) spans the window; a row of the compact list is at most a few lines high (not a stacked block); the node window fits the viewport with its header and its close button in view and its body scrolling (`overflow-y`); the window blurs the page behind it (`backdrop-filter` computed on `.node-backdrop`) and the page is `inert` while it is open and gives it back when it closes. Firefox does not support Playwright's `isMobile`; its phone contexts keep the viewport and touch, which is what these checks need (#393). They found two defects that no jsdom test could see, both fixed with them: between 681 and 960 px (a phone on its side) the compact list stacked each row into a block of about 200 px, and **the production build lost the unprefixed `backdrop-filter`** (a hand-written `-webkit-backdrop-filter` beside it made the CSS minifier keep only the prefixed one, which Chrome does not read), so no window blurred the page in a built dashboard; the stylesheets now write `backdrop-filter` only and a unit test keeps it so.

**What stays manual** (the `[Test]` issues name only these now): a real Safari on macOS or iOS, where the CSP and the live stream are checked (#281); a real phone, with its keyboard, touch and the browser's own chrome (#309); a real reverse proxy and a real network, including the limits behind `trusted_proxies` (#281, #248); a screen reader (#309); the Italian wording, which only a person who reads Italian can judge (#274); plain HTTP on a LAN address (#309); charts over an hour of real data, and the long-`data_dir` note (#353); the hub busy under real load (#329). The scenarios above do not look at layout beyond horizontal scroll, and do not compare screenshots.

## Design audit screenshots (#901)

`scripts/design-audit/capture.mjs` photographs each screen of the dashboard next to design V4 (`docs/design-system/regulus-console-v4.html`) at 1440 px and 390 px, dark theme (V4 draws no light theme), and writes one image per screen and width to `docs/design-audit/`: the file at the left, the dashboard at the right, and a `report.json` with the screens it could not reach. The dashboard is the one-file build with a **fake hub** inside (`scripts/export-dashboard-html.sh`), run in Italian because the file is in Italian: the numbers differ from the file's by design, so only the layout is compared, and a **real hub is not involved**. Needs the same Playwright as `browser-test`.

```bash
scripts/export-dashboard-html.sh dist/regulus-dashboard.html
NODE_PATH="$(npm root -g)" node scripts/design-audit/capture.mjs --dashboard dist/regulus-dashboard.html
```

Add `--only nodes-cards,admin-accounts` for some screens. A new screen is a line in `SCREENS` of the script. The table is [design-audit.md](design-audit.md).

## Visual comparison (before and after, #847)

`make visual-compare REV=<git revision>` (or `node scripts/browser-test/compare.mjs --rev <rev>`, which is what an agent calls) shows what a change did to the look of the dashboard. It was done by hand for #838 and #846 and found three differences (a title size, a text size, a card spacing) that 856 unit tests did not. A pull request that changes the dashboard attaches the report (CONTRIBUTING.md). It is **not a CI job**: it needs two builds and a full run takes about ten minutes. Same prerequisites as the browser tests (Playwright with a Chromium, found through `NODE_PATH`), plus `npm ci` in `scripts/browser-test/` (the make target does it; `pngjs` is the only dependency there, and the script compares images in Node, not with Pillow).

**What it does.** It builds the dashboard and the binary of `<rev>` in a temporary `git worktree` (BEFORE) and of the working tree (AFTER); `internal/webui/dist/assets` is emptied before each build because `vite` does not empty it. For each binary it starts a real hub and **one** real agent (`harness.mjs`; with two the cards swap places between runs), creates the admin through the setup page, and takes a full-page screenshot of every page in `PAGES` (see `--list`: Dashboard, Nodes, the node window with General, SSH terminal and File editor, Services, Store, Automations, Admin with Accounts, Roles and Activity, the setup and sign-in pages (signed out), Updates, Account, the two-factor set-up form, the 11 Settings categories, the Filter and Add panels and the account menu; the disks page, empty and with a disk, the automated app builder, and the dialogs for a disk, a custom app, adding a user, a user's profile, adding a role, editing the node and adding an ntfy channel) at 1440 x 900 and 390 x 844 (touch), dark and light: 164 screenshots. A page with a `mock` gets made-up answers to some API reads (a disk, a ready app helper), because a fresh hub cannot show them; both builds get the same ones. The context has `bypassCSP`, `reducedMotion: "reduce"`, a fixed clock (`context.clock.setFixedTime`), `localStorage` set before load (theme; the features Automations, Apps and Plugins on) and an injected style that stops animations and the caret. The page waits for the layout to stop moving (the widget grid places its cells after the first paint) before the screenshot.

**Live parts are hidden**, in both builds, so that the same revision on both sides reports 0 differences: charts, the telemetry cards and the pulsing dot by selector (`LIVE`), and any element whose text looks live (percentages, rates, `5s ago`, uptime, load average, ids, ports, dates) by pattern (`LIVE_TEXT`). Their text becomes `0` and the box stays, so a longer value does not widen a column. Both lists are at the top of `compare.mjs`: when a clean run shows a difference that live data causes, add a selector or a pattern there rather than raising the tolerance. What they hide is not compared: a change of look inside a hidden value is not seen.

**Reading the result.** Each pair is compared pixel by pixel: a pixel differs when the summed channel difference is above 24. `report.md` lists the pairs that differ (and `report.json` all of them); `diff/<name>.png` is the AFTER page faded, with the differing pixels in red; `before/` and `after/` hold the screenshots, `capture.log` what each step did. Look at them in this order:

- **size differs**: the page is taller or wider; a real layout change, look first.
- **a large share of pixels**: something moved, and everything below it moved too; find the first red line from the top.
- **a small area**: usually a live part the lists do not know yet; if the red is on content that does not change, it is a real difference (1 to 2 px from using one component instead of several near copies is accepted, anything larger is fixed or explained in the pull request).
- **a step that did not complete** (listed in the report): a screen that no longer opens the same way. The Filter panel on a phone is one: its step fails on both sides, so it never differs.

Flags: `--rev <rev>` (required: the BEFORE; the AFTER is always the working tree), `--out <dir>` (default `visual-compare-artifacts/`, ignored by git), `--only <regex>` (pages by id, e.g. `--only "nodes|settings"`), `--viewports desktop,mobile`, `--themes dark,light`, `--threshold <n>` (default 24), `--tolerance <pct>` (share of pixels allowed to differ per screenshot, default 0.002, a few stray pixels), `--before-bin` and `--after-bin` (use a binary already built, to skip a build), `--keep` (keep the temporary worktree), `--list`. The exit status is 0 when every screenshot is within the tolerance, 1 when not, 2 on an error. With make, `ARGS` passes flags on, but make eats a `$`: for a regex ending in `$` call the script directly (`make visual-compare REV=main ARGS="--themes dark"`).

**Checked (2026-12-09, in a cloud session):** with the same revision before and after, 0 of 108 screenshots differ; with a margin changed on purpose in a dashboard CSS rule, the Dashboard page is reported as `size differs` in all four variants and the other page is identical. It has run on Linux only.

**Not covered:** a hub with several agents, Italian, the Store with a real catalogue, dialogs and menus not listed above (most confirmations, the Customize dialog), runs in progress (their progress bars), the terminal in use, a hub with HTTPS, and anything inside the hidden live parts. A page the script cannot open (a route that changes) shows as a difference, so a restructuring that renames a screen needs the page list updated in the same pull request.

## Load test (hub under 200 agents and 20 dashboards)

`internal/hub/load_test.go` (`TestHubUnderLoad`, #234) is skipped unless `REGULUS_LOAD=1`:

```sh
REGULUS_LOAD=1 go test -run TestHubUnderLoad -v -count=1 ./internal/hub/
# knobs: REGULUS_LOAD_AGENTS=200 REGULUS_LOAD_DASHBOARDS=20 REGULUS_LOAD_INTERVAL=1s REGULUS_LOAD_SECONDS=20
```

It starts a hub (SQLite, built-in agent off, the real 10 s agent intervals), connects N simulated agents that send a heartbeat and a metrics report (2 disks, 1 interface) each interval, and runs M dashboards that poll `GET /api/agents` and one agent's metrics once a second. It prints the hub's CPU time, the metrics history the hub holds, goroutines and p50, p95 and maximum latency of the two calls, and fails if a call is not answered with 200 or an agent is dropped.

**One run** (a 4-vCPU Intel Xeon @ 2.10 GHz virtual machine with 16 GB, Go 1.27, 22 November 2026), 200 agents and 20 dashboards:

| Reports per agent | Hub CPU (of one CPU) | `GET /api/agents` p50 / p95 / max | `GET …/metrics` p50 / p95 / max | Metrics history |
|---|---|---|---|---|
| every 10 s (the real default, 20 reports/s) for 60 s | 1.4% | 2.3 / 5.8 / 69 ms | 0.19 / 0.64 / 30 ms | 4.2 KiB per agent after 60 s |
| every 1 s (ten times the real load, 200 reports/s) for 30 s | 4.4% | 2.4 / 5.1 / 7.3 ms | 0.22 / 0.55 / 2.1 ms | 4.2 KiB per agent after 30 s |

The CPU figure includes the simulated agents and dashboards, so the hub's own share is lower. Nothing was dropped and every call answered 200. "Tested with" in the documents means this run only. The load run over real TLS connections and WebSockets was moved to #370 (below; #234 was closed in favour of #370).

## Load test over real connections (#370)

`internal/e2e/load_test.go` (`TestHubUnderRealLoad`) measures what the in-process run above cannot. It runs the real `regulus` binary as the hub in a process of its own (so the CPU and memory are the hub's own), connects N simulated agents over **real mTLS** on a loopback listener (one enrollment and one certificate each), gives each of M users a **real WebSocket** to `/api/stream` and one **database write** a second (a layout save, alternating with `GET /api/agents`), and prints the hub's CPU and memory from `/proc`, the WebSocket events per second and how long a metrics event takes to reach a dashboard after its report, and the latency of the calls.

For what **one more node** costs the hub (memory, CPU, disk, with real agent processes), use `scripts/measure-footprint.sh`; the method and the results are in [Footprint of a node on the hub](footprint.md).

```sh
REGULUS_LOAD=1 go test -run TestHubUnderRealLoad -v -count=1 -timeout 20m ./internal/e2e/
# knobs: REGULUS_LOAD_AGENTS=200 REGULUS_LOAD_DASHBOARDS=20 REGULUS_LOAD_INTERVAL=10s REGULUS_LOAD_SECONDS=60
# PostgreSQL: REGULUS_LOAD_DATABASE_URL='postgres://user:pass@host:5432/emptydb?sslmode=disable'
# REGULUS_E2E_BIN=bin/regulus uses a binary you built (otherwise one is built without -race)
```

**One run** (a 4-vCPU virtual machine with 16 GB, Go 1.27, PostgreSQL 16 on the same machine over loopback, 22 November 2026; the simulated agents and dashboards share the machine with the hub), 200 agents and 20 dashboards:

| | SQLite, a report every 10 s (real default) | SQLite, every 1 s (10× real) | PostgreSQL, every 10 s |
|---|---|---|---|
| Hub CPU (its own process) | 5.1% of one CPU | 18.2% | 5.0% |
| Hub memory (RSS), with 200 agents connected | 60 MiB (77 at the end, highest 92) | 63 MiB (88 at the end, highest 92) | 57 MiB (76 at the end, highest 91) |
| WebSocket events to 20 dashboards | 800/s | 8,003/s (87 MiB in 30 s) | 801/s |
| Report to dashboard (p50 / p95 / max) | 0.7 / 1.4 / 12.8 ms | 0.6 / 1.0 / 23.3 ms | 0.8 / 1.1 / 10.7 ms |
| `PUT /api/layout` (p50 / p95 / max) | 6.8 / 14.1 / 29.9 ms | 5.9 / 30.5 / 36.0 ms | 8.9 / 18.6 / 31.7 ms |
| `GET /api/agents` (p50 / p95 / max) | 7.9 / 15.7 / 21.1 ms | 11.9 / 23.6 / 45.2 ms | 15.0 / 28.8 / 64.2 ms |

Nothing was dropped: every call answered and no WebSocket closed. The 200 agents enrolled and connected in 2 s. The hub's memory figure has no per-connection value: the hub's start-up peaks near 90 MiB and the runtime returns it over minutes, so two readings do not differ by what a connection costs; the claim that holds is that the hub stayed under 92 MiB with 200 connected agents and 20 dashboards. A write path under a handful of users is not a contention test: 20 users write one small row each per second.

**The dashboard in a browser**, 50 agents connected: `scripts/browser-load.mjs` (needs Playwright and a binary built with the dashboard, see the comment at its top) drives Chromium and reads its own metrics. Run for 30 s, a report every 10 s: the Servers page showed all 50 servers 1.0 s after sign-in; the JavaScript heap was 3.9 MiB at the start and 4.1 MiB after 30 s with a forced garbage collection, the DOM stayed at 1,214 nodes, the page spent 3.9 ms of every second on tasks (1.1 ms running scripts), there was no task longer than 50 ms, and a heap snapshot is 11 MiB. This is **not** the React Profiler: it says what the tab costs, not which component does, and a report every 10 s gives the page little to redraw; a run at 1 s is still to do.

**Still not measured**: several machines and a real network between agents and hub (all of this is loopback, so network latency and the cost of many real TLS handshakes at once are not in it), the write paths under many users writing to the same rows or under load from the agents' own writes (agent presence), PostgreSQL on another host, and the browser with the React Profiler or on a slow device. The limits written in the documents ("tested with") mean these runs only. Findings become `[Audit]` issues: none from this run.

## Real-machine tests (scripts/realtest, #440)

A `[Test]` issue asks a person on a real machine for outputs that are easy to lose or mistype. `scripts/realtest/collect.sh` gathers them in one run. Fetch it from `main` or from a tag, read it, and run it as root:

```sh
curl -fsSL https://raw.githubusercontent.com/Stellatinus/Regulus/main/scripts/realtest/collect.sh | sudo sh
```

It is **read-only**: it runs no command that changes the system. It prints a short summary that fits in a screenshot (host, distribution, architecture, Regulus version, the state of the Regulus units, the number of TCP listeners, the path of the report) and writes the full report to `/tmp/regulus-realtest-<host>-<time>.txt`; attach that file to the `[Test]` issue, or read it out. The report has `lsb_release -a`, `uname -a` and `uname -m`, `regulus version`, `systemctl status` and `is-active`/`is-enabled`/`is-failed` of the Regulus units, `systemctl --failed`, `ss -ltnp`, `ls -la /etc/regulus`, the last 80 lines of `journalctl -u regulus -u regulus-agent` and the configuration files with secret values removed. Environment files show their variable names only; YAML keys that name a password, token or key are replaced with `<redacted>`; the journal is scrubbed the same way. It never reads `secret.key` or the contents of a configuration file outside that list.

`sh scripts/test-realtest.sh` (also in `make test`) runs it with stub commands and a temporary `/etc/regulus` that contains a fake password and tokens, and fails if one of them reaches the report or the summary. It checks that no command that changes the system is called.

The collector does not replace the checks a `[Test]` issue describes: it only gathers what they ask a person to report. A test that changes something (stop the agent, turn on HTTPS with a self-signed certificate) needs its own script, which says what it changes, asks first and undoes it; none exists yet.

## How CI is organised, and why (#488)

`.github/workflows/ci.yml` runs on every pull request, on every push to `main` and by hand. Measured on the runs of 2026-11-25: 4m50 to 6m53 per run, and 25 minutes of runner time over 15 jobs, even for a pull request that only changed a document.

- **A documents-only pull request skips what a document cannot break.** The `changes` job (`scripts/ci-changes.sh`, tested by `scripts/test-ci-changes.sh`) compares the pull request's merge commit with its base. Only `docs/`, any `*.md`, `LICENSE` and the issue templates count as documents; anything else, a push to `main` and a manual run run everything, and anything the script cannot decide counts as "not documents only". The one test that reads documents (`TestNoStaleRepositoryName`, a stale repository name in any text file) still runs, in the `docs` job. Workflows, scripts, `go.mod` and packaging are code for this purpose.
- **A dashboard-only pull request skips the whole backend.** The same script also says when every changed path is a document or under `dashboard/` (source, `package.json`, lockfile; a Dependabot bump of a front-end dependency is one). Nothing in the Go code reads `dashboard/`, and the Go jobs already run with an empty `internal/webui/dist`, so a front-end change cannot alter mTLS, the database, the protocol, the packages or the release configuration. For such a change the Go lint, the Go tests (race, one connection, PostgreSQL 14 and 16, PostgreSQL with TLS), the end-to-end test over mTLS, the package lifecycle, `goreleaser check`, the scripts tests and protobuf are skipped. These still run: the dashboard job, the browser tests, the build and the reproducible build (they build the dashboard into the binary), and the `docs` job. `internal/webui/`, `scripts/browser-test/`, workflows and everything else outside `dashboard/` and the documents count as backend and run everything. The split is by what a change *can* reach, not by Go package: one job runs many packages, so "only the packages that changed" would mean a map of imports to keep true by hand.
- **Matrix jobs are never skipped at job level.** The PostgreSQL and package jobs skip their *steps* instead. GitHub reports a matrix job that is skipped before it is expanded under its unexpanded name (`Package lifecycle (${{ matrix.image }})`), so a required check on the real name would wait for ever.
- **The Go job is split** into `go-lint`, `go-test` and `go-one-connection`, which run side by side (the last used to be the final step of the one job, 1m16 of its 4m52). A job named **`Go (lint, vet, test)`** remains and passes when those jobs passed or were skipped, so a required check on that name keeps working. **`All checks`** fails if any job failed or was cancelled and passes when jobs were skipped on purpose: it is the one check the maintainer can require instead of a list (a repository setting, not a file).
- **A run on `main` is never cancelled.** The release workflow requires CI to have passed on the tagged commit (#207); a cancelled run is not a pass. Superseded pull request runs are still cancelled.
- **Every job has `timeout-minutes`**, so a hung test does not hold a runner for the default six hours.
- **Not done, on purpose:** skipping jobs by Go package (a change in one package can break any that imports it, and a map of imports would go stale). **Done in #489: the slowest tests were shortened.** `maxMoves`, `historyBatch` and `maxUnauthenticatedAuditRows` are variables that a test lowers, so `TestOnlyTheMostRecentMovesAreKept`, `TestHistoryPrunesInBatches` and `TestFloodOfUnauthenticatedFailuresKeepsThePrivilegedHistory` check the same eviction without writing 5,000 to 20,000 rows one at a time. Measured with `-race` here (2 CPUs): 2.1 s, 1.8 s and 2.4 s, against 34.7 s, 7.8 s and 22.6 s in the issue (4 CPUs). `TestAgentNoticesADeadHubQuickly` stays at about 11 s: a gRPC client does not ping more often than every 10 s (`keepalive.ClientParameters.Time`), so the test is already at that floor and a shorter wait would change what it proves. **First run of the new layout** (pull request #490, run 45732074511, all 21 checks green): 4m14 from start to end, against 4m50 to 6m53 before. The slowest jobs were the reproducible build (3m59), the Go tests (3m46), PostgreSQL 14 (3m38), PostgreSQL 16 (3m11) and the one-connection hub tests (3m02: as a job of their own they compile the race build again, which the old single job shared). So the gain for a code change is modest, 35 s to 2.5 min, and the critical path is now the reproducible build and the Go tests, not the Go job; the plan's estimate of about 3m30 was too optimistic. A documents-only pull request had not run yet when this was written.
