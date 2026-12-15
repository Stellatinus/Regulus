# A pure hub keeps its built-in agent, with the minimal units it needs (#1021)

- **Status:** decided (the rule: maintainer, 2026-12-14); the list of units below is a proposal for the maintainer to confirm
- **Issues:** #1021, #104, #604
- **Date:** 2026-12-15
- **Principles:** NODE-1, NODE-3, SEC-1, SEC-2, UPD-1, UPD-2, UPD-6, ECO-3, ARCH-8, ENG-1
- **Replaces:** the sentence "built-in agent disabled" of the 2026-12-13 comment on #104, and the reading of #604 that the built-in agent is kept only as a Wake-on-LAN sender (two decisions disagreed on whether a pure hub runs its built-in agent)

Maintainer, 2026-12-14: **a pure hub has its built-in agent**, with the minimal units it needs for its work and most internal features off by default; no user workloads; it can always be turned into a full hub. This file settles the contradiction in one place; the role model is [0104](0104-node-roles-and-state-machine.md), the workload rule is [0111](../degraded/0111-agent-without-hub-and-workloads-on-hubs.md#pure-hub), and the guide is [hub-redundancy.md](../../../hub-redundancy.md#2-roles-and-transitions-104).

## What it means

- **The built-in agent (agent id `local`) is part of every hub**, pure or not. A pure hub is a hub with the attribute `pure_hub` (NODE-1), not a hub without an agent. `builtin_agent: false` stays what it is today (a hub whose own server is not managed), and it is **not** the way to make a hub pure.
- **"Units"** here means the features and helper units of the node (the list below), not workloads. A pure hub runs **the units it needs** and has the others **off by default**: off means the hub refuses the request with a stable code and a reason the interface words (SEC-10, UX-3), and an administrator can turn a unit on where this is allowed (SEC-1). Nothing is deleted.
- **No user workloads** (apps, containers, plugins that are not allowed by `pure_hub_allowed`, [0111](../degraded/0111-agent-without-hub-and-workloads-on-hubs.md#pure-hub)).
- **It can always be turned into a full hub** (T10 of [0104](0104-node-roles-and-state-machine.md#the-transitions)): turning the attribute off asks for nothing and changes nothing else.

## The units of a pure hub

Proposed by this pull request from what exists in `packaging/` and from the designs; **the maintainer confirms or edits the list**. Nothing in it is built: the pure hub itself is [#1076](https://github.com/Stellatinus/Regulus/issues/1076).

| Unit | On a pure hub | Why |
|---|---|---|
| The hub, with its built-in agent (heartbeat and metrics of the hub's own machine: facts only, NODE-3) | **kept** | the machine is managed like the others, and the hub has a place to ask for what it needs |
| Update of Regulus (`regulus-update.*`, `regulus-update-confirm`, `regulus-update-recover`) and `regulus host-sync` | **kept** | an installation is brought up to date from Regulus, never reinstalled (UPD-1) |
| Wake-on-LAN sender (the use of #604: the hub wakes nodes; not built) | **kept** (when it exists) | it is the work a small always-on hub is for |
| System packages (`regulus-apt.*`, apt update and upgrade) | off | system packages stay a manual choice (UPD-8); an administrator can turn it on |
| Restart and shut down of the machine (`regulus-power.*`) | off | needs the node's local opt-in anyway (SEC-2) |
| Disk health (`regulus-smart.*`) | off | read only, turned on by the administrator, local opt-in (SEC-2) |
| Apps and Docker (`regulus-apps.*`) | off, and refused | a pure hub has no user workloads (ECO-3) |
| Plugins (`regulus-plugin-apply.*`) | off, except a plugin the administrator approved with `pure_hub_allowed` | [0111](../degraded/0111-agent-without-hub-and-workloads-on-hubs.md#pure-hub) |
| Node access (SSH terminal, file browser) | off | needs the node's local opt-in (SEC-2); the page of the hub warns that this machine is the most valuable one |
| Collections that are privacy-sensitive (inventory, security posture) | off | off by default everywhere (SEC-13) |

## What an existing installation gets, and an older agent

- **Nothing changes by itself (UPD-6).** `pure_hub` is an attribute in the hub registry that starts false; no installation becomes pure by an update, and no unit an administrator turned on is stopped, replaced or disabled by `host-sync`. When an administrator makes a hub pure, the hub stops offering the listed features and refuses their commands; `host-sync` leaves the systemd units as the administrator had them.
- **Switching to pure while `builtin_agent: false`** is refused with a stable code and the reason; the administrator turns the built-in agent on first, as a step of its own (setting, step-up). Regulus never turns it on behind the administrator's back.
- **Old peers (UPD-2).** The attribute and any new field are add-only; an older hub or agent that does not report `pure_hub` is shown as "not reported", never as full or pure; an older redundant hub is not offered a pure hub's replication (the pre-flight of a migration names it).
- **Verification.** What needs a real machine (a Raspberry Pi class hub, the units really off) is [#1080](https://github.com/Stellatinus/Regulus/issues/1080) and the `[Test]` issues of #1076; nothing here has run on a real system (ENG-1).

## Rejected

- A pure hub with the built-in agent disabled (the 2026-12-13 comment on #104): the hub could not manage or update its own machine, and it contradicted NODE-1.
- Keeping the built-in agent only as a Wake-on-LAN sender (#604): it makes the agent a special case of one function; the rule is the same for every unit.
- A separate role or node type `pure-hub` (NODE-1: it is an attribute of the hub roles).
