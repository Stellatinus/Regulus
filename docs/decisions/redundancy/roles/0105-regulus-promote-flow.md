# Promotion flow and `regulus promote` (#105)

- **Status:** decided (maintainer approved 2026-12-27 on #105)
- **Issues:** #105, #102
- **Date:** 2026-12-27
- **Principles:** UX-2, SEC-1, SEC-2, SEC-4, SEC-5, SEC-6, NODE-2, NODE-3, NODE-6, ENG-3

## Context

Turning an enrolled agent into a redundant hub (`T3`) or a new active hub (`T4`), and demoting a hub back to an agent (`T6`, `T8`), uses the `regulus promote` flow (#105, #102).

## Decisions (maintainer, 2026-12-27 on #105)

1. **`accept_promotion_autonomously` is local-console-only (`SEC-2`):** off by default, changeable only on the node itself (`agent.yaml` / node TUI), never remotely from the hub. The hub learns it as a reported fact in `Heartbeat` (`NODE-3`).
2. **Step-up re-authentication is mandatory from the first release (`SEC-4`):** both promotion approval and demotion require `hub.promote`, step-up, and typed node-name confirmation (`UX-7`).
3. **One pending promotion request per group (`ENG-6`):** at most one request is active at a time (`promotion_requests` table, `id = 1`), with a 192-bit single-use token (stored as SHA-256 hash, max 6h TTL, constant-time comparison, rate-limited).

## Implementation

- Pending promotion requests are persisted in the replicated `promotion_requests` table (`NODE-6`).
- `PromoteManager` is wired to `clusterRegistry` (`LookupNode`, `CountHubs`, `ApplyRole`), updating `cluster_nodes` and bumping `cluster_state.term` on active-hub transitions (`NODE-2`, `NODE-3`).
- `regulus promote` CLI (`request`, `status`, `cancel`, `approve`, `demote`) and `PromoteBanner` dashboard component are wired.
- Real-machine end-to-end promotion between separate nodes requires a `[Test]` run (`ENG-1`).
