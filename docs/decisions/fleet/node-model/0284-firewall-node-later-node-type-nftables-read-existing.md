# Firewall node: a later capability and preset on nftables, read an existing firewall now (#284)

- **Status:** decided
- **Issues:** #284
- **Date:** 2026-11-28 (first in git history)
- **Principles:** NODE-1, NODE-3, NODE-4, ECO-6, ARCH-3, ARCH-8, ENG-5, UX-2, UPD-1, UPD-2
- **Reworked:** 2026-12-15 (#1017): the firewall is a capability with its own manager and "Firewall node" is a preset over it, never a node type or a role (NODE-1, NODE-3, ECO-6)
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Firewall node: a later capability and preset on nftables, read an existing firewall now (#284).** Option A is chosen for later, **as a capability `firewall` with its own manager and a "Firewall node" preset over it in the hub registry; never a role and never a node type of its own (NODE-1, NODE-3, ECO-6)**, and option D (only read an existing firewall) for now; a plugin and a function of the access gateway are rejected. Regulus owns an `inet regulus` nftables table rendered from a rule model driven by the node permissions of #170, validated with `nft -c`, applied atomically, reviewed as a diff, with an automatic revert run by the firewall node itself. It does not change other nodes' routes in the first version; it reports which nodes bypass it. The last ruleset keeps enforcing without the hub; a down firewall node fails closed per rule set unless marked open. A single firewall node is a single point of failure and the page says so. See `docs/node-types.md`.
