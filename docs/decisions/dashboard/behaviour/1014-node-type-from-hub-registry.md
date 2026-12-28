# Node type read from the hub registry (#1014)

- **Status:** decided
- **Issues:** #1014
- **Date:** 2026-12-28
- **Principles:** NODE-3, NODE-6, UX-2, UX-3, SEC-12
- **Follows:** [0494-dashboard-front-end-batch-twelve-small-issues-one](0494-dashboard-front-end-batch-twelve-small-issues-one.md)

## Decision

Node types are stored in the hub's replicated `cluster_nodes` table (`node_type` column, schema 52) and returned by `GET /api/agents` and `GET /api/agents/{id}` (`node_type`). Hub roles (`hub`, `hub-redundant`) always map to `hub` and `hub-backup` and cannot be overridden. Agent nodes whose `node_type` is unset report no `node_type`, and the dashboard displays **"Not known"** (`nodes.type.unknown`, `UX-2`) instead of keeping a browser-local copy (`NODE-3`).

Administrators with `servers.manage` update an agent's `node_type` via `PUT /api/agents/{id}/node-type` (audited as `agent_node_type`). Any pre-#1014 choice in `localStorage` (`regulus.nodeTypes`) is read-only as a one-time proposal in `EditNode` and cleared once saved.

## Consequences

- Node types survive browser changes and hub failover (`NODE-6`).
- Older agents continue working without protocol changes (`UPD-2`).
- Existing installations receive the `node_type` column via schema migration 52; no host-side unit or file changes are needed (`UPD-1`).
