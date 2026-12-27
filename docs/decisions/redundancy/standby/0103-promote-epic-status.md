# Promote: hub promotion, redundant hub and failover, the epic (#103)

- **Status:** status report
- **Issues:** #103, #101, #102
- **Date:** 2026-12-15
- **Principles:** NODE-1, NODE-2, NODE-6, NODE-7, SEC-4, ENG-1, ENG-3, GOV-2, GOV-3

The epic #103 is design plus tracking. This file is where its state is written down, and where the **changes to older assumptions** are recorded. The epic is **not complete** and is not closed by this file; it is closed only by the maintainer, when its "Done when" below is true. The guide to its result is [hub-redundancy.md](../../../hub-redundancy.md); the terms are in the [glossary](../../../glossary.md).

## Assumptions the epic changes

- **"One hub on purpose"** (#101, README) becomes **one *active* hub per term** (NODE-2). Other hubs may exist, only as a redundant hub (passive) or a candidate (inactive). The README's picture of one hub per server group is still true: it shows the active hub.
- **#102, point 3** says that converting an agent to a hub creates a new, empty hub with its own CA. In #103 a promoted agent **stays in the fleet** and joins the existing trust domain; a clean start is **one option** of replacing the hub, and it is a new CA and a different group ([0107, section 3](../trust/0107-cluster-trust-root-and-hub-channel.md#3-cluster-identity-across-a-change-of-the-active-hub)).
- **#102, point 2** names `regulus promote` as one candidate for the command; the epic proposes the same name. It is confirmed in #105.
- **"Built-in agent disabled" for a pure hub** (the 2026-12-13 comment on #104) is replaced by NODE-1: a pure hub keeps its built-in agent with the minimal units it needs ([#1021](../roles/1021-pure-hub-keeps-its-built-in-agent-with-minimal-units.md)).

## State of the sub-issues

*Read from the issues and their comments on 2026-12-15.* "Decided" means the maintainer approved the proposal in a comment on the issue; the numbers and the details a decision adds are proposals and **none is measured or run** (ENG-1).

| Issue | What | Issue on GitHub | Design state | Implementation |
|---|---|---|---|---|
| #101 | The umbrella: six questions | Closed | **Decided** (2026-12-14): a summary index, [0101](0101-standby-hub-umbrella.md) | The read-only standby UI: #1079 |
| #104 | Roles and the state machine | Closed | **Decided** (model approved 2026-12-13): [0104](../roles/0104-node-roles-and-state-machine.md); the table of transitions is a draft the maintainer has not validated | #1069, #1070, #1071 |
| #105 | `regulus promote` | **Open** | **Blocked: no decision** (below) | **None, and none can start**: see "#105 is blocked" |
| #106 | Replication | Closed | **Decided** (2026-12-14): [0106](0106-replication-change-log-and-snapshot.md); two points open (sessions, update order) | #1082 to #1087 |
| #107 | Trust and the channel | Closed | **Decided** (2026-12-14): [0107](../trust/0107-cluster-trust-root-and-hub-channel.md) | #1072 to #1075 |
| #108 | Failure detection and terms | Closed | **Decided** (2026-12-14): [0108](../failover/0108-failure-detection-terms-and-split-brain.md) | #1088 to #1091; the PostgreSQL lock #1043 |
| #109 | Changing the active hub | Closed | **Decided** (2026-12-14), with the planned switch of [#977](../migration/0977-guided-hub-migration-address-ip-migration-primary-backup.md): [0109](../failover/0109-announcing-and-switching-the-active-hub.md); **the peer query is blocked** on a transport that has no design ([#1092](https://github.com/Stellatinus/Regulus/issues/1092), `decision-needed`, which waits for [#1161](https://github.com/Stellatinus/Regulus/issues/1161)) | #1092 to #1096 |
| #110 | Failback | **Open** | **Decided** (2026-12-14): [0110](../failover/0110-failback-and-the-return-of-the-old-hub.md); manual, atomic switch, the tail exported; two points open (realignment, root key) | #1097 to #1100 |
| #111 | Agent without a hub; workloads on hubs | Closed | **Decided** (2026-12-14): [0111](../degraded/0111-agent-without-hub-and-workloads-on-hubs.md) | #1076, #1077, #1078; the measurement #1080 |
| #112 | Out-of-band channel | **Open** | **Direction given, revised design waiting for the maintainer** (the first proposal was rejected on 2026-12-14): [0112](../out-of-band/0112-out-of-band-channel.md); four questions open, one of them against SEC-1 and SEC-13 | #1149 to #1155 (three `decision-needed`) |
| #113 | Backlog | **Open** | **Recorded item by item**: [0113](0113-backlog-and-dependencies.md); the container runtime is decided (ECO-3); every item has its own issue; none is dropped | #1157 to #1162 (backlog), #1163 (design, M4) |

The documentation issue of the epic is #118 (the guide, [hub-redundancy.md](../../../hub-redundancy.md)): section 12 (operations) is not written, and the guide is not done until someone other than its author has run it on a test group.

## #105 is blocked

**The issue was labelled `heretic` and the label was right.** It was reworked on 2026-12-15 against the principles (the step-up is mandatory, the autonomous setting is changed only on the node, the helper step is a named operation of the unified root helper; the label was removed and `decision-needed` added) and **stays blocked until the maintainer confirms the first point**. The maintainer's wording in #103 point 1 ("the administrator's password as a second factor is wanted but may come in a second step") contradicts **SEC-4**: an action that gives lasting access, changes what others may do or puts code and root actions on servers needs **step-up re-authentication**, a confirmation and an audit entry, and a promotion makes a node a hub that holds the group's data and can become its root of trust. Step-up cannot be a later step. Nothing in the principles lets this file pick a side: the maintainer either drops the "second step" wording or changes SEC-4 (GOV-2). The full check is in [hub-redundancy.md, section 3](../../../hub-redundancy.md#3-promoting-a-node-105). **Nothing here unblocks it (ENG-3).** Only a disabled skeleton exists, which refuses every action ([0105](../roles/0105-regulus-promote-flow.md)).

Even when the maintainer decides, the issue **cannot be implemented yet**, because the flow orchestrates things that exist only as designs: the roles and the transitions T1 to T4 (#1069 to #1071), the pairing and the hub channel (#1072 to #1075), the replication (#1082 to #1087) and the announcement and the planned switch (#1092 to #1096). The design of those four is approved; **none of their implementations exists**. Two more points are the maintainer's: the setting `accept promotion autonomously` must be changeable **only on the node itself** (SEC-2: the hub can never change the node's consent), and one request at a time per group.

## Questions open for the maintainer, all in one place

Each is kept open on purpose, none is worked around, and nothing here edits `docs/principles.md`.

1. **#105:** the password step on a promotion (SEC-4), the local-only setting (SEC-2), one pending request at a time.
2. **#106:** sessions are replicated because NODE-6 lists them, while the maintainer's comment on #106 excluded them ([0106](0106-replication-change-log-and-snapshot.md), "Open"); and the update order of two hubs.
3. **#104:** whether the term is the node's own memory or part of what the registry decides ([0104](../roles/0104-node-roles-and-state-machine.md), "Open").
4. **#110:** whether the returned hub realigns by itself or only after the administrator accepts, and what happens to the root key of a hub that never returns.
5. **#111:** whether the log of local actions taken without a hub reaches the audit log afterwards.
6. **#112:** the external uptime service as the default (SEC-1, SEC-13), the TOTP as the step-up of SEC-4 over a chat, the bot token in the address of a Telegram request (SEC-6), and email outbound only.
7. **#113:** which backlog items, if any, are dropped; and whether #1161 (direct links) is brought forward so that the peer query #1092 can be built.

## Not done, and why the epic stays open

The epic's **Done when** is: all sub-issues closed, the decisions recorded, and an end-to-end test (promote an agent to redundant, replicate, kill the active hub, the redundant hub takes over, the old hub returns and is re-integrated, with no workload on any agent interrupted). Today:

- **Sub-issues:** six of the ten are closed (#104, #106, #107, #108, #109, #111, all **as designs**, no implementation); #105, #110, #112 and #113 are open. The umbrella #101 is closed too.
- **Decisions recorded:** all but #105 (no decision) and #112 (not agreed).
- **End-to-end test:** it does not exist. The harness that would run most of it is #1090, and the failover scenarios of #110 are in it; the "no workload interrupted" part needs real machines ([#1087](https://github.com/Stellatinus/Regulus/issues/1087), [#1091](https://github.com/Stellatinus/Regulus/issues/1091), [#1096](https://github.com/Stellatinus/Regulus/issues/1096), and the "Backup node and switching" lines of [verified-systems.md](../../../verified-systems.md)).
- **Code:** none of the implementation issues is done. **Nothing in the epic has run on a real machine** (ENG-1).
