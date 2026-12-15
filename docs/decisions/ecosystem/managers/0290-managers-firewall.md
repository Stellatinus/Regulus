# Managers: firewall (#290)

- **Status:** decided
- **Issues:** #290
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ARCH-8, ECO-3, ECO-6, UX-7
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Managers, #290: Firewall: the front-end of the distribution (ufw or firewalld), nftables only when neither; iptables not supported; observe first (rules and listening ports side by side), then level 2 operations with an automatic revert by the agent; container-published rules shown apart; an app's ports open only on approval.** See `docs/managers-and-apps.md`.
