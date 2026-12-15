# Remote agents from the dashboard

- **Status:** partly superseded
- **Superseded by:** [Remote agents turned on from the dashboard can be turned off (#459)](0459-remote-agents-turned-from-dashboard-can-be-turned.md), for the last sentence: turning them off is offered since #459.
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ARCH-9, SEC-1, SEC-4
- **Moved from:** `docs/decisions.md`, "Remote agents from the dashboard" (#990)

Remote agents can be turned on from the dashboard (#90), so that enrolling a second server needs no terminal on the hub. The choice is kept in the database and `agent_listen` in the configuration always wins (applies ARCH-9): when it is set the dashboard shows it and cannot change it. Turning the listener on needs `servers.manage`, the same permission as making enrollment tokens, since one is useless without the other; it is audited. Turning it off from the dashboard is not offered yet (done since in #459).
