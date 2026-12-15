# Changing a node's type, and migration by replacement (#171)

- **Status:** decided
- **Issues:** #171
- **Date:** 2026-12-15 (approved by the maintainer 2026-12-13)
- **Principles:** NODE-1, NODE-2, NODE-3, NODE-8, ARCH-5, ARCH-6, SEC-2, SEC-4, SEC-12, ECO-3, ECO-5, UX-2, UX-7, ENG-1, ENG-5, ENG-6

The maintainer approved the proposal on 2026-12-13 (comment on #171):

- **In place or by migration.** A change of **stateless** capabilities happens **in place**. A node that holds **persistent or critical data** (a backup node, a hub or redundant hub, a node with app volumes) changes by **migration by replacement**: enroll a new node, copy the data and verify the checksums, switch over atomically, retire the old node.
- **After the switchover** the old node stays in a **`retired/standby`** state until the administrator explicitly confirms the final revocation, so a rollback is possible at once.
- **Safety guard on `backup-storage`:** removing it from a node that still holds backups is **blocked**. Either the backups are migrated to another node first, or the administrator gives an explicit *delete data* confirmation with step-up re-authentication.

This page is the capability and data side. The **operation** of changing a type (the one operation in the hub, the API, the command line, the node's consent) is [#164](0164-changing-node-s-type-guided-installation.md); a change of **role** (agent to redundant hub, replacing the active hub) is the promotion flow (#105) and the planned switch ([#109](../../redundancy/failover/0109-announcing-and-switching-the-active-hub.md)). Nothing here is built: the backup node itself is backlog ([#166](0166-backup-node-through-hub-ciphertext-only.md)), and the type change of #164 is a proposal page, so every implementation issue below waits for them (ENG-3).

## 1. What changes in place, and what needs a migration

| Change | In place or migration | Why |
|---|---|---|
| Turn `relay` / `authentication` (access gateway) on or off | **in place** | a gateway holds no secrets and no data (#161); turning it off closes the listener |
| Turn `workloads` on a node that has none | **in place** | nothing to move |
| Turn `workloads` off on a node that has workloads | **refused** (`has_workloads`) until they are moved or stopped; their data is [#986](https://github.com/Stellatinus/Regulus/issues/986) | a type change never stops a workload silently (#164) |
| Turn `backup-storage` on | **in place** | the directory is empty |
| Turn `backup-storage` off on a node **with no backups** | **in place** | nothing to move |
| Turn `backup-storage` off on a node **with backups** | **blocked** (`holds_backups`): migrate first, or *delete data* with step-up and a typed confirmation of the node name | the guard approved above; it stays true for the dashboard, the console and the API alike (ARCH-6) |
| A node that has an app's **volumes** becomes another type | **migration** | the volumes are the node's own data; definitions are replicated and volumes never are (ECO-3, epic #103 decision 8) |
| Backup node to **another node** | **migration** | the backups must go somewhere |
| Hub or redundant hub to another node | **not this page**: #105 and #109 | a role, with a term (NODE-2) |

A capability can be on a node only if the node allows it (the two keys, SEC-2); a migration never turns a node's consent on for it: the target node must already allow the capability it is given, or the migration cannot start (`not_allowed`, as in #164).

## 2. Migration by replacement

**The operation lives in the hub** and the dashboard, the console and the command line call it (ARCH-6). Starting a migration needs its own permission, **`servers.migrate`** (admin by default, a proposal like `servers.assign` of #164) and **step-up** (SEC-4: it moves data and changes what a node may hold). One migration at a time per source node (ENG-6).

States, each shown with real numbers (UX-2: counters of files and bytes, "not known" while unknown):

| State | What happens | If it stops here |
|---|---|---|
| **planned** | the administrator picks the source, an **already enrolled** target node that allows the capability, and what moves; the hub shows the checks it made (space on the target, the target's allowed set, the source's data size) and `dry_run` shows them without starting | nothing was changed |
| **copying** | the target's data goes into a **staging directory** of its own; the source keeps serving and is **never written** by the migration (ENG-5); the data moves **through the hub**, streamed in chunks, never held whole in the hub's memory, because nodes cannot reach each other (ARCH-5, #166) | the staging directory is deleted; the source is as it was |
| **verifying** | a SHA-256 for every file, and a hash of the list of files, is compared between source and target, and the hub's own record of what the source holds is compared with it; files that arrived since the copy began are copied again (a **final delta**), until the lists match | as above |
| **ready** | everything verified; the administrator confirms the switchover (step-up) | as above; the staging copy waits, and is deleted on *cancel* |
| **switched** | one transaction of the hub moves the **assignments** (the backup destinations, the grants) from the old node to the new one and gives the target its capability; from now on new data goes to the new node. This is the single point of no return for the *assignments*, and it is reversible (below) | see below |
| **retired** | the old node loses the capability and keeps its data **read-only**, listed as a restore source; it is in the **`retired/standby`** state of the maintainer's decision | rollback is possible |
| **finalized** | the administrator confirms the **final revocation** (step-up, typed name): the old node's credentials and grants are revoked and removed as in #164; **its data is not deleted by this**: deleting it is a separate, explicit *delete data* confirmation (SEC-4, ECO-5) | irreversible by design |

**Rules.**

- **Check, then change** (ENG-5): every check runs before the first byte moves, and again just before *switched*. A refused step changes nothing. **The target is never emptied:** a target must have no data of that type, or the migration is refused (`target_not_empty`); it never merges into what is there.
- **An interrupted migration before *switched* is undone, not retried:** the staging copy is deleted and the migration is marked `failed` with a reason; the source never changed. Starting again is a new migration. A pause is not an interruption: if either node goes offline the migration **waits** (NODE-8: nothing is sent to a node that is not connected) and resumes by the lists of checksums, and after a time limit, a setting with a default of 24 hours, it fails as above.
- **No gap in the protection.** Until *switched* new backups go to the source, so protection never lapses; the final delta brings the target up to date; the first backup after *switched* goes to the new node. A server whose only backup target is the source never has a moment with none.
- **Never two active hubs** (#108): a hub is not migrated here.
- **Rollback.** From *switched* and *retired* the administrator can **roll back**: the assignments return to the old node, whose data is intact up to the switchover. Whatever the new node received since stays on the new node, listed as a restore source, and is **not** deleted; nothing is lost. After *finalized* there is no rollback.
- **Bounded** (ENG-6): the bandwidth of a migration has a limit (a setting), the number of files in a list has a cap, and when something is cut the answer says so.

**Audit** (SEC-12: what was done, never the contents): `node_migration_planned`, `_started`, `_verified`, `_switched`, `_rolled_back`, `_finalized`, `_failed` and `_cancelled`, each with the source and target ids, the capability and the counts; never file names or values.

## 3. What each type holds, and what is moved, rebuilt or dropped

| Type | What it holds | Moved | Rebuilt | Dropped |
|---|---|---|---|---|
| **Backup node** (#166) | ciphertext only: the hub's `age` archives and restic repositories, as files | all of it, as opaque files, checked by SHA-256; the keys stay with the hub, so the new node needs none | the quota and the free-space report | nothing, until *delete data* |
| **Redundant hub** (#106) | a **copy** of the hub's data | **nothing**: a copy is not migrated; a new redundant hub is promoted (#105) and replicated from the active hub, then the old one is demoted | the replica | the old replica, after the demotion (a copy) |
| **Active hub** | the data | not this page: the planned switch (#109, #977) | | |
| **Node with workloads** | definitions in the hub; volumes on the node | **definitions** are re-created on the new node from the hub; **volumes** follow #986 (zero-data-loss workload migration) | the container runtime state | the old node's containers, only after the administrator confirms and the data is verified |
| **Access gateway** (#161) | nothing | nothing | the listener and its certificates are issued again for the new node | the old node's relay state |
| **Firewall node** (#284) | kernel rules, which the hub's rule sets render | nothing | the rule sets are re-rendered and loaded on the new node, with the revert timer of the node itself | the old rules, when the old node is retired |

## 4. What the dashboard and the console show

On the node's window and in the console (the same operation, ARCH-6): the state of the migration among the seven above, the counters of files and bytes (or "not known"), the verification result, which node is the source and which the target, what is read-only on the old node, and **one button for the next step** with its confirmation in proportion to the damage (UX-7): start and switchover need step-up; *finalize* needs the typed name of the old node; *delete data* needs the typed name and step-up. Unavailable steps are shown with the reason (`holds_backups`, `target_not_empty`, `not_allowed`, `agent_too_old`), as in #164. The reason codes are add-only (UPD-4).

## 5. Revoking the old node

After *finalized* the credentials and grants of the old node are revoked and removed as for any node (#164). While it is *retired* its certificate still works so that rollback is immediate, but it holds **no** capability that reaches into other nodes (SEC-2: the effective set is granted ∩ allowed, and nothing is granted).

## What is not decided here

- The names of the permission and the audit events are proposals of this page, in the style of #164.
- The size of the transfer window and the bandwidth default are not measured (ENG-2).
- Moving a workload's volumes is #986; a redundant hub's migration is #105.

## Implementation issues (backlog; each after the backup node and the type change exist)

[#1132](https://github.com/Stellatinus/Regulus/issues/1132) the migration operation, its states and audit events; [#1133](https://github.com/Stellatinus/Regulus/issues/1133) the streamed copy through the hub with the checksums and the final delta; [#1134](https://github.com/Stellatinus/Regulus/issues/1134) the `retired/standby` state, rollback and final revocation; [#1135](https://github.com/Stellatinus/Regulus/issues/1135) the `holds_backups` guard on removing `backup-storage`; [#1136](https://github.com/Stellatinus/Regulus/issues/1136) the dashboard and console screens (English and Italian); [#1137](https://github.com/Stellatinus/Regulus/issues/1137) `[Test]` on two real nodes.

Everything above is design. No migration has run, and nothing was verified on a real machine (ENG-1).
