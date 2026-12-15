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
| #105 | `regulus promote` | **Not decided**: the issue has no maintainer decision yet |
| #106 | Replication | Approved by the maintainer in a comment (change log plus snapshot, RPO of at most 5 s); **no decision file**, which is part of #1023 |
| #107 | Trust and the channel | [Proposed](../trust/0107-cluster-trust-root-and-hub-channel.md); implementation #1072 to #1075 |
| #108 | Failure detection and terms | Approved in a comment (majority, fencing); NODE-2; **no decision file** (#1023) |
| #109 | Changing the active hub | Approved in a comment; the planned switch is [#977](../migration/0977-guided-hub-migration-address-ip-migration-primary-backup.md); **no decision file for the remaining points** (#1023) |
| #110 | Failback | Approved in a comment; manual, NODE-2; **no decision file** (#1023) |
| #111 | Agent without a hub, workloads on hubs | [Proposed](../degraded/0111-agent-without-hub-and-workloads-on-hubs.md); the measurement of a pure hub on a Pi is #1080 |
| #112 | Out-of-band channel | The maintainer **rejected the proposal and asked for another direction** (email and Telegram first, a sender allowlist plus an administrator's code, and an external uptime service as the default): to be redesigned |
| #113 | Backlog | The container runtime is decided: Docker with Compose (ECO-3) |

## Not done, and why the epic stays open

The epic's **Done when** is: all sub-issues closed, the decisions recorded, and an end-to-end test (promote an agent to redundant, replicate, kill the active hub, the redundant hub takes over, the old hub returns and is re-integrated, with no workload on any agent interrupted). Open today: #105, #106, #108, #109, #110 and #112 have no decision file (or no decision), and nothing is implemented. **Nothing in the epic has run on a real machine** (ENG-1).
