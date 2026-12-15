# The return of the old hub and failback (#110)

- **Status:** decided
- **Issues:** #110
- **Date:** 2026-12-15 (approved by the maintainer 2026-12-14)
- **Principles:** NODE-2, NODE-1, NODE-6, SEC-4, SEC-12, UPD-5, ENG-5, ENG-6, UX-2, UX-7
- **Answers:** question 5 ("Return") of #101

The issue carries the label `heretic` ("contradicts or needs review against the principles") because its first text proposed a **gradual, node-by-node** return, which would mean two hubs managing different nodes at once and contradicts NODE-2. The maintainer **settled it on 2026-12-14** (comment on #110, "Proposal approved"): failback **always on the administrator's confirmation**, and **hub 2 may remain active**; the method is the **atomic switch once caught up**, the same as the planned replacement of #109; changes of hub 1 that never reached hub 2 are **excluded from the active state and saved to an export the administrator can inspect in the dashboard**; and **when the two hubs are back in sync the administrator is notified** so that they can trigger the failback at once. That agrees with NODE-2 ("failback is always manual"), so this file follows it and nothing in it contradicts a principle. The label `heretic` was put for the first text and is the maintainer's to remove. **What the maintainer decided** is the trigger (manual), the method (atomic switch once caught up), the fate of the tail (excluded and exported) and the notification when the hubs are in sync; **what this file adds and is still a proposal** is listed in "What is decided and what is a proposal" below. Numbers are proposals, none measured (ENG-2). Guide: [hub-redundancy.md, section 8](../../../hub-redundancy.md#8-the-old-hub-returns-110).

The three questions at the top of the issue are answered: **(1)** control returns to the old hub only if the administrator chooses it, and keeping the new hub is a normal result; **(2)** what the old hub did that never reached the other is **not applied** and is **saved to an export** (section 3); **(3)** the administrator sees every phase and decides at one point (section 5).

## What is decided and what is a proposal

| Part | Decision | Who decided | Rejected options |
|---|---|---|---|
| **Fencing rule** (section 1) | A hub with no proof that it is the active hub of the highest term starts fenced and stays so until it learns the current term; a restart and a restore from a backup never clear it | Mechanism: the maintainer's fencing decision in #108 ([0108](0108-failure-detection-terms-and-split-brain.md)); its use on return: this file, from the issue's own point 1 | Trusting the hub's own record or its clean-shutdown marker alone; resuming as active because "it was active before" (NODE-2) |
| **Conflict policy** (section 3) | What the old hub wrote that never reached the new one is **excluded from the active state and saved to an export** the administrator inspects; never applied, never shown with a secret value | **The maintainer** (#110, 2026-12-14) | Discarding it with no trace (the administrator could not recover a lost change); applying or merging it automatically (a second writer in the same data, and a stale one, against NODE-2 and ENG-5) |
| **Failback trigger** (section 4) | **Always the administrator's confirmation**; keeping the new hub active is a first-class result; the administrator is notified when the hubs are in sync | **The maintainer** (#110, 2026-12-14), and NODE-2 | Automatic failback after a hold-down or a health period (an unstable hub could cause flapping; violates NODE-2) |
| **Failback method** (section 4) | The **atomic switch once caught up**, as the planned replacement of #109 with the roles swapped | **The maintainer** (#110, 2026-12-14) | Gradual migration, node by node (two hubs managing different nodes at once: NODE-2, and it is partition-tolerant operation, in the backlog of #113) |
| **Realignment after the administrator accepts**, the 30-minute health period before the offer, the cap and the content of the export, the handing of the root key to the new active hub (sections 2 to 4) | Proposals of this file | Not decided: marked as open for the maintainer below | Realigning by itself, with no acceptance, is the maintainer's starting hypothesis and is **not** adopted here, for the reason in "Open for the maintainer" |
| **A hub that never returns** (section 6) | Removed with step-up and a typed confirmation, then another node is promoted | This file, from the issue's point 5 | A removal with no confirmation (SEC-4) |

## 1. Fencing on return: how hub 1 knows

The old hub **cannot rely on its own belief**. A hub that has no proof that it is the active hub of the highest term **starts fenced** ([0108, section 5](0108-failure-detection-terms-and-split-brain.md#5-fencing)): read-only, serving no agent as active, with the banner "another hub is active since term N".

- **What it persists:** its last term and role, and a **clean-shutdown marker** written when it stops normally. A marker present and a term equal to the group's is a clean return, but the hub **still asks before it serves**: it does not trust its own record against the others.
- **How it learns the current term:** from the redundant hub (the new active one, which it contacts first, as the maintainer's hypothesis says), from **any node** that connects to it (an agent that holds a higher term refuses it and says so), or through the out-of-band channel ([0112](../out-of-band/0112-out-of-band-channel.md)). A hub with **no way to learn** stays fenced, and says "term not known" (UX-2): temporary unavailability, never two hubs (NODE-2).
- **After a crash or a restore from a backup** the rule is the same and safe: an old backup holds an old term and **cannot claim a newer one**; a hub whose marker is missing starts fenced even if nothing else is known.
- **Isolated while alive** (never stopped): when the network returns it meets a higher term from a node or the other hub and fences itself; until then the agents that reach it refuse it, because they hold the newer term (0108, section 5).

## 2. Realignment

Once the old hub knows it is not the active hub, it **contacts the active hub and re-aligns as its redundant hub** (the maintainer's hypothesis, kept): the role becomes `hub-redundant` of the new hub (T9, then T5 of [0104](../roles/0104-node-roles-and-state-machine.md)), through the pairing of [0107](../trust/0107-cluster-trust-root-and-hub-channel.md) with a **new delegation**, and replication from the active hub catches it up by a **snapshot** ([0106](../standby/0106-replication-change-log-and-snapshot.md)): the old hub's own database is **kept aside, never emptied first** (ENG-5), until the new copy is verified.

**The root key.** After a failover the root key is still on the old hub and the new active hub works on a delegation ([0107, section 3](../trust/0107-cluster-trust-root-and-hub-channel.md#3-cluster-identity-across-a-change-of-the-active-hub)). At realignment the old hub **hands the root key to the new active hub**, sealed and over the channel, **deletes its own copy**, and receives a new delegation as a redundant hub; the new active hub then holds the root and can renew delegations again. The root key is never on two hubs once this is done, and it is written only after the realignment is verified (ENG-5). If the old hub never returns, the new hub stays on its delegation and the answer is the restore of the root from the encrypted backup (0107, section 6). 0107 did not spell out this step; it follows from its rule that the root lives on one hub.

The old hub does this only after the administrator **accepts the realignment** (a confirmation with step-up on the active hub, SEC-4): a hub that returns is not trusted again by itself. Until then it stays fenced.

## 3. The unreplicated tail

Hub 1 may hold changes that never reached hub 2. **Decided (maintainer): they are excluded from the active state, and saved to an export that can be inspected in the dashboard.**

- On realignment the entries of the old hub's change log **after the last sequence the active hub acknowledged** are written to a **read-only export**. They are **never applied**.
- The export is **kept until the administrator removes it**, and shown in the dashboard as a list by table, time and kind of change. **It never shows the value of a secret or typed content** (SEC-12): a sealed column appears as "sealed", and a session or a token as its kind only. Whether the administrator then re-does a change by hand is their decision.
- **Creating, viewing and removing it are audit entries.** Its size is bounded (ENG-6): over the cap it keeps the **earliest** entries, says that it was cut and how much, and the old database kept aside (section 2) remains the complete record.
- **Rejected: discarding the tail** (the issue's other option): a change an administrator or a node made would vanish with no trace. **Rejected: applying or merging it** into the active hub: it was made against data that has since changed, and a merge would be a rule of its own that nobody designed (partition-tolerant operation, in the backlog of [0113](../standby/0113-backlog-and-dependencies.md)).
- If the old hub has **no log** (a restore from a backup, or a log that was cut), the export says "tail not known" and the kept database is the record (UX-2).

## 4. Failback: always the administrator's decision

**Method (maintainer): the atomic switch** of the planned replacement ([0109, section 4](0109-announcing-and-switching-the-active-hub.md#4-the-switch-with-data-planned-replacement)), **with the roles swapped**: the old hub, caught up as a redundant hub, becomes the active hub; the other becomes its redundant hub. It has the same phases (quiesce, final delta and checksum, `term + 1`, announcement) and the same rollback.

- **Never automatic.** NODE-2: failback is always manual. Nothing returns control by itself, ever, so an unstable hub cannot cause a loop; there is no automatic hold-down to tune because there is no automatic action.
- **A health period before the offer** (a proposal, to prevent a bad offer, not an automation): the screen offers the failback only after the returned hub has been caught up and healthy for **30 minutes**; the administrator can still use the manual switch before.
- **Step-up, a confirmation in proportion to the damage and an audit entry** (SEC-4, UX-7), exactly as for any planned switch.
- **Rejected: the gradual migration, node by node.** It makes two hubs manage different subsets of the fleet at the same time: it conflicts with NODE-2 and with the term logic of [0108](0108-failure-detection-terms-and-split-brain.md), and it belongs to the partition-tolerant operation that the maintainer moved to the backlog ([0113](../standby/0113-backlog-and-dependencies.md)). Not an option here.
- **Rejected: automatic failback after a hold-down.** It would also violate NODE-2.

## 5. What the administrator sees and decides

| Phase | What is shown | Notification (0112) | The administrator decides |
|---|---|---|---|
| The old hub is back, fenced | "Hub A is back, fenced: hub B is active since term N" | Yes | Whether to realign it (accept or leave it fenced) |
| Realigning | Progress of the snapshot and the lag | No | Cancel |
| The tail was saved | The export and its size | Yes (once) | Inspect, keep, remove |
| Caught up and healthy | "Hub A is in sync with hub B" | **Yes: the maintainer wants this at once**, with a link to the action | **Fail back, or keep hub B as the active hub** (a first-class result of the same screen) |
| Failed back | The new term, and the old active hub as the redundant one | Yes | Nothing |

Every text is in English and Italian (UX-1), and a state a node did not report is "not known", never "ok" (UX-2).

## 6. A hub that never returns

The administrator **removes it permanently**, from the active hub, with step-up and a **typed confirmation** (SEC-4): it is **removed from the registry** and every node is told, then **another node can be promoted to redundant** ([#105](https://github.com/Stellatinus/Regulus/issues/105)). If it was a redundant hub, its **delegation is revoked** by the statement of 0107 (section 6), and a hub that was removed and comes back is refused by the agents that learned of the revocation and is fenced. A returning hub on **different hardware** is a new redundant hub: it is paired as one, with a clean database. **If the removed hub was the one that held the root key** (the active hub at the failover), the key is on a machine the administrator may no longer control, and a root key cannot be revoked by anything Regulus holds: see "Open for the maintainer". Related: [#652](https://github.com/Stellatinus/Regulus/issues/652) (forgetting a revoked server).

## 7. Scenarios for the harness

The harness of [#1090](https://github.com/Stellatinus/Regulus/issues/1090) ([0108, section 8](0108-failure-detection-terms-and-split-brain.md#8-test-plan)) gets these scenarios. Every one asserts that the old hub **never accepts a write after it learned of a higher term**, that **nothing returns control without the administrator's action**, and that every node ends with the same hub and term.

| Scenario | How the old hub comes back | What must also hold |
|---|---|---|
| **After a clean outage** | Stopped with its shutdown marker written, started again after the failover | It still starts fenced and asks the new hub for the term before it serves; the marker alone changes nothing |
| **After a crash** | Killed with no marker (and, in a variant, in the middle of a write) | It starts fenced; the tail starts after the last sequence the new hub acknowledged |
| **After a restore from a backup** | Its data replaced by an older backup | The old term in the backup cannot claim a newer one; the export says "tail not known" if there is no log (section 3) |
| **After being isolated while alive** | Never stopped: cut off from the new hub and from some agents, still taking writes in the old term, then the network is healed | Agents that hold the higher term refuse it and tell it; it fences itself on the first higher term it sees; what it wrote while isolated is in the export |
| **With no way to learn the term** | It cannot reach the new hub, a node or the out-of-band channel | It stays fenced and says "term not known" |
| **Failback that fails at each phase** | Failure injected in the quiesce, the final delta, the checksum, the term write and the announcement | Before the term is raised the old hub resumes unchanged; after it the old active hub is fenced; there is never a moment with two active hubs |
| **Failback and keep** | Both outcomes of the same screen | The notification is sent once when the hubs are in sync; "keep" changes nothing |

## Open for the maintainer

The maintainer's hypothesis has the old hub re-align by itself. This file asks for an **administrator's acceptance** first, because the old hub was replaced and pairing a hub is a sensitive action (SEC-4, 0107). It is not the failback, which stays manual either way. If the realignment should be automatic, say so, and the pairing rule of 0107 changes with it.

**The removed hub held the root key.** 0107 puts the root on the active hub and says that a compromised active hub is out of scope. After a failover the old hub still holds it, and if that machine is lost for good the group has two choices: the root restored from the encrypted backup onto the new hub (0107, section 6), which does **not** make the lost copy harmless, or a **new CA**, which is a new group and a guided re-enrolment (0109, section 6). Which one the guide recommends, and whether the failover should **move the root key to the new hub** as soon as the old hub is reachable, is a question for the maintainer.

## Implementation issues

[#1097](https://github.com/Stellatinus/Regulus/issues/1097) the return, fenced; [#1098](https://github.com/Stellatinus/Regulus/issues/1098) the unreplicated tail; [#1099](https://github.com/Stellatinus/Regulus/issues/1099) failback and the notification; [#1100](https://github.com/Stellatinus/Regulus/issues/1100) a hub that never returns. Existing: [#1089](https://github.com/Stellatinus/Regulus/issues/1089) fencing, [#1090](https://github.com/Stellatinus/Regulus/issues/1090) the harness.

## Not verified

Everything here is design. The return of a hub has run on no machine, the harness does not exist yet (#1090), and the 30-minute health period is a proposal. A real-machine check of the return is part of the "Backup node and switching" list of [verified-systems.md](../../../verified-systems.md#complete) and the downtime of the switch that failback uses is [#1096](https://github.com/Stellatinus/Regulus/issues/1096).
