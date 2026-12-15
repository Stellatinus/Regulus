# Link quality probe between node and hub (#478)

- **Status:** decided
- **Issues:** #478
- **Date:** 2026-12-15 (approved by the maintainer 2026-12-14)
- **Principles:** ARCH-5, ARCH-6, ARCH-9, SEC-1, SEC-10, SEC-12, NODE-6, UX-1, UX-2, UX-3, UX-4, UX-6, UPD-2, UPD-4, UPD-6, ENG-3, ENG-5
- **Answers:** the design asked by #478; implements the measurement side and leaves node ↔ node to direct links (#1161). The full design is [link-quality.md](../../../link-quality.md).

The maintainer approved on 2026-12-14 (comment on #478):

1. Phase 1 measures **node ↔ hub only**; node ↔ node waits for the direct-links design.
2. The probe runs **on demand** from the node window and **scheduled** at a low frequency, as a **lightweight burst** over the connection the agent already has, with a rate cap.
3. A "dummy app" or synthetic benchmark through the store is **not** part of the standard probe; it would be considered only for longer benchmarks.

Nothing is built. The traffic map ([0282](0282-network-visibility-open-ports-traffic-map.md)) and reachability (#914) are different things: this measures the path between a node and its hub on the existing mutual TLS stream.

## Decision

1. **Metrics.** Round-trip time (average, minimum, maximum) from the hub's clock, jitter as the mean absolute difference of consecutive RTTs, loss as `(sent − received) / sent`. A value not obtained is *not measured* (`null`), never zero (UX-2).
2. **One transport, no new port.** The burst travels as add-only hub commands on the existing mTLS gRPC stream: a new command kind with the next free field number, an echo reply, and a capability flag in the next free `Heartbeat` field. Reserved numbers stay reserved; the update contract keeps its meaning (UPD-2). UDP and inbound ports are not used (ARCH-5). An older agent answers `unsupported`, shown as `agent_too_old`.
3. **Burst and caps.** Default 8 echoes 100 ms apart, 2 s timeout per echo; at most 10 echoes per probe and 20 echoes per second per node. One probe per node at a time; 30 s minimum between on-demand probes; scheduled every 5 minutes with staggering and a cap on concurrent probes. Offline or disabled nodes are not probed.
4. **Storage and retention.** One row per probe in the shared database, on SQLite and PostgreSQL with a migration (NODE-6), 7 days and at most 2,000 rows per node, newest kept. The latest row survives a restart; a fresh result older than 15 minutes is *stale*.
5. **Permission and audit.** New permission `servers.ping`, given to `admin` and `operator` by default, not to `viewer`; no step-up (it changes nothing). An API token needs the permission. On-demand probes are audited as `node_link_probe`; scheduled probes go to the log only. The reads and the trigger use `GET /api/agents/{id}/link-quality` and `POST /api/agents/{id}/link-quality/probe` (202; errors `offline`, `agent_too_old`, `probe_running`, `probe_rate_limited`).
6. **Dashboard.** A Link quality card in the node window (average RTT, jitter, loss, time, state, **Measure now**), thresholds good / warning / bad / unknown (good: loss < 1 %, RTT < 50 ms, jitter < 20 ms; bad: loss ≥ 5 %, RTT ≥ 150 ms or jitter ≥ 50 ms), and the hub–node line of the traffic map coloured with status tokens plus legend, text and accessible name (UX-6). The console "Ping" action means this probe.
7. **Alert `node_link_degraded`.** Added to [alerts.md](../../../alerts.md), off by default; opens after 3 consecutive bad scheduled probes, resolves after 2 good ones; on-demand probes neither open nor resolve it.
8. **Not in phase 1.** Node ↔ node, internet measurements, long benchmarks or a dummy app through the app store (a separate idea, not approved).

## Implementation issues

Recorded in [link-quality.md](../../../link-quality.md), milestone M4 proposed: protocol and probe; storage, scheduler and retention; API, permission and audit; dashboard card and map line; alert rule; `[Test]` on a real hub and node. Each has a Done when line in the design page.

Nothing above is implemented (ENG-1).
