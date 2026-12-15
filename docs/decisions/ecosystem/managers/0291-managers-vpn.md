# Managers: VPN (#291)

- **Status:** decided
- **Issues:** #291
- **Date:** 2026-11-28 (first in git history)
- **Principles:** SEC-6, SEC-12, SEC-3, ARCH-8
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Managers, #291: VPN: Tailscale first, WireGuard second, one active backend; observe plus join, leave and exit node (level 2); the auth key is entered once, stored encrypted, never returned or audited (SEC-6, SEC-12); an overlay address is only a candidate in the Access address list; nothing depends on it (SEC-3).** See `docs/managers-and-apps.md`.
