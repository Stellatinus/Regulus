# Commands from the hub to a node, and restarting the hub's server (#481)

One way for the hub to send an action to a node: a request with an id, a quick yes or no, optional progress, one final result, and a deadline. On top of it, restarting or shutting down a node needs two keys: the hub's permission **and** the node's own consent.

**Status:** the command envelope and the two-key rule for power actions were approved by the maintainer on 2026-12-13 (comment on #481). **Nothing described here as new is built yet**; what exists today is the restart and shut down flow of #705 and #452 ([node-power.md](node-power.md)). The decision is [0481-command-envelope-and-restart-node](decisions/node-ops/power/0481-command-envelope-and-restart-node.md).

## 1. What exists today

`Restart` and `Shut down` are in the node window for holders of `servers.power` ([node-power.md](node-power.md)): confirmation, step-up, one server restarting at a time, the hub's own server last, a typed node name for shut down, the "planned stop" kept in the database (`node_power`, #706), audit `node_restart_requested`, `node_shutdown_requested`, `node_power_result`, `node_power_denied`, and disabled reasons `no_helper`, `agent_too_old`, `update_only`, `disabled`, `busy`, `update_running`, `another_restart`, `hub_last`.

What is missing and this design adds:

- No common envelope: each action family carries its own result and has no immediate acceptance, no progress and no common deadline.
- The node has **no local consent** for `privileged-actions`: the hub's permission alone is enough to ask for a restart (the principles require two keys, SEC-2).
- The hub's own server asks a checkbox, not the typed node name; the planned stop survives a hub restart (#706), but the outcome of the request is not recorded after one.
- The console's Ping is not yet defined as a real measurement (it becomes the link quality probe of [link-quality.md](link-quality.md), #478).

## 2. The command envelope

Every hub → agent action uses one envelope over the **existing hub → agent gRPC stream** (ARCH-5: no new inbound port):

```
CommandRequest  { request_id, kind, args, deadline }
  → ack        accepted | refused { code, args }        at once
  [→ progress  optional, at most one per second]
  → result     success | failed { code, args }, output   once
```

- **Request id:** a fresh random id per command; the agent deduplicates by id for the life of the connection (and for a short window after), so a retried or duplicated request runs at most once.
- **Wire protocol stays add-only** ([versioning.md](versioning.md), UPD-2): the messages on the wire remain `Command` and `CommandResult` of the update contract; ack, progress and the explicit refusal code are added as **new oneof fields using unused field numbers** (the reserved numbers stay reserved). No existing field or message changes meaning. An older hub ignores the new messages; an older agent answers an unknown command with the existing `unsupported` error, which the hub shows as `agent_too_old` when the heartbeat capability flag is absent.
- **Hub-side states:** `sent → accepted → running → done` or `failed`, `refused`, `timed_out`, `connection_lost`. A kind without progress skips `running`. A node that disconnects after accepting leaves the command `connection_lost`; the hub records what the domain already knows (a power request is still handled as described below).
- **Who decides the deadline:** the hub sets it in the request; the agent stops work at the deadline where it can (apt and power have their own safe stopping rules) and reports what it did. The hub marks `timed_out` when the deadline passes without a result, and ignores a late result with a log line (never applies it twice).

**Per-kind deadlines** (proposed values; the implementation issue tunes them and puts them in one table; a value never lives in the dashboard code, ARCH-6):

| Kind | Deadline | State-changing |
|---|---|---|
| `ping` (link quality echo, #478) | 5 s | no |
| `inventory` / machine information | 30 s | no |
| `os_release_check` (newer release of the distribution, read-only, #911) | 90 s | no |
| `apt_refresh` (package lists) | 2 minutes | yes |
| `apt_upgrade`, `apt_upgrade_selected` | 30 minutes | yes |
| `apply_update` (Regulus release) | 5 minutes | yes |
| `app_request` (app lifecycle request) | 2 minutes | yes |
| `host_repair` (units and files of this version) | 2 minutes | yes |
| `power` (`restart`, `shutdown`) | ack within 90 s; helper picks it up within 60 s; outcome reported within 10 minutes ([node-power.md](node-power.md)) | yes |

**Bounds** (ARCH-9: limits the hub enforces itself, not only in the dashboard):

- At most **16** commands in flight to one node and **256** on the hub; beyond that a new command is refused with `busy` (the hub's own answer; nothing is queued forever).
- At most **one state-changing command** per node at a time. A second state-changing request for that node is refused with `busy`; the running one is not cancelled. Read-only commands can run alongside a state-changing one, except during `apply_update` where only `ping` and `ApplyUpdate` pass (update-only session rule).
- An **update-only session** accepts only `ping` and `ApplyUpdate`; everything else is refused with `update_only`.
- **No automatic resend** after a lost connection; the owning feature decides whether to ask again. Late and duplicate messages are ignored and logged.

## 3. Ping becomes the link quality probe

The console action called Ping maps to the link quality probe of #478: it is the same command and the same permission `servers.ping`; there is no separate bare ICMP ping from the hub, and the hub opens no port and sends nothing outside the agent stream. See [link-quality.md](link-quality.md) for what is measured.

## 4. Two keys for privileged actions

The maintainer requires that the node refuses a restart or shut down when its local `privileged-actions` opt-in is not enabled (SEC-2).

- **Hub key:** the user permission `servers.power` (already in `internal/auth/permissions.go`), checked by the hub; the hub also asks for step-up (below).
- **Node key:** the capability `privileged-actions` joins the capabilities that need the node's consent. The node's `allow` list is empty by default; `privileged-actions` may be added only locally, with root on the node: `sudo regulus agent allow add privileged-actions` (also at install time with `--allow privileged-actions`; removed with `remove`). The file `/etc/regulus/agent.yaml` is not writable by the agent process and **no protocol message can add it** ([node-type-changes.md](node-type-changes.md)).
- **The node enforces it on its own:** a `power` command without the opt-in is refused with the code `not_allowed`, whatever the hub says (SEC-10). The hub knows the state from `Hello`/`Heartbeat` (add-only field, next free number) and shows Restart and Shut down disabled with the reason "not allowed on this node" and the exact command to run on the node; the API refuses with `not_allowed` if called anyway. Removing the opt-in stops new power commands at once; a request the helper already received is not silently cancelled by the hub.
- **Recorded in the docs of the capability model:** `docs/node-types.md` marks `privileged-actions` as `consent` in the capabilities table, and `docs/node-type-changes.md` lists it among the capabilities that may appear in `allow`. This is a change to the earlier proposal (#164), decided here by the maintainer's two-key requirement.

## 5. Confirmation, step-up, and the hub's own server

- Every `power` request needs a recent proof of the password (**step-up**, #279; [authentication.md](authentication.md)). An API token can never step up, so it can never restart or shut down a node (SEC-4).
- The confirmation dialog **names the node** and requires that name typed exactly for **every restart and every shut down** (today only shut down asks for the name). Outside the maintenance window it still says so without blocking (#452).
- **The hub's own server** (built-in agent, id `local`): the confirmation adds the strong warning **"The dashboard will go offline during the reboot."** and still requires the typed node name and step-up; the old second checkbox is replaced by this typed confirmation. It remains **restarted last** (`hub_last`) while another server is restarting.
- **Permission:** a person without `servers.power` sees no buttons; a node that is not connected has them disabled with the reason (UX-3, #1020); the disabled reasons of today stay and add `not_allowed`.

## 6. Outcomes that outlive the hub

The request and its outcome must be recorded even when the hub is the machine going down.

- A pending power request is stored in the **shared hub database** (SQLite and PostgreSQL, migration for both; NODE-6), with node, action, actor, time, idempotency key and state, so a failover or a hub restart does not forget it. It extends what `node_power` keeps since #706.
- On the hub's own server the helper writes its result to a fixed result file on the node's disk (`/var/lib/regulus/power/result.json` or the existing helper state directory; the implementation issue fixes the path) before the machine goes down. When the agent reconnects it reports the result for the request id (add-only `Heartbeat`/result report); the hub records the outcome and clears the pending request. A request with no outcome after **10 minutes** is *Did not come back*, as today.
- **Audit:** the existing entries stay (`node_restart_requested`, `node_shutdown_requested`, `node_power_result`, `node_power_denied`), and every outcome is written **once**, including after a hub restart and including refusals (`not_allowed`, step-up, `busy`, `agent_too_old`). Detail: node, action, outcome code; no secrets or addresses (SEC-12).

## 7. Compatibility and rollout

- Add-only protocol change (UPD-2): a hub of the previous release and an agent of this release, and the reverse, keep their existing power flow with unknown fields ignored. An agent that does not yet enforce the local `privileged-actions` consent cannot prove the second key, so the hub refuses power commands for it with `agent_too_old` until the agent is updated; the node window says so with the instruction to update the node.
- No new systemd unit on nodes: the existing power helper units (`regulus-power.*`, `regulus-agent-power.*`) handle the unchanged two fixed operations `system.reboot` and `system.poweroff`; the new logic is in the agent and helper executable, which an update replaces.
- An existing installation gets the new database table on the first start after the update, with no value changed by hand (UPD-6).

## 8. Out of scope of this design

- Switching a machine on (wake-on-LAN, wake, #706) — a different action, not a command on a running agent.
- Cancelling a restart after the helper has accepted it.
- An envelope for hub → plugin or hub → app calls; those have their own contracts.
- Generic arbitrary shell commands from the hub (never: the root helper is a closed list of operations, ARCH-4).

## Implementation issues (proposed, milestone M4)

1. **Command envelope** — add-only proto fields for ack, progress and refusal on `Command`/`CommandResult`; one hub-side command manager with the per-kind deadline table, the 16/256 bounds, one state-changing per node, deduplication, `busy`, `timed_out`, `connection_lost`, update-only rules; agent-side ack and dedup; golden protocol files for old and new peers. **Done when:** envelope tests with a fake agent and a real gRPC stream show ack within one round trip, refusal codes, a deadline producing `timed_out`, a duplicate request id running once, and a 17th command on one node refused with `busy`; an old agent returns `unsupported`.
2. **Two-key `privileged-actions`** — add `privileged-actions` to the capabilities that need consent (`capability.NeedsConsent`), to `allow` parsing/CLI (`agent allow add|remove`), to the heartbeat report and to the hub's gate; `not_allowed` refusal on the node and from the API; button disabled with the instruction; update `docs/node-types.md` and `docs/node-type-changes.md` to the decided state; tests. **Done when:** on a node without the opt-in a power request is refused with `not_allowed` and an audit `node_power_denied` exists; after `sudo regulus agent allow add privileged-actions` and reconnect the buttons enable and the request works; removing it disables them again; no protocol message can add it.
3. **Restart, shut down and the hub's own server** — one confirmation flow: typed node name for every restart and shut down, the warning "The dashboard will go offline during the reboot." for the hub's own server, step-up, `servers.power`; pending power request in the shared database (SQLite and PostgreSQL migration); helper result file and report after reconnect; outcome recorded once; `hub_last` and 10-minute rule kept. **Done when:** with a node name mistyped nothing is sent; restarting the hub's own server shows the warning, the pending request survives in the database, and after the machine returns the audit has `node_power_result` once; killing the hub between request and reconnect keeps the pending state and resolves it on reconnect; an old agent is refused with `agent_too_old`.
4. **`[Test]` on a real hub and a real node** — two real machines (or one host and one VM): typed name, restart, shut down, local opt-in missing then added, hub's own restart with the warning and the dashboard going offline and returning, audit outcomes. **Done when:** the lines are run and written in [verified-systems.md](verified-systems.md) (Advanced and Complete).

Everything above is design. Nothing was run (ENG-1).
