# Agent behaviour without a hub, and workloads on hubs (#111)

- **Status:** decided
- **Issues:** #111
- **Date:** 2026-12-15 (approved by the maintainer 2026-12-14)
- **Principles:** NODE-1, NODE-2, NODE-3, NODE-8, SEC-10, ECO-2, ECO-3, ECO-4, UPD-1, UPD-7, UPD-8, UX-1, UX-2, UX-3, ENG-2, ENG-6

The maintainer approved three answers on 2026-12-14 (comment on #111): the agent buffers metrics in a **bounded ring** while the hub is away; a module is allowed on a pure hub by a **`pure_hub_allowed` declaration in its manifest**, with resource limits and replication of its configuration; the `pure_hub` attribute **may change on an installed hub, but never to pure while workloads are still there**, and the administrator is told which ones to move (#986). This file records them, adds the inventory and the reconnection rules, and says what is not yet known. The inventory is proposed; each row says where it comes from. Guide: [hub-redundancy.md, section 9](../../../hub-redundancy.md#9-agents-without-a-hub-and-workloads-on-hubs-111).

## Part 1: the agent without a hub

### What keeps working

The agent never stops what is installed on its node: containers and services run on; a node that loses its hub loses only the functions that need one (maintainer, #103, point 9). The local console (`regulus console`, the Unix socket) and `regulus status` still work. Agents reconnect by themselves and nothing blocks on an offline node (NODE-8).

### Inventory of the functions that need a hub

| Function | Without a hub | Source |
|---|---|---|
| Dashboard, API, login, sessions | Gone: they are the hub. The redundant hub, if there is one and the failover rule allows it, serves them ([standby UI](../standby/0101-standby-hub-umbrella.md#6-scope-what-an-idle-redundant-hub-does-and-shows)) | the definition of the hub |
| Metrics | Collection goes on into a **bounded ring** and is sent again when a hub that offers a replay window is back: at most **360 reports and 512 KiB**, one hour at the default interval; what does not fit is dropped (the live chart shows the gap) | decided in [#334](../../fleet/agents/0334-replaying-reports-outage.md); the maintainer's answer on #111 confirms it. The oldest-report eviction contradicts ENG-6 and is tracked in #1041 |
| Enrolling new agents, issuing and renewing certificates | Not possible, except on a redundant hub that took over and holds a valid delegation ([#107](../trust/0107-cluster-trust-root-and-hub-channel.md)). Existing agent certificates last 5 years and renew in the last 365 days, so only an outage of about a year matters | `internal/pki`, #128 |
| Updates | **Nothing is updated.** The hub sends `ApplyUpdate`; an agent never updates itself without one, and Regulus never changes a machine unattended. Answer to the question of the issue: **no unattended self-update, ever** | UPD-7, UPD-8; `docs/updates.md` |
| Privileged actions, terminal and SSH access, power and wake-on-LAN, app lifecycle | Gone: they are commands of the hub. The root helper keeps its own limits and the hub cannot widen them | ARCH-3, ARCH-4, SEC-2 |
| Plugins | Run on hubs only; nothing on an agent depends on them (the agent-side runtime goes with #566 and #1060) | ECO-2 |
| Alerts | Not evaluated: a dead hub raises none. The out-of-band channel (#112) is the answer | `docs/alerts.md` |
| Server inventory (#62), audit log | The hub holds them. What the agent collected is reported again in full when it reconnects; it is not replayed. A local action taken on the node while the hub is away is logged on the node; sending it to the audit log afterwards is **not designed** (open, below) | proposal |
| Containers and services on the node | **Keep running** | maintainer, #103 |

### Reconnection

- The agent has an **ordered list of hub addresses** (#103, #108, #109), sent by the hub and kept in the node's state record ([roles](../roles/0104-node-roles-and-state-machine.md#persistence)). When it switches is the rule of #108 (an unreachable hub for a set time). The agent's reconnection loop and its back-off keep the numbers they have today.
- **A hub with a lower term than the agent knows is refused**, logged, and shown on the node; the agent goes on trying the list. **A hub with a higher term is followed** only after the signed statement is verified against the pinned root ([#107](../trust/0107-cluster-trust-root-and-hub-channel.md#5-announcing-a-hub-change-and-the-promotion-token)). **The same term with another hub id is refused** and shown as a conflict. An agent that cannot check terms does not follow at all ([#107, "Agents that cannot follow"](../trust/0107-cluster-trust-root-and-hub-channel.md#2-agents-that-cannot-follow)).
- **Local indication:** `regulus status` (`--json`, `--plain`) and the TUI show "no hub since …", the last term and the hub list, in English and Italian. What was never received is "not known" (UX-2). Add-only fields (UPD-4).
- **Certificates in a long outage:** see the inventory; an agent certificate or a delegation that ends during an outage is the one case where an agent cannot come back by itself, and the node says why.

## Part 2: workloads on hubs

### Pure hub

NODE-1: a pure hub hosts **no user workloads**, only core infrastructure modules, and **keeps its built-in agent** with the minimal units it needs (#1021). It can always be made a full hub.

- **Enforcement is in the hub**, not in the interface (SEC-10). Installing or starting an app, a container or a plugin on a pure hub is refused with a stable code and arguments, worded by the interface in both languages (UX-1) and with a reason (UX-3). The container runtime is Docker with Compose (ECO-3); on a pure hub no app is placed.
- **How a module is allowed.** The plugin manifest gets an optional key **`pure_hub_allowed`** (boolean, default false). It is a **request, not a grant**: a plugin declares what it needs and an administrator approves it, per plugin, on that hub (ECO-4). The one validator of manifests, in Regulus (ECO-1), checks it; older readers ignore an unknown key (UPD-4). The maintainer called it a capability in the manifest: it is a key of its own and not an entry of `provides` (those name what a plugin offers to others, [manifest.md](../../../plugins/manifest.md)); if he wants it among `permissions`, only its place changes. Candidates the maintainer expects: nginx and Tailscale as exit node.
- **Resource limits.** Today a plugin has **no limit** beyond its own process (`docs/plugins/runtime.md`, "No resource limits"), so a limit is new work: the manifest declares a memory ceiling for a pure hub and the supervisor enforces it. A kernel limit is a privileged operation, so it needs one more **closed** operation of the root helper, with fixed arguments (ARCH-3, ARCH-4); its design is part of [#1076](https://github.com/Stellatinus/Regulus/issues/1076).
- **Replication.** The configuration of a module on a pure hub is replicated to the redundant hub (#106: plugin configuration is in the approved set), which must itself be a pure hub (NODE-1).
- **Switching.** On an installed hub the attribute can change (T10 of [the role table](../roles/0104-node-roles-and-state-machine.md#the-transitions)). **To pure is refused while workloads exist**, and the answer lists which ones and which nodes they could move to; moving them without losing data is #986. **To full is always allowed.**

### A hub that is not pure

Workloads may be placed on it. The interface **warns explicitly** where one is placed, and shows a **hosted on hub** marker on the workload and on the hub: if this hub fails those workloads stop, because they are not redundant, and the redundant hub does not have them. Administrators always see it (UX-3). Redundancy of a single container is not now (#113). [#1077](https://github.com/Stellatinus/Regulus/issues/1077).

### Small machines

The floor is a Raspberry Pi Zero 2 W and every feature is designed to run there (ARCH-8); a pure hub is what that machine is for. **The minimum is not stated, because it was not measured** (ENG-2): [`docs/footprint.md`](../../../footprint.md) has the cost of nodes on one amd64 machine and says nothing ran on ARM. The measurement is a `[Test]` issue, [#1080](https://github.com/Stellatinus/Regulus/issues/1080); the "measured small-machine numbers" of the **Done when** of #111 wait for it.

## Rejected

- A self-updating agent when the hub is gone (UPD-7, UPD-8: no unattended disruption; a hub that is not there cannot order a rollout in waves).
- A buffer of every kind of report: unbounded or large buffers on a node that may be a Pi (ENG-6). Only metrics are buffered.
- A silent refusal on a pure hub, or a refusal only in the interface (SEC-10).
- Allowing a plugin on a pure hub because its manifest says so, with no approval (ECO-4).

## Implementation issues

[#1076](https://github.com/Stellatinus/Regulus/issues/1076) pure-hub enforcement, the manifest key and the limits; [#1077](https://github.com/Stellatinus/Regulus/issues/1077) the warning and the marker; [#1078](https://github.com/Stellatinus/Regulus/issues/1078) "no hub since", the hub list and the reconnection rules; [#1080](https://github.com/Stellatinus/Regulus/issues/1080) the measurement on a Pi. Existing: #1021, #986, #1041, #1060.

## Open

- Whether the log of local actions taken without a hub is sent to the audit log on reconnection (SEC-12: audit what was done). Not designed; it needs the maintainer.
- The memory ceiling of a module on a pure hub, and the supported minimum of a pure hub: both wait for the measurement.
