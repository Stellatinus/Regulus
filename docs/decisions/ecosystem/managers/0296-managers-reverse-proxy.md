# Managers: reverse proxy (#296)

- **Status:** decided
- **Issues:** #296
- **Date:** 2026-11-28 (first in git history)
- **Principles:** SEC-7, ARCH-9, ECO-5, SEC-6
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Managers, #296: Reverse proxy: Caddy first, Traefik and nginx later, one per server; private keys stay with the proxy and are never read by Regulus; exposure defaults to lan and public needs a typed host; the manager never edits the hub's settings; generated configuration goes in files Regulus owns.** See `docs/managers-and-apps.md`.
