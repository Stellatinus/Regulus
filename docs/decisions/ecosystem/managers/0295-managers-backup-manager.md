# Managers: backup manager (#295)

- **Status:** decided
- **Issues:** #295
- **Date:** 2026-11-28 (first in git history)
- **Principles:** SEC-6, ARCH-7, ARCH-8
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Managers, #295: Backup manager: restic first, borg later; three backup issues are three things (hub archive #253, per-server restic repositories #295, a backup destination node #166 — a preset over capabilities, #1017) with one scheduler and one destination list; monthly check and sample restore; the repository password is generated, stored encrypted and shown once.** See `docs/managers-and-apps.md`.
