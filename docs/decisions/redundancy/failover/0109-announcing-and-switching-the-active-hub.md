# Announcing a change of the active hub, and the switch with data (#109)

- **Status:** decided
- **Issues:** #109, #977
- **Date:** 2026-12-15 (approved by the maintainer 2026-12-14)
- **Principles:** NODE-2, NODE-7, NODE-8, SEC-3, SEC-4, SEC-12, ARCH-5, UPD-2, UPD-7, ENG-1, ENG-2, ENG-5, ENG-6, UX-1, UX-7
- **Answers:** part of question 3 ("Who is in charge") of #101

The maintainer approved on 2026-12-14 (comment on #109): the announcement combines **a signed push over the existing gRPC stream**, **a pre-distributed ordered list of hub addresses on the agents** and **a signed peer query between nodes**; **LAN broadcast and multicast** stay a hint only, always verified by signature and mutual TLS; for users the dashboard address is handled by **an HTTP redirect from the old hub (if reachable) plus a DNS or floating-IP guide for the administrator**; a **clean replacement without data** means **a new CA and a guided re-enrolment of the agents with an explicit warning**. The planned switch itself was already designed in [0977](../migration/0977-guided-hub-migration-address-ip-migration-primary-backup.md); this file adds what #109 asked beyond it: the announcement mechanism, how an offline node converges, the dashboard address and the clean start. The numbers are proposals, **none measured** (ENG-2): [#1096](https://github.com/Stellatinus/Regulus/issues/1096). Guide: [hub-redundancy.md, section 7](../../../hub-redundancy.md#7-changing-the-active-hub-109-977).

## 1. The announcement

What an announcement says, and how it is verified, is in [0107, section 5](../trust/0107-cluster-trust-root-and-hub-channel.md#5-announcing-a-hub-change-and-the-promotion-token): `(term, hub id, addresses)` signed by the key chain of the hub that is to be active. The rules of this file:

- **Verify, then switch.** A node follows an announcement only if the chain verifies against the pinned root, the term is **strictly higher** than the highest it holds, and nothing in it was revoked. Every other announcement is ignored and, if its term is not lower, shown. A node holding a newer term than the announcement ignores it (NODE-2).
- **Idempotent.** The same announcement twice is the same as once. **Replay-safe** without a clock: a lower or equal term is worthless.
- **Not self-declared** (NODE-3): an announcement tells a node *which hub*, never *what the node is*.

## 2. Reaching every node

Three mechanisms, in this order, each an attempt that a verified statement makes safe:

| # | Mechanism | Reaches | Needs |
|---|---|---|---|
| 1 | **Push over the connection the agent already has** (the old hub in a planned change; the new hub at connect time in a failover) | Every agent that is connected to the sender when it happens | Nothing new: ARCH-5 is kept, the hub only answers on a stream the agent opened. Already designed ([#1074](https://github.com/Stellatinus/Regulus/issues/1074)) |
| 2 | **The ordered list of hub addresses**, held by every agent in advance | An agent that lost the old hub, offline or cut off from it | The list of [0108, section 4](0108-failure-detection-terms-and-split-brain.md#4-how-agents-find-the-standby) ([#1071](https://github.com/Stellatinus/Regulus/issues/1071), [#1078](https://github.com/Stellatinus/Regulus/issues/1078)). The agent learns the term from whoever answers |
| 3 | **A signed peer query** | An agent whose list is out of date: every address on it is gone | See below |

**Peer query** ([#1092](https://github.com/Stellatinus/Regulus/issues/1092)). A node that finds no hub on its list asks other nodes for the highest term and hub identity they hold. **A peer is a relay, not an authority**: it returns the signed statement it has, and the asker verifies the chain itself, so a lying peer can only repeat a real statement or say nothing. Rules:

- **The transport does not exist and is an open question.** Today a node talks only to its hub, and a managed node opens no new inbound port (ARCH-5). So the peer query is designed here as **a message and its verification**; **how one node reaches another when the hub is gone is not decided**. The forms that would respect the principles: a link between two nodes that **the hub authorised and credentialled in advance** (the "direct links between nodes" of the backlog, #113: revoking a node at the hub then cuts its links), or the discovery hint of [0976](../discovery/0976-agent-lan-auto-discovery-hub-planned-update-notice.md) on the same LAN. Both need the maintainer ([#1092](https://github.com/Stellatinus/Regulus/issues/1092) is marked `decision-needed`); **no code before that** (ENG-3). What the query would give: nothing but a verified statement. What it would not give: a way to enrol, a certificate or a command.
- **Bounded** (ENG-6): at most a few peers per attempt (proposal: 5), at most one attempt per back-off step, answers of bounded size, and a rate limit on the answering side. An answer with a lower term than the node's is dropped.
- **Never the only way**: mechanisms 1 and 2 are the base and do not wait for this one.

**Not trusted, hint only: LAN broadcast and multicast** (maintainer). A discovery message tells a node where to try; it is verified by the mutual TLS pin and the term like any address (SEC-3). That work is [0976](../discovery/0976-agent-lan-auto-discovery-hub-planned-update-notice.md), and its interaction with a redundant hub taking over is the one that file already states.

**Rejected:** MQTT, a new broker and a single point of failure for a channel meant to survive one, and nothing it adds that the three mechanisms do not (ENG-7).

## 3. Convergence of a node that was offline

- A node that returns after a change connects to the first address it can reach, **verifies the chain and the term**, and **converges to the highest term it can verify**. If it connects first to the old hub, that hub (fenced, [0108, section 5](0108-failure-detection-terms-and-split-brain.md#5-fencing)) answers with the term it knows and the new hub's address; the node verifies the statement before it switches.
- A node that was off through **several** changes needs only the last statement: the chain is the same root, and the term only ever rises.
- A node with an **older agent protocol** that cannot check terms **does not follow** and is flagged as not failover-capable (0107, section 2); it keeps working with the hub it has, as today.
- **Nothing is sent to a node that is not connected** (NODE-8): the convergence is the node's own work, the hub does not retry in the dark.

## 4. The switch with data (planned replacement)

The procedure is the one already designed in [0977](../migration/0977-guided-hub-migration-address-ip-migration-primary-backup.md) (mutual approval with step-up on both hubs, a single-use token of 15 minutes, the subordinate sequential handoff, the final delta, `term + 1`, role finalisation, rollback). What this file adds is **the data side**, which rests on the replication of [0106](../standby/0106-replication-change-log-and-snapshot.md):

1. **Pre-sync.** The candidate is paired as a redundant hub and caught up (snapshot, then the log) while the old hub stays fully live. Nothing visible changes.
2. **Quiesce.** The old hub rejects writes (`503`, code `maintenance`: the mode of #124) for a **short, bounded window**; reads stay. The window is the budget of **at most 5 s** (a proposal, not measured, [#1096](https://github.com/Stellatinus/Regulus/issues/1096)); if it would be exceeded the old hub leaves the window and **the switch is aborted with nothing changed** (ENG-5).
3. **Final delta and checksum.** The last log entries are applied and the per-table checksums compared at the same sequence number. A difference aborts.
4. **Switch.** The new hub raises the term in one atomic write and starts serving; the announcement of section 1 goes out; the agents move one by one under the old hub's authority as 0977 says.
5. **The old hub** becomes a redundant hub or a plain agent as the administrator chose **before** the switch (T5 or T6 of 0104), and **its data is kept until the administrator confirms** that the new hub is good (a plain agent's hub state is wiped only then).
6. **Rollback.** Before the term is raised the old hub resumes unchanged. After it, the old hub stays **fenced and available** (read-only) for a **window chosen by the administrator, 24 hours by default (proposal)**, so a bad switch can be undone by a switch back, which is a normal planned switch.

**Agents keep their workloads untouched** during the change: only the hub connection moves ([0111](../degraded/0111-agent-without-hub-and-workloads-on-hubs.md)).

**Implementation so far** ([#1094](https://github.com/Stellatinus/Regulus/issues/1094), not complete): a coordinator of the phases (`internal/hub/planned_switch.go`) and its API, tested with stand-in hooks only. **No hub wires it**: the API answers `503` `planned_switch_unavailable`, and there is no wizard. The rules it holds (NODE-2, ENG-5, SEC-4):

- It starts only with every step supplied, and only towards the paired redundant hub.
- If it is not known whether the new hub raised the term, the old hub is fenced, stays frozen and nothing is announced. Availability is given up before two active hubs are risked.
- After the term, writes are released only when the fence holds.
- Destroying the old hub's data needs `"confirm": "wipe"` besides step-up, and is audited.

## 5. Where users find the dashboard

The hub address changes with a hub. **What Regulus guarantees** (maintainer): a fenced old hub that is still reachable answers a request for a page with an **HTTP redirect to the new hub**. **What it delegates** to the administrator: a **DNS name that the administrator moves** (recommended) or a **floating IP**, documented in the guide with the honest statement that Regulus moves neither.

- The redirect goes **only to the address the signed statement named**, never to a value taken from the request, so it cannot be turned into an open redirect (SEC-3). A request that changes something is **never redirected**: it gets `503` `fenced` with the new address in the body.
- A hub that is down cannot redirect; there the DNS name is what works, and the guide says so (UX-2: the page does not promise a redirect it cannot give).
- The dashboard texts are in English and Italian (UX-1). Work: [#1093](https://github.com/Stellatinus/Regulus/issues/1093).

**Chosen while writing the hub's side** (#1093; SEC-3, SEC-6, ENG-1, ENG-5, ENG-6):

- The announcement's addresses are the ones agents dial (`host:port`), which a browser cannot use. The redirect goes to the first announced address written as `https://host[:port]`, with no user, path or query; without one nothing is redirected, and nothing is derived from the other addresses. Whoever signs the announcement must list the dashboard address **after** the agents' one, because agents keep the first. **This convention is for the maintainer to confirm** before the announcements are produced.
- A verified announcement is kept in `fenced-announcement.json` in the hub's data directory and verified again at start, against the time it was accepted, so that neither a restart nor the later expiry of a certificate lifts the fence. The hub writes the file itself: nothing for `regulus host-sync` (UPD-1).
- **Nothing delivers the announcement to a running hub yet.** `AcceptSwitchAnnouncement` is the entry point for #1089 and #1094; until they call it, no hub is fenced this way.
- The fence covers the HTTP port only; stopping the other writes of an old hub is #1089.

## 6. Replacement without data (clean start)

Maintainer: **a new CA and a guided re-enrolment, with an explicit warning**. A clean start is **a different group** (0107, section 3): the agents' pin does not match, so they refuse it and must be enrolled again; the old group's users, settings, history and audit log are **not** carried.

- It is **an option of the replace flow**, never a default, and it needs a **typed confirmation** that names what is lost (SEC-4, UX-7).
- The guided procedure lists the agents of the old group and gives each a new enrolment token; an agent switches by the verified, atomic `set-hub` of #455 / #975 (its old state is **untouched when a step fails**, ENG-5). An agent that is off is told when it returns, if the old hub is still there; otherwise it needs the manual way of #455.
- Work: [#1095](https://github.com/Stellatinus/Regulus/issues/1095).

## Implementation issues

[#1092](https://github.com/Stellatinus/Regulus/issues/1092) peer query; [#1093](https://github.com/Stellatinus/Regulus/issues/1093) the redirect and the address guide; [#1094](https://github.com/Stellatinus/Regulus/issues/1094) the planned switch with data; [#1095](https://github.com/Stellatinus/Regulus/issues/1095) the clean start; [#1096](https://github.com/Stellatinus/Regulus/issues/1096) the measurement of the downtime. Existing: [#1074](https://github.com/Stellatinus/Regulus/issues/1074), [#1071](https://github.com/Stellatinus/Regulus/issues/1071), [#1078](https://github.com/Stellatinus/Regulus/issues/1078).

## Not verified

Everything here is design. No switch has run, no downtime was measured, and the behaviour of an agent against a statement is read from the code, not run (ENG-1).
