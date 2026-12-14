# Firewall node: a later node type on nftables, read an existing firewall now (#284)

- **Status:** decided
- **Issues:** #284
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #996
- **Moved from:** `docs/decisions.md`, "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Firewall node: a later node type on nftables, read an existing firewall now (#284).** Option A (a node type) is chosen for later and option D (only read an existing firewall) for now; a plugin and a function of the access gateway are rejected. Regulus owns an `inet regulus` nftables table rendered from a rule model driven by the node permissions of #170, validated with `nft -c`, applied atomically, reviewed as a diff, with an automatic revert run by the firewall node itself. It does not change other nodes' routes in the first version; it reports which nodes bypass it. The last ruleset keeps enforcing without the hub; a down firewall node fails closed per rule set unless marked open. A single firewall node is a single point of failure and the page says so. See `docs/node-types.md`.
