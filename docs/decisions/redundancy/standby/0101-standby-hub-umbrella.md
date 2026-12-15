# The standby (redundant) hub: answers to the six questions of #101

- **Status:** proposed
- **Issues:** #101
- **Date:** 2026-12-15
- **Principles:** NODE-1, NODE-2, NODE-6, NODE-7, SEC-3, UX-2

#101 asked six questions before any code. The maintainer approved its proposal on 2026-12-14 and asked that it stay **a summary index** that points to the decisions of its sub-issues #106 to #112 (comment on #101). This file is that index. Each row says where the answer is written and **what was rejected**; the decision files of #106, #108, #109 and #110 do not exist yet (the maintainer's answers are in comments on those issues; writing them down is #1023), so for those the pointer is the comment. The name "standby hub" of #101 is the **redundant hub** of the role `hub-redundant` ([NODE-1](../../../principles.md)); "primary" is the **active hub**.

## The answers

| # | Question | Answer | Where | Rejected |
|---|---|---|---|---|
| 1 | **Trust** | Delegation: the cluster root stays with the active hub, the redundant hub holds an intermediate certificate made in advance; agents keep pinning the root | [0107](../trust/0107-cluster-trust-root-and-hub-channel.md) (#107) | A shared CA key (a second machine that can mint any certificate); a pre-distributed standby fingerprint (two pins, a push before every need) |
| 2 | **State** | Application-level change log plus an encrypted initial snapshot, asynchronous, **RPO of at most 5 s**; plugin configuration and server inventory are in the set | Maintainer's comment on #106 (2026-12-14); the decision file is #1023 | Periodic encrypted copies (lose up to a period of work); a standby that starts empty and enrolls the agents again (loses the history, and a clean start is a new CA, [0107, section 3](../trust/0107-cluster-trust-root-and-hub-channel.md#3-cluster-identity-across-a-change-of-the-active-hub)) |
| 3 | **Who is in charge** | A **term** raised on every change; a transition with a stale term is refused; a hub that learns of a higher term stops writing; **automatic failover needs a majority**, on a tie it stays standby and notifies; partition-tolerant operation is not supported | **NODE-2** in [principles](../../../principles.md); the comment on #108 (policy B, read-only fencing) | Two hubs acting on their own part of the fleet (backlog, #113); any rule that prefers two active hubs to a short outage |
| 4 | **How agents find it** | An ordered list of hub addresses on every agent, tried only after the active hub has been unreachable for a set time (conservative defaults, 30 to 60 s of outage and a hold-down of 5 min, configurable); signed push over the connection the agent has, and a signed query between nodes; an agent that cannot verify terms does not follow | Comments on #108 and #109; [0104](../roles/0104-node-roles-and-state-machine.md), [0111](../degraded/0111-agent-without-hub-and-workloads-on-hubs.md) | LAN broadcast as more than a hint (always verified, #976) |
| 5 | **Return** | **Failback is always manual** (NODE-2): the old hub comes back read-only, catches up as a redundant of the new one, the administrator is told when they are in sync and may then switch back with the atomic switch of a planned replacement; what the old hub had not replicated is kept out of the active state and saved as an export the administrator can inspect | **NODE-2**; the comment on #110; [0104, T9](../roles/0104-node-roles-and-state-machine.md#the-transitions) | An automatic return; a decision taken by the hubs alone |
| 6 | **Scope** | An idle redundant hub serves a **read-only dashboard and API** that show the replication status and the manual override, and nothing else; it serves no agent | Maintainer, comment on #101; [#1079](https://github.com/Stellatinus/Regulus/issues/1079) | A silent standby with nothing to see; a standby that accepts writes |

## 6. Scope: what an idle redundant hub does and shows

It replicates, shows its replication status (lag, the last change applied, the expiry of its delegation, the term) and offers the manual override with step-up and an audit entry. The refusal of every other write is in the hub, not in the interface (SEC-10). The dashboard names it "Secondary hub" (#1023).

## Where the rest is

- The role model and the transitions: [0104](../roles/0104-node-roles-and-state-machine.md). The agent without a hub and the pure-hub rule: [0111](../degraded/0111-agent-without-hub-and-workloads-on-hubs.md). The epic: [0103](0103-promote-epic-status.md).
- The guided planned switch: [#977](../migration/0977-guided-hub-migration-address-ip-migration-primary-backup.md).

## Open

- **A contradiction to settle.** NODE-6 says what a hub keeps for people (**sessions**, step-up, passkey challenges, handles) is replicated, so that a failover keeps people signed in. The maintainer's answer on #106 lists active user sessions as *excluded* from the replicated set. Principles come first (GOV-1), so this file follows NODE-6; but then the answer on #106 has to be corrected, and the standby UI ([#1079](https://github.com/Stellatinus/Regulus/issues/1079)) depends on it, because signing in to a read-only hub needs the replicated sessions and credentials. Not decided here; it is a question for the maintainer.
- **Implementation issues** of #101: the roles ([#1069](https://github.com/Stellatinus/Regulus/issues/1069), [#1070](https://github.com/Stellatinus/Regulus/issues/1070), [#1071](https://github.com/Stellatinus/Regulus/issues/1071)), the trust ([#1072](https://github.com/Stellatinus/Regulus/issues/1072) to [#1075](https://github.com/Stellatinus/Regulus/issues/1075)), the degraded agent and the pure hub ([#1076](https://github.com/Stellatinus/Regulus/issues/1076) to [#1078](https://github.com/Stellatinus/Regulus/issues/1078)) and the standby UI ([#1079](https://github.com/Stellatinus/Regulus/issues/1079)). Replication, failure detection and failback get theirs when their decisions are written (#106, #108, #110).
