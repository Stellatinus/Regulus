# Managers: UPS (#297)

- **Status:** decided
- **Issues:** #297
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ARCH-8, ECO-5, NODE-8
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Managers, #297: UPS: NUT read through upsc; Regulus never replaces upsmon, whose local shutdown stays the authority; it adds an early on-battery alert through the out-of-band channel and an optional shutdown order across servers (storage last) and a wake order; a hub on the UPS stops orchestrating at low battery.** See `docs/managers-and-apps.md`.
