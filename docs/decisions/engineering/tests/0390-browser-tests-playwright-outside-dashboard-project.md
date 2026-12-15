# Browser tests: Playwright outside the dashboard project (#390)

- **Status:** decided
- **Issues:** #390
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ENG-4, ENG-7
- **Moved from:** `docs/decisions.md`, "Browser tests: Playwright outside the dashboard project (#390)" (#990)

The dashboard's own tests (vitest, jsdom, a fake `fetch`, fake sockets) do not start the hub, so a broken build, a wrong header or a Content-Security-Policy that blocks the real page is not seen until a person looks. `make browser-test` runs the real hub binary with the dashboard built in, real agents and Chromium, Firefox and WebKit ([Development](../../../development.md#browser-tests-the-dashboard-in-a-real-browser-390)). Choices:

- **Node's test runner and the `playwright` library, not `@playwright/test`.** `@playwright/test` as a dev dependency of the dashboard would add the runner, its lockfile entries and a browser download to every `npm ci` (`make test`, `make lint`, the packaging build). The library alone, installed in the CI job and found through `NODE_PATH`, is what `scripts/browser-load.mjs` (#370) already does. What `@playwright/test` gives that this does without: traces and screenshots on failure are written by `keepFailure` in `scripts/browser-test/harness.mjs`; retries and parallelism are not wanted (the scenarios share one hub and run in order; a flaky one is fixed, not retried: ENG-4).
- **One hub, scenarios in order, each in its own browser context.** The first scenario creates the admin through the page, which is itself something to test; the others need that admin. A scenario that fails does not leave state that changes the next one: contexts do not share storage.
- **Network interception only for what the hub cannot be made to do on demand:** a `429` with `Retry-After` and one `503`. A wrong password and a right one go through the real hub.
- **Not verified when this was decided:** Firefox and WebKit (Playwright can run them, but the CSP and the stream differences are what #281 asks a person to look at, and this adds two downloads to CI; worth adding when a browser-specific bug is found: #393), a screenshot comparison (it would need a reviewed baseline per platform), and the job on a real CI runner: it ran locally against the preinstalled Chromium.
- **Since then.** Firefox and WebKit were added on 2026-12-10 (#393, commit `8b760d0`): `make browser-test` and the CI job "Browser tests" run every scenario once per engine (`BROWSER_ENGINES`), and the job passed on `main` on 2026-12-14. #393 stays open, and a person still looks at the CSP and the stream in Firefox and Safari (#281). The visual comparison of #847 (`make visual-compare`) compares a change with an earlier revision; there is still no reviewed baseline per platform.
