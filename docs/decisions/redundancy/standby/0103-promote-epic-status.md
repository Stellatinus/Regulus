# Promote: hub promotion, redundant hub and failover, the epic (#103)

- **Status:** status report
- **Issues:** #103, #101, #102
- **Date:** 2026-12-15
- **Principles:** NODE-1, NODE-2, NODE-6, NODE-7, GOV-3

The epic #103 is design plus tracking. This file is where its state is written down, and where the **changes to older assumptions** are recorded. The epic is **not complete** and is not closed by this file. The guide to its result is [hub-redundancy.md](../../../hub-redundancy.md); the terms are in the [glossary](../../../glossary.md).

## Assumptions the epic changes

- **"One hub on purpose"** (#101, README) becomes **one *active* hub per term** (NODE-2). Other hubs may exist, only as a redundant hub (passive) or a candidate (inactive). The README's picture of one hub per server group is still true: it shows the active hub.
- **#102, point 3** says that converting an agent to a hub creates a new, empty hub with its own CA. In #103 a promoted agent **stays in the fleet** and joins the existing trust domain; a clean start is **one option** of replacing the hub, and it is a new CA and a different group ([0107, section 3](../trust/0107-cluster-trust-root-and-hub-channel.md#3-cluster-identity-across-a-change-of-the-active-hub)).
- **#102, point 2** names `regulus promote` as one candidate for the command; the epic proposes the same name. It is confirmed in #105.
- **"Built-in agent disabled" for a pure hub** (the 2026-12-13 comment on #104) is replaced by NODE-1: a pure hub keeps its built-in agent with the minimal units it needs (#1021).

## State of the sub-issues

| Issue | What | State |
|---|---|---|
| #104 | Roles and the state machine | [Proposed](../roles/0104-node-roles-and-state-machine.md); implementation #1069, #1070, #1071 |
| #105 | `regulus promote` | **Not decided, and blocked**: the issue is labelled `heretic` and has no maintainer decision; the check against the principles is in [hub-redundancy.md, section 3](../../../hub-redundancy.md#3-promoting-a-node-105) (the password step conflicts with SEC-4) |
| #106 | Replication | [Proposed](0106-replication-change-log-and-snapshot.md); implementation #1082 to #1087 |
| #107 | Trust and the channel | [Proposed](../trust/0107-cluster-trust-root-and-hub-channel.md); implementation #1072 to #1075 |
| #108 | Failure detection and terms | [Proposed](../failover/0108-failure-detection-terms-and-split-brain.md); implementation #1088 to #1091 |
| #109 | Changing the active hub | [Proposed](../failover/0109-announcing-and-switching-the-active-hub.md), with the planned switch of [#977](../migration/0977-guided-hub-migration-address-ip-migration-primary-backup.md); implementation #1092 to #1096; the peer query is blocked on a node-to-node transport (`decision-needed`) |
| #110 | Failback | [Proposed](../failover/0110-failback-and-the-return-of-the-old-hub.md): manual, NODE-2, the maintainer's decision of 2026-12-14; implementation #1097 to #1100; the label `heretic` can go |
| #111 | Agent without a hub, workloads on hubs | [Proposed](../degraded/0111-agent-without-hub-and-workloads-on-hubs.md); the measurement of a pure hub on a Pi is #1080 |
| #112 | Out-of-band channel | [Revised design](../out-of-band/0112-out-of-band-channel.md) after the maintainer's new direction (email and Telegram, allowlist plus TOTP); **waits for the maintainer**: the external uptime service as the default conflicts with SEC-1 and SEC-13 |
| #113 | Backlog | [Recorded](0113-backlog-and-dependencies.md) item by item; the container runtime is decided: Docker with Compose (ECO-3); the issue stays open for the maintainer's per-item decision |

## Not done, and why the epic stays open

The epic's **Done when** is: all sub-issues closed, the decisions recorded, and an end-to-end test (promote an agent to redundant, replicate, kill the active hub, the redundant hub takes over, the old hub returns and is re-integrated, with no workload on any agent interrupted). Open today: #105 has no decision and is blocked, #112 waits for the maintainer, the others are proposed and not implemented. **Nothing in the epic has run on a real machine** (ENG-1).
