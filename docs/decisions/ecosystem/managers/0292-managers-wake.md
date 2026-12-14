# Managers: wake (#292)

- **Status:** decided
- **Issues:** #292
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #1001
- **Moved from:** `docs/decisions.md`, "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Managers, #292: Wake: no backend; the hub asks a connected agent on the same IPv4 subnet to send the magic packet; a new state asleep (an intentional suspend, not an alarm); no sender on the LAN means no wake button; suspend and shutdown refuse to remove the only sender; on-demand wake later.** See `docs/managers-and-apps.md`.
