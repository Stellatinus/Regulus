# Managers: scheduled jobs (#299)

- **Status:** decided
- **Issues:** #299
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ECO-5, ARCH-8, ARCH-4
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Managers, #299: Scheduled jobs: systemd timers (observe, and create only Regulus-owned units), cron read-only; one list of everything scheduled, with the other managers' schedules shown in it (server timers run on the server, wake and update windows on the hub); jobs run manager operations only, no custom commands in the first version.** See `docs/managers-and-apps.md`.
