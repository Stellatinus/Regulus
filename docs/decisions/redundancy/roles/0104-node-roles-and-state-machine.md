# Node roles and the role state machine (#104)

- **Status:** decided
- **Issues:** #104
- **Date:** 2026-12-15 (the model approved by the maintainer 2026-12-13)
- **Principles:** NODE-1, NODE-2, NODE-3, NODE-6, ARCH-7, ENG-5, UPD-2, UPD-4, UX-2

The maintainer approved the model on 2026-12-13 (comment on #104) and put its invariants into the principles on 2026-12-14 (NODE-1, NODE-2). This file records the model, the table of transitions, the persistence and the visibility. The table of transitions is new text, drafted from the transitions the issue lists; **it is this file's draft and the maintainer has not validated it line by line** (the model, the roles and the invariants are the maintainer's). Nothing here exists in the code: today the role is the subcommand (`regulus hub`, `regulus agent`) and a file (`/etc/regulus/role`) that only says how the machine was installed. Guide: [hub-redundancy.md, section 2](../../../hub-redundancy.md#2-roles-and-transitions-104).

## The model

- **Role** is exclusive: `agent`, `hub`, `hub-redundant`. A node never has two (NODE-1). `hub` always means the *active* hub of the current term.
- **`candidate`** is a transient state of an `agent` (an agent that asked to be promoted and waits for the administrator), not a fourth role. It is valid only on a node whose role is `agent`.
- **`pure_hub`** is a boolean attribute of the two hub roles and of nothing else (NODE-1). A pure hub **keeps its built-in agent** with the minimal units it needs and has no user workloads; see [the pure-hub rule](../degraded/0111-agent-without-hub-and-workloads-on-hubs.md#part-2-workloads-on-hubs). This **replaces** the sentence "built-in agent disabled (`--builtin-agent=false`)" of the 2026-12-13 comment, which the maintainer corrected on 2026-12-14 (NODE-1, [#1021](1021-pure-hub-keeps-its-built-in-agent-with-minimal-units.md)).
- **Capability flags, not booleans.** Each role is a row of a table in one place in the code, with flags such as *serves agents*, *writes state*, *replicates from another hub*, *may host workloads*. Code asks the flag, never the role name, so a future role (a backup node, #113) is a new row. **Rejected:** unrelated booleans (`is_hub`, `is_standby`, `is_candidate`), which allow combinations that mean nothing and need a rewrite for every role; a separate role `pure-hub`, which doubles the hub roles and the transitions between them.

## The transitions

Every transition has three steps: **prepare** (checks and work that change nothing anyone sees), **commit** (one atomic write of the new role and, where it applies, the new term), **announce** (idempotent, repeated until acknowledged). A refused or aborted transition changes nothing, and after the commit a transition only goes forward (ENG-5). Every transition needs the term it is made in; one with a stale term is refused (NODE-2). A transition that gives lasting access, changes what others may do or destroys data needs the permission, the step-up, the confirmation and the audit entry of SEC-4.

| # | From → to | Who triggers it | Preconditions | Persisted | Announced to | How it is undone |
|---|---|---|---|---|---|---|
| T1 | `agent` → `candidate` | The administrator on the node (console: `regulus promote request`, name proposed in #105) | Role is `agent`; the node's own setting allows it (see #105); no request pending | On the node: the request, the hash of the one-time token, its expiry (at most 6 hours) | Nobody until the token is entered on the active hub | T2 |
| T2 | `candidate` → `agent` | Timeout; cancel on the node; cancel or refusal on the active hub | Request pending | The request is removed on the node and in the hub registry | The hub registry; the node | New request (T1) |
| T3 | `candidate` → `hub-redundant` | The administrator on the active hub, after the token, with step-up | The hub's registry holds the candidate; same release series; the pure-hub rule holds; [trust](../trust/0107-cluster-trust-root-and-hub-channel.md) pairing done | Role in the hub registry (replicated), then on the node | Every agent: the new ordered hub list (the term does not change) | T8 |
| T4 | `candidate` → `hub` (replace the active hub) | The administrator, on the active hub **and** on the candidate (#977, mutual approval) | The fate of the old hub is chosen first (T5 or T6); data transferred or clean start chosen; the new hub is caught up | The term is raised (`term + 1`) in the same atomic write as the new role | **Every node**, by the signed statement of #107 | Before the term is raised: abort, nothing changed. After: a new replace, which is T7 or T4 the other way |
| T5 | `hub` → `hub-redundant` (replaced) | Part of T4, after the commit | The new hub holds the new term | New role in the registry of the new hub | The agents, by the new hub | T7 (manual) |
| T6 | `hub` → `agent` (replaced or demoted) | The administrator on the active hub (demotion), or part of T4 | There is another active hub or the node is replaced by T4; **the last active hub is never demoted** | The hub state is wiped, the role becomes `agent` (the program stays installed); the workloads of the machine are not touched | The hub registry; the agents | The node joins as a new agent or is promoted again (T1) |
| T7 | `hub-redundant` → `hub` | **Automatic failover** by the rule of #108 (a majority is reachable), or the manual override (dashboard of the redundant hub, console, or the out-of-band channel of #112) | The term is raised first, in one atomic write, before the node serves anything | New role and term on the node | Every agent that can be reached, by the signed statement | The old hub does not take control back by itself; the administrator decides (T5, failback, #110) |
| T8 | `hub-redundant` → `agent` | The administrator on the active hub | Replication is stopped first | The replicated copy of the hub's data and secrets is wiped; its delegation is revoked ([#107](../trust/0107-cluster-trust-root-and-hub-channel.md)) | The hub registry | T1 and T3 again |
| T9 | old `hub` returning after a failover | It happens by itself when the machine comes back | It learns, from its own state or from the first hub or agent it meets, a higher term | It **stops writing** (NODE-2) and starts read-only; the administrator then chooses T5 (it becomes redundant of the new hub) or T6 | The new active hub | Failback is always manual and is the work of #110 |
| T10 | `pure_hub` on or off | The administrator on the hub | Off to on: no workload on the hub (otherwise refused, with the list); a redundant hub of a pure hub must be a pure hub, so the change is refused until it holds | The attribute in the registry and on the node | The redundant hub, the hub registry | The other direction; on to off is always allowed |

T9 is only the entry of #110. The rest of the return is not decided here.

## Invariants

All four are in the principles (NODE-1, NODE-2) and tested as table tests:

1. At most one active hub per term.
2. A node has exactly one role at a time.
3. The redundant hub of a pure hub is a pure hub.
4. A transition with a stale term is always refused; a hub that learns of a higher term stops writing.

One more follows from the table: **a group always has an active hub**, so the last one is never demoted (T6).

## Persistence

**Where each fact lives** follows ARCH-7 and NODE-3: the hub registry decides what a node is, and a node never infers it from a local file.

| Fact | Authority | On the node |
|---|---|---|
| The role and `pure_hub` of every node | The hub registry, in the hub database; replicated to the redundant hub (NODE-6) | What the hub last said, as a cache and for "last known" (UX-2). The old role file stays what it is, packaging: "installed as" (#1015) |
| The current term | The active hub's database | **The highest term the node itself has seen.** This one is the node's own memory, because its job is to refuse what is older, even from a hub whose database says otherwise |
| The ordered list of hub addresses | The hub registry | The last list the hub sent |
| A transition in progress | The node that runs it | The journal |

- **The node's state record** is one small JSON file in the node's data directory, written atomically (a temporary file, `fsync`, rename, `fsync` of the directory) and holding the last role told, `pure_hub`, the highest term seen, the hub list and the journal. It is **mirrored in the hub database** for every node the hub knows. A reader ignores fields it does not know and a new field has a default in code (UPD-4); an older program ignores the file.
- **A crash in the middle of a transition.** The journal entry (`transition`, `from`, `to`, `term`, `step`) is written before the work. On start: a step before the commit is undone, a step after it is completed; both are idempotent. This is ENG-5: check first, change second, an interrupted transition never leaves a node between two roles. **Rejected:** keeping the term only in the hub database (a hub that lost its database would accept an old term again); keeping the role only in a local file (a copy that drifts from the registry, NODE-3); a role flag in a certificate (SEC-3).
- **The hub itself** has no hub above it: its own role and term are in its database and in the state record, which restore from a backup with the database.

## Visibility

- **`regulus status [--json|--plain]`**: add-only fields `role`, `pure_hub`, `term`, `candidate` (with its expiry) and the ordered hub list. A value the node has not received is shown as "not known", never as a default (UX-2).
- **The TUI**, Status section: the same lines, in English and Italian (UX-1).
- **The dashboard**: the role column of the Nodes list (#429) gets the value `hub-redundant`, shown with the maintainer's word "Secondary hub" (#1023), and a pure-hub marker; a component with variants, not a new look (UX-4).
- **The API**: `role` already exists on `GET /api/agents`; the new value and the new fields (`pure_hub`, `term`) are added to `/api/openapi.yaml`, add-only; a client shows a value it does not know as it is (UPD-4).
- **The protocol** (`proto/`): `Welcome` gets add-only fields for the role, the term and the hub list; the hub sends them only to an agent that reported that it understands them, so an older agent keeps working and the hub shows its role as "not reported" (UPD-2).

## Implementation issues

[#1069](https://github.com/Stellatinus/Regulus/issues/1069) role table, state record and journal; [#1070](https://github.com/Stellatinus/Regulus/issues/1070) status, TUI, list and API; [#1071](https://github.com/Stellatinus/Regulus/issues/1071) the protocol fields. Existing: [#1015](https://github.com/Stellatinus/Regulus/issues/1015) (the role comes from the registry), [#1021](https://github.com/Stellatinus/Regulus/issues/1021) (the pure hub keeps its built-in agent).

## Open for the maintainer

The split of the term (the node's own memory) from the other facts (the registry decides) is this file's reading of NODE-3 together with the 2026-12-13 comment ("a local state file, mirrored in the hub database"). If NODE-3 is meant to cover the term too, the node cannot protect itself from a hub with a lost database; say so and this file changes.
