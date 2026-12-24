# Failure detection, terms and split-brain prevention (#108)

- **Status:** decided
- **Issues:** #108
- **Date:** 2026-12-15 (approved by the maintainer 2026-12-14)
- **Principles:** NODE-2, NODE-1, NODE-6, SEC-3, SEC-4, SEC-12, ARCH-5, UPD-2, ENG-2, ENG-4, ENG-5, ENG-6, UX-2
- **Answers:** questions 3 ("Who is in charge") and 4 ("How agents find the standby") of #101

The maintainer approved on 2026-12-14 (comment on #108): **policy B** (automatic activation only when a majority of nodes are reachable, a tie stays standby and notifies the administrator); **configurable timings with conservative defaults** (about 30 to 60 s of outage, 5 minutes of hold-down); **fencing**: a hub that receives proof of a higher term switches at once to read-only until reconciled. Terms (epochs) were accepted on 2026-12-12 (#103, point 5) and the invariants are principle NODE-2. This file records the rules in full. The numbers are proposals and **none was measured** (ENG-2); the measurement is [#1091](https://github.com/Stellatinus/Regulus/issues/1091). Nothing exists in the code (checked 2026-12-15: no term, no hub list, no second role). Guide: [hub-redundancy.md, section 6](../../../hub-redundancy.md#6-failure-detection-terms-and-split-brain-prevention-108).

## 1. The term

- A **term** is a non-negative integer, **raised by one on every change of the active hub**: a failover, a planned switch ([0109](0109-announcing-and-switching-the-active-hub.md)), a manual override, a failback ([0110](0110-failback-and-the-return-of-the-old-hub.md)). A new group starts at term 1.
- **It depends on no clock.** Only the comparison "higher, same, lower" is used, so a clock set wrong never matters.
- **Each node keeps the highest term it has seen**, in its own state record, written before it acts on it ([0104](../roles/0104-node-roles-and-state-machine.md)). A node accepts an order only from a hub whose term is **not lower** than that value; a lower term is refused and shown. The **same term with a different hub id** is a conflict: refused, shown, and an audit entry on the hub that sees it.
- **The term is raised before anything is served.** The new hub writes `term + 1` and its role in one atomic write (T4 and T7 of 0104); only then does it accept a connection or announce. A crash before the write changes nothing; after it, the transition goes forward (ENG-5).
- **Statements are signed** by the key chain of [0107](../trust/0107-cluster-trust-root-and-hub-channel.md) and carry the term, so a replayed old statement is worthless; an agent follows a statement only if its term is **strictly higher** than the one it holds.

## 2. Failure detection

Three signals, none enough alone to activate:

1. **The channel heartbeat** from the active hub to the redundant hub (the channel of 0107). Missing for the *outage time* (below) means the redundant hub's own contact failed.
2. **The agents' own view.** An agent already pings its hub every 30 s and treats a missed PING as a dead hub within 40 s (`internal/protocol/keepalive.go`). An agent that has lost the active hub for the *outage time* and can reach the redundant hub says so, in a signed report on its own connection to it (a connection an agent opens only after the outage time, section 4).
3. **The reports are counted, not trusted one by one.** One lying agent changes one vote (section 3).

**Configurable, conservative defaults** (maintainer: configurable, defaults of the order of 30 to 60 s of outage and 5 minutes of hold-down; the figures below are this file's proposal inside that range):

| Setting | Proposal | Meaning |
|---|---|---|
| `failover.outage_time` | 60 s | How long the active hub must be unreachable (from the redundant hub and from each reporting agent) before it counts |
| `failover.report_window` | 30 s | How long the redundant hub collects the agents' reports before it decides |
| `failover.hold_down` | 5 min | The minimum time between two changes of the active hub; during it only the manual override works |
| `failover.automatic` | on | The administrator can turn the **automatic** activation off; then a failure only notifies, and the override stays |

A value in the configuration file wins over the dashboard (ARCH-9), and a value that could lock everyone out of failover is changed only from the file or the console. Nothing is measured on a real network or on a Raspberry Pi Zero 2 W; the defaults are **conservative on purpose**, and [#1091](https://github.com/Stellatinus/Regulus/issues/1091) measures them.

## 3. The activation rule: policy B

The redundant hub raises the term and activates **only if all of this holds**:

1. its own contact with the active hub has failed for `outage_time`;
2. at the end of `report_window`, **a strict majority of all the nodes registered and not revoked** (agents and the redundant hub itself, read from the registry it replicated, [0106](../standby/0106-replication-change-log-and-snapshot.md)) report the active hub unreachable. The denominator is the registry, **not the nodes that happened to answer**: a node that is off, or cannot reach the redundant hub, is **not a yes**. So a cut that isolates the redundant hub together with only a few agents cannot activate it, and a group where most nodes are simply powered off needs the manual override (an accepted cost: availability is given up, never a second hub);
3. `hold_down` has passed since the last change;
4. no hub with a higher term is known (a node told it so; if so the redundant hub is itself fenced).

If the majority is not there, **or the count ties**, the redundant hub **stays standby and notifies the administrator** (the channel of [0112](../out-of-band/0112-out-of-band-channel.md)); it never breaks a tie by itself, and an administrator can use the override. This prefers temporary unavailability to two hubs (NODE-2): availability is given up on purpose.

**Policy A, both sides continue** (partition tolerated), is **postponed on purpose** to the backlog ([0113](../standby/0113-backlog-and-dependencies.md), #113), by the maintainer: more complex and more fragile. It is recorded here only as the option not taken.

**Manual override.** It always works, from the dashboard of the redundant hub, the console, or the out-of-band channel (0112), needs step-up (SEC-4), raises the term, is an audit entry with who and from where, and ignores `hold_down` but **not** a higher term already seen. It never makes two hubs active: the old hub is fenced the moment it learns of the new term, and if it never does, the nodes refuse its lower term (section 5).

## 4. How agents find the standby

- Every agent holds an **ordered list of hub addresses**, sent by the hub in `Welcome` ([#1071](https://github.com/Stellatinus/Regulus/issues/1071)) and updated when a redundant hub is paired (T3 of 0104). The first entry is the active hub.
- **The agent still dials out** (ARCH-5). It tries the second entry **only after the active hub has been unreachable for `outage_time`**, then walks the list with a back-off. A new connection verifies the chain of 0107 and the term before anything is accepted; an agent that cannot check terms **does not follow** a hub change at all and is shown as "not failover-capable" (0107, section 2).
- **Before it is active, a redundant hub accepts from an agent only the signed report** of section 2 (and answers with its own term); it serves no other call, so an agent that dials it early gets nothing it can mistake for a hub (SEC-1: the method is gated like the rest).
- A list that is empty or older than the hub's has no effect on an agent that already has a connection; a redundant hub never opens a connection to an agent.

## 5. Fencing

A hub that learns of a **higher term** — from a node, from the other hub, or through the out-of-band channel — **immediately** stops acting as the active hub (maintainer, #108):

- every write route answers `503` with the code `fenced`; its agent streams end with `Unavailable`; its timers stop and are waited for. This is the **maintenance mode of #124**, which already exists, reused with another reason (ARCH-6). Reads, sign-out, the console and the dashboard's banner stay;
- the new term is written **before** the hub does anything else, so a crash right after leaves it fenced;
- **a restart does not clear it**, and neither does a restore from a backup (an old backup has an old term and cannot claim a newer one);
- it leaves the state only by the reconciliation of [0110](0110-failback-and-the-return-of-the-old-hub.md);
- with PostgreSQL the **active-hub lock** ([#1043](https://github.com/Stellatinus/Regulus/issues/1043)) is kept: a hub without the lock does not serve at all, whatever the term says.

A node that holds a **newer term than the hub it talks to** refuses it and, if it can reach the newer hub, says so to the older one. That is how an isolated old hub that is still alive is stopped without any node having to reach it first.

## 6. Flapping control

- `hold_down` (5 minutes by default) between two changes; during it the redundant hub that wants to activate waits and notifies.
- **A hub that returned does not take back control** by itself (NODE-2: failback is always manual), so two hubs cannot swap places in a loop.
- A node that sees the term change more than a limit in an hour (proposal: 3) marks the group **unstable**, stops automatic activation, and notifies; only the override works until the administrator turns it back on.

## 7. Observability

- **Every decision is an audit entry** (SEC-12: the action and the field names, never values) with the term, the hub, the signals that counted and the numbers: a decision *not* to activate (no majority, a tie, hold-down) is an entry too.
- **Metrics:** the current term, the active hub id, seconds since the last change, the number of reporting agents and of voters, the count of refused lower terms and of conflicts.
- **The dashboard** shows the term, which hub is active and **why** (the last decision's reason). A node that does not report the term shows "not reported", never a default (UX-2, UPD-2).
- Add-only fields in `regulus status` and the API, as in 0104.

## 8. Test plan

A harness that runs **real hubs and agents** (ENG-4) with a network layer that cuts, delays, reorders and duplicates traffic between any two parties, in CI ([#1090](https://github.com/Stellatinus/Regulus/issues/1090)). Scenarios, each asserting that **two hubs never accept writes in the same term** and that every node ends with the same hub and term: the active hub killed; **isolated but alive**; the redundant hub isolated; agents partitioned each way; a tie; messages delayed or reordered; both hubs restarted at once; repeated flapping; a stale statement replayed; and the scenarios of the old hub returning, **listed in [0110, section 7](0110-failback-and-the-return-of-the-old-hub.md#7-scenarios-for-the-harness)**: after a clean outage, after a crash, after a restore from a backup, after being isolated while alive, with no way to learn the term, and a failback that fails at each phase.

## Implementation issues

[#1088](https://github.com/Stellatinus/Regulus/issues/1088) detection and activation; [#1089](https://github.com/Stellatinus/Regulus/issues/1089) fencing; [#1090](https://github.com/Stellatinus/Regulus/issues/1090) the harness; [#1091](https://github.com/Stellatinus/Regulus/issues/1091) the timing measurement. Existing: [#1069](https://github.com/Stellatinus/Regulus/issues/1069) the term record, [#1071](https://github.com/Stellatinus/Regulus/issues/1071) the hub list, [#1073](https://github.com/Stellatinus/Regulus/issues/1073) the channel, [#1074](https://github.com/Stellatinus/Regulus/issues/1074) signed statements and the term check, [#1078](https://github.com/Stellatinus/Regulus/issues/1078) reconnection, [#1043](https://github.com/Stellatinus/Regulus/issues/1043) the PostgreSQL lock.

## The activation rule in code (#1088)

[`internal/hub/failover.go`](../../../../internal/hub/failover.go), [`internal/hub/failover_wiring.go`](../../../../internal/hub/failover_wiring.go) and [`internal/hub/failover_api.go`](../../../../internal/hub/failover_api.go) hold the rule of sections 3, 5, 6 and 7, its state and its routes. **Detection is not wired: no hub activates by itself.** Nothing in production calls `RecordReplicationPing`, `FailoverReportVerifier.VerifyAndRecord` or `SignFailoverReport`, and the agent protocol has no report yet. No pairing step writes the hub identity either, so on a real installation failover is disabled today.

- **Stable identity (SEC-1):** the detector exists only when `node-state.json` holds `self_hub_id` (add-only, UPD-4; a redundant hub's is the agent id it was paired with) and it is not the active hub's id `hub`. Without it nothing activates and the override answers `not_available`.
- **Redundant hub only:** automatic activation and the override are refused (`not_redundant_hub`) unless the node's role is `hub-redundant`, so a standalone or an active hub never raises the term this way.
- **The redundant hub's own view is never enough**, even when the registry holds no agent (an empty or not yet replicated registry): at least one registered agent must report too (section 2, "none enough alone").
- **No save, no activation:** the term and role are written to `node-state.json` (transition T7, the commit point) and then to `failover-state.json`. If either write fails, the activation fails (the override answers 500 `term_not_saved`) and the node state is put back. At start a `node-state.json` with the same or a higher term wins. A fence takes effect even if it cannot be saved.
- A hub that is already the active one never raises the term again.
- A decision is audited when its reason changes, not at every evaluation. The override is audited with the person and the address of the request.
- **Notifications:** an activation, an override, a standby after an outage and an unstable group are sent to the notification channels that take `failover` ([`internal/notify`](../../../../internal/notify)). Delivery from a redundant hub has not been tried, and the out-of-band channel of 0112 is not used.
- **Flapping control (section 6):** more than `failover.flap_limit` (default 3) term changes within `failover.flap_window` (default 1 hour) marks the group `unstable`, pauses automatic activation, and audits `failover_unstable`; `POST /api/failover/unstable/clear` (step-up) clears it.
- **Agent reports (a verifier, not yet used):** `FailoverReportVerifier` checks an ECDSA or Ed25519 signature against the agent's key, the timestamp, and a nonce kept until the timestamp expires (at most 8192). The nonces are in memory and do not survive a restart. A report that names another active hub at the same term is a conflict: counted, audited once per term, and not a vote.
- **Routes and metrics:** `GET /api/failover/status` (503 while disabled), `POST /api/failover/override` and `POST /api/failover/unstable/clear` (step-up and audit), and `regulus_failover_*` metrics in `GET /metrics` when the detector exists.

**Missing:** the report in the agent protocol and the agents sending it (section 4), the replication channel feeding the detector, writing `self_hub_id` at pairing, the term and reason in the dashboard (section 7), the override from the console and the out-of-band channel (section 3), and fencing (#1089).

## Not verified

The rule, the state persistence, the flapping control, the report verifier, the hub's refusals, the routes and the metrics have unit and handler tests only. Multi-node failover is not verified: nothing ran on two machines, and the harness of section 8 (#1090), with real hubs, agents and a faulty network, is not built; a simulation of the detector and state components alone does not cover it. Fencing (#1089) is not built.
