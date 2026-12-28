# Browser settings move to the hub database (#1054)

- **Status:** decided
- **Issues:** #1054
- **Date:** 2026-12-28
- **Principles:** ARCH-9, ARCH-7, NODE-6, SEC-12, UPD-4

## Decision

The maintainer decided (2026-12-28) that **`ARCH-9` does not change**: every setting edited in the dashboard lives in the hub database, including personal display preferences.

1. **Per-account preferences in the hub database.** Display preferences (`theme`, `language`, `style`, `density`), node telemetry defaults (`level`, `loadAvg`, `essentials`, `essentials.default`), and Lab experimental options are stored per account in the hub database (replicated across hubs per `NODE-6`).
2. **Browser storage as cache only.** `localStorage` may be kept only as a local cache for fast initial rendering before the hub response arrives; the hub database is the single source of truth (`ARCH-7`).
3. **Hub-wide and app settings.** Hub-wide feature switches (`feature.plugins`, `feature.apps`, `feature.automations`) live in the hub `settings` table per [#474](0474-feature-switches-plugins-apps-automations-kept-hub.md), and automated app field descriptions/flags live on the hub per [#818](../../ecosystem/apps/0810-automated-apps-read-hub-installed-as-custom-app.md).
4. **Existing `Contradicts:` lines.** The dashboard, security, and ecosystem decision files that still describe browser-only storage already cite `#1054` and are resolved as the remaining per-account settings move to the hub.
