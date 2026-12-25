# Versioning: one program, several contracts

Regulus ships **one executable** (`regulus`). The hub, the agent, the console and the root update helper are subcommands of it (see [Architecture](architecture.md)). The question "how many modules do we have, and how long does each one live?" is therefore not about files to download. It is about **contracts**: the places where two pieces that may run **different versions** talk to each other. Each contract has its own version, its own rule for change and its own check in CI.

The release version (`v0.3.0`) says *what is installed*. A contract version says *who can still talk to whom*. They move independently: most releases change no contract at all.

## Why not separate modules

Splitting `regulus` into separately downloaded modules (hub, agent, a communication module, the dashboard) was considered (#227) and **rejected for now**:

- **The size saved is small.** The executable is one static Go binary; the dashboard is embedded in it. An agent downloads one archive of a few tens of MB once per update.
- **The compatibility matrix grows.** With N modules that update on their own, every pair is a contract to test. With one program, the only mixes that exist are the ones listed below, and each is tested.
- **A module still has to be updated.** A separate "communication module" that lives longer than the rest only moves the problem: the day it must change, it has the same problem the agent has today. What makes a part long-lived is a **contract that does not change**, not a separate file.
- **One signature, one helper.** Every installed file must be verified by the root helper. One archive means one verification path (Sigstore, checksums), which is where the security work is (`docs/updates.md`).

What *is* split is the **plugins**: they are separate programs with their own versions, because they really are developed and released apart from the core ([Plugins](plugins/README.md)).

This decision can be revisited if a real need appears (for example an agent for a device too small for the full binary); see [Design decisions](decisions/updates/compatibility/0227-versioning-contracts-instead-modules.md).

## The contracts

| Contract | Between | Versioned by | Where | Rule |
|---|---|---|---|---|
| **Update contract** | hub ↔ agent of *any* release | never changes meaning; `protocol.UpdateContract` = 1 | `proto/regulus/agent/v1`: `Hello`, `Welcome`, `Reject`, `Heartbeat`, `Command` with `Ping` and `ApplyUpdate`, `CommandResult`, `FetchUpdate` | frozen: fields may be added, nothing removed or changed, in any protocol version |
| **Agent protocol** | hub ↔ agent | `protocol.Version`, `protocol.MinSupported` (negotiated in `Hello`/`Welcome`) | `proto/regulus/agent/v1`, `internal/protocol` | add only; a change an old peer cannot follow raises `Version` |
| **Keepalive** | hub ↔ agent | the numbers in `internal/protocol/keepalive.go` | the agent's ping interval (`KeepaliveTime`, 30 s) and the hub's enforcement policy (`KeepaliveMinTime`, 15 s) | the hub's minimum never rises above the ping interval of an agent it serves; an agent never pings more often than the minimum of a hub it may meet (`TestKeepaliveEndsAgree`) |
| **Release series window** | hub ↔ agent | the release version (`update.CheckCompat`) | `internal/update/compat.go` | full service for the same and the previous minor; older agents get the update contract only |
| **Helper files** | hub or agent (unprivileged) ↔ root helper, and helper ↔ the next version of the helper | JSON shape | `request.json`, `result.json`, `connected.json`, `running.json` (`internal/update/apply.go`), `pending.json` (`pending.go`) | add only; a reader ignores unknown fields. `result.json` has an optional `code` and `args` beside `message` (#368): an older helper writes none, and a reader then shows `message`; and an optional `refused` (`policy`, #378) for an installation that the local update policy refused: an older helper writes none and a reader derives it from `code` (`policy_channel`, `policy_major`, `policy_unreadable`). `request.json` has an optional `action` (`host-repair`) and `items` (#787) and the helper writes `host-repair.json`; an older helper reads such a request as an update without a version and refuses it, which the page shows as a failed update |
| **Agent certificate renewal** | agents ↔ hub | the unary call `AgentService.RenewCertificate` (#128), added to `agent.proto` | `internal/hub/renew.go`, `internal/agent/renew.go` | an old agent never calls it; a hub that does not know it answers `UNIMPLEMENTED` and the agent keeps the certificate it has (it logs that the hub is too old); the call needs the same certificate check as every other call |
| **App relay** | agents ↔ hub (#1103) | the unary call `AgentService.RelayAppCall`, added to `agent.proto` | `internal/hub/app_api.go` | add only; the hub answers for tokens of the calling agent's node only. No released agent calls it yet; a hub that does not know it answers `UNIMPLEMENTED`, which a future agent must report to the app as "not available" |
| **Relayed Sigstore TUF metadata** | hub → agents | the unary call `AgentService.FetchTufMetadata` (#363): files under TUF request names | `internal/update/tuf_relay.go`, `internal/hub/tuf_relay.go` | an old agent never calls it; an older hub answers `UNIMPLEMENTED` and the agent does as before. The bounds (64 files, 512 KiB each, 3 MiB in all) may only grow for agents that say they accept more, and the hub keeps relaying every root since `update.MinRelayRootVersion` |
| **Certificates** | hub CA ↔ agents of any release (and future services of the same CA) | the kind URI `regulus:<kind>:<id>` (#316) | `internal/pki/kind.go` | a certificate carries exactly one kind and each service accepts only its own; an agent certificate without a kind (older hubs) is accepted as an agent until renewal (#128) re-issues it, and agents accept a listener certificate without a kind |
| **Database schema** | the hub ↔ its own data, across versions | migration number | `internal/storage/migrations` | forward only; a hub refuses a database that has a migration it does not know and that needs a newer binary; an expand-only migration (`-- regulus:reader-min N`) does not need one, so a rollback past it needs no restore (`reader_min`, #247, [Updates](updates.md#rollback-and-the-schema-range)) |
| **Release layout** | the release workflow ↔ installed hubs, agents and the helper | asset names | `checksums.txt`, `checksums.txt.sigstore.json`, `latest.json` and `latest.json.sigstore.json` (the signed index of releases; `tag`, `issued_at`, `expires`, `channels`; a reader ignores unknown fields), `provenance.sigstore.json` (not read by any Regulus program), `regulus_<version>_<os>_<arch>.tar.gz`, tag `v<version>` | never renamed; new assets may be added |
| **HTTP API** | dashboard, scripts ↔ hub | the path (`/api/...`) and `openapi.yaml` | `internal/hub/openapi.yaml` | the dashboard is embedded, so it always matches; scripts get additive changes only |
| **Plugin API** | a plugin ↔ the host | `api` in `plugin.yaml`; `plugin.APIVersion`, `plugin.MinAPIVersion` | [Plugins](plugins/README.md) | its own range, independent of the release version |

### The update contract: why it is frozen

An agent can be switched off for a long time. When it comes back, the hub may have moved on by several release series and even dropped the protocol version that agent speaks. Before #212 such an agent was refused, and the only way back was a terminal on that server.

Now the hub always keeps one way in: an enrolled agent that is too old is admitted in an **update-only session** (`Welcome.update_only`). In it, the hub speaks only the update contract, which has the same meaning in every protocol version that ever existed. It sends `ApplyUpdate` with its own version, and the agent fetches that release over the same connection. The update goes **straight to the hub's version**, whatever releases were skipped.

The rules that keep this working:

- `protocol.UpdateContract` stays at 1 (a test fails otherwise). When `MinSupported` is raised, the agents below it still get the update-only session through `protocol.NegotiateUpdateOnly`.
- The messages of the update contract are only ever extended. A new field must be optional for both sides. CI's `buf breaking` check (below) refuses a renumbered, retyped or removed field.
- An update-only session carries nothing else: the hub drops the agent's metrics and refuses every command but `Ping` and `ApplyUpdate` (`ErrUpdateOnly`).
- What it cannot fix: an agent that cannot verify today's signatures (built before the repository moved, see [Updates](updates.md)), or one installed without the update helper. Those need `install.sh` once.

### The agent protocol

The agent sends the range it speaks (`min_protocol_version`, `protocol_version`) and the hub picks the highest version both speak (`protocol.Negotiate`). The agent checks that the version the hub picked is one it speaks, and drops the connection otherwise.

- **Adding** a field, a message, a command kind or an RPC is compatible and needs no new version. `MetricsReport.physical_disks` (#148) is one: its own `disk_identity_version` (1) says what its fields mean, and moves only when they change meaning. A peer that does not know it ignores it (an unknown command is answered "unsupported command").
- `AgentMessage.smart` (field 11, `SmartReport`, #149) is another: the S.M.A.R.T. health of the disks, with its own `smart_version` (1) and a `state` that says whether the server can read it at all. An older hub ignores it; for an older agent, which sends none, the hub answers `not_reported` and never shows a disk as healthy ([Disk health](disk-health.md)).
- `Hello.update_result` (#337) is another: the last outcome the update helper wrote on the agent (`result.json`: version, from, outcome, message, code and arguments, time). A rollout that finds, in the Hello of the reconnected agent, a result for its target version that the agent did not already report before the rollout started (`rolled_back` or `failed`) fails that server at once with the helper's message. An older agent sends none, and the hub then judges by versions and time as before; an older hub ignores the field. The hub drops a result with an outcome the helper never writes and cuts its texts.
- `Heartbeat.update_result` (#411) carries the same message after the connection is up, when it differs from the one the hub has: a helper that refuses a request (`failed`) does not restart the agent, so no Hello arrives. The rollout judges it in the same session and fails the server within a heartbeat. An older agent sends none (the return timeout decides); an older hub ignores it. `Heartbeat` is part of the update contract: the field is added, nothing else changed.
- **Removing** a field is not allowed, but a field can be **reserved** when nothing sends it any more: `MetricsReport.plugins` (7) and `plugins_enabled` (8), with the message `PluginStatus`, were removed and their numbers and names reserved by `reserved 7, 8;` and `reserved "plugins", "plugins_enabled";` (#662). An agent of a previous release that still sends them is read as unknown fields and the hub ignores them; the numbers are never reused. `buf breaking` allows such a deletion only with `FIELD_NO_DELETE_UNLESS_NUMBER_RESERVED` and `FIELD_NO_DELETE_UNLESS_NAME_RESERVED` in place of `FIELD_NO_DELETE`, which is how `proto/buf.yaml` is set: a deleted field must be reserved, and a field that is not reserved can never be deleted.
- `Welcome.replay_window` and `MetricsReport.replayed` (#334) go together: a hub that stores the metrics history offers a window, and only then does an agent keep reports while the hub is away and send them again flagged as replayed. An older hub offers none, so a newer agent never sends it a replayed report (which it would take for a live one); an older agent never sets the flag, and the hub treats all its reports as live, as before. A hub drops a replayed report it did not offer a window for.
- `AgentMessage.inventory` (field 10) and `Command.inventory_refresh` (field 20) (#62) are the server inventory: the snapshot carries its own `inventory_version` (1). The agent sends a header-only snapshot after connecting; the hub treats that as the capability and never sends `inventory_refresh` to an agent that did not, so an older agent is shown as "not reported" and an older hub ignores the field.
- **Raising `Version`** is for a change of meaning that an older peer would misread. Keep the old behaviour for agents that negotiate the old version until `MinSupported` is raised.
- **Raising `MinSupported`** drops full service for old agents. They still reach the update contract.

### Helper files

The root helper of version N writes `pending.json`. After a power cut, the helper that reads it may be the one of version N+1 (the new executable is in place), or the reverse after a rollback. These files are therefore contracts between versions too: fields are only added, and a reader ignores what it does not know (`TestPendingMarkerIsReadAcrossVersions`).

## What CI checks

- **`buf breaking`** against the main branch on every pull request (`make proto-breaking`, the `proto` job). A renumbered, retyped or removed field fails the build (#227), unless its number and its name are reserved, which is the one deletion the contract allows (#662).
- **Golden messages** (`internal/protocol/testdata/v1/*.binpb`): bytes encoded by protocol 1 of `Hello`, `Welcome`, `MetricsReport`, `Command` with `ApplyUpdate`, `CommandResult` and `FetchUpdateRequest`. They are decoded by today's code and the fields compared. A file is written once and never regenerated (`go test ./internal/protocol -run Golden -update-golden` only creates missing files). A change that would misread the bytes of an old agent fails the test.
- **The update contract stays at 1** and the update-only negotiation is tested (`internal/protocol`). The hub admits a too-old agent only for the update and takes it to its own version (`internal/hub`).
- **An unknown command** sent to an agent is answered "unsupported command", not a crash (`internal/protocol/contract_test.go`).

The end-to-end test (`make e2e`, #233) runs the real hub and agent binaries of the same build over mTLS and checks that a Hello with a newer or older protocol version is refused with the reason. It also runs the published binaries of older releases against a hub of this source: connected as `behind` and as update-only, and updated over the stream (#341, see [development](development.md#end-to-end-test-hub-and-remote-agent)).

## System packages (#451)

`Heartbeat.apt` (4, `AptState`), `Command.apt_refresh` (7) and `Command.apt_upgrade` (8) were added without a new protocol version: an older hub ignores the field, an older agent never sends it and answers an apt command "unsupported command" (the page then says the agent is too old for it). The update contract is untouched. The helper's files (`apt-apply/request.json` and `result.json`) are new and add-only from here.

`AptUpgrade.packages` (2), `AptState.selectable` (8) and `Heartbeat.apt_progress` (8, `AptProgress`) were added for #711 and #871, add-only, without a new protocol version. An older agent ignores `AptUpgrade.packages` and would read the command as "upgrade everything", so the hub sends it only to an agent whose `AptState.selectable` is true (an older one never sets it: the hub refuses with `apt_selection_unsupported` and the dashboard says the agent is too old). An older agent never sends `apt_progress`, which the node window reads as "this agent does not report each package" and falls back to marking the packages when the run ends; an older hub ignores it. Number 7 of `Heartbeat` belongs to another change. The helper's files grow add-only: `request.json` gets `packages` (used by the new operation `apt.upgrade_selected` only; the operation list is otherwise the same) and a new `progress.json` (`{id, current, done[], total, finished, updated_at}`) is written beside `result.json`. A helper older than the agent refuses `apt.upgrade_selected` as an unknown operation, a clear failure; the helper is the same executable as the agent, so an update brings both.

`Heartbeat.power` (5, `PowerState`), `Command.power_restart` (9) and `Command.power_shutdown` (10) were added for #705 without a new protocol version, the same way: an older hub ignores the field, an older agent never sends it and answers the commands "unsupported command" (the node window then says `agent_too_old`). The helper's files (`power-apply/request.json` and `result.json`) are new and add-only from here; the only operation names are `system.reboot` and `system.poweroff`.

`Hello.supports_wake_on_lan` (9) and `Command.wake_on_lan` (23, `WakeOnLan`: `mac_address`, `subnet`) were added for #706 without a new protocol version, add-only: an older hub ignores the field, and the hub sends the command only to an agent that set it (an older agent is never asked to wake another node; it can still be woken, from the inventory it reports). The addresses and networks are read from `InventorySnapshot.network`, which did not change. The schema change is migration 0039 (`node_power`, expand-only).

## Apps on a node

`Heartbeat.units` (7, `UnitsState`, with `UnitItem` and `UnitsRepair`) and `Command.host_repair` (14, `HostRepair`) were added for #643, #707 and #791 without a new protocol version, add-only like the fields above: an older hub ignores the field, an older agent never sends it (the dashboard shows "not reported", never "ok") and answers the command "unsupported command" (`units_agent_too_old`). The numbers 8 (heartbeat) and 12 and 13 (command) are used or left for other changes of the file. `UnitItem.status` is `ok`, `missing`, `inactive` or `differs` and a reader shows a value it does not know as it is; ids (`unit:<name>`) are what a repair names, never a path or a command. The `request.json` of the update helper gets `action: "host-repair"` and `items` on an agent too (already add-only, #787); the update contract is untouched.

`Heartbeat.os_release` (9, `OsReleaseState`) and `Command.os_release_check` (21, `OsReleaseCheck`) were added for #911 without a new protocol version, add-only: an older hub ignores the field, an older agent never sends it (the dashboard shows "not reported", never "no newer release") and would answer the command "unsupported command", which the hub never sends it (it sends the command only to an agent that reported `supported: true`). The answer is a `CommandResult`: `code` is `none` or `available` (`args`: `current`, `version`), or `unavailable` or `failed` with the reason in `error`.

`Heartbeat.apps` (6, `AppsState`), `Command.app_request` (11, `AppRequest`) and `CommandResult.code`, `args` and `output` (4 to 6) were added for apps on a remote node, without a new protocol version and add-only like the power fields: an older hub ignores them, an older agent never sends `apps` and answers `app_request` "unsupported command" (the Apps page then says `agent_too_old`). `AppsState.overview_json` is a string on purpose: its shape is the one of `GET /api/apps` and grows with the apps work, and a reader ignores what it does not know. The helper's files (`apps-apply/request.json`, `result.json`, and `status.json` in the apps directory) are contracts between versions too, add-only; the operation names are `runtime.install`, `apps.refresh`, `app.install`, `app.start`, `app.stop`, `app.restart` and `app.remove`.

`Heartbeat.managers` (10, `ManagerState`) was added for the common managers contract (#409, #287) without a new protocol version, add-only (`UPD-2`): an older hub ignores it and an older agent never sends it (shown as "not reported"). Each `ManagerState` carries `manager`, `backend`, `version`, `state` (`absent`, `inactive`, `active`), `backend_changed`, and `previous_backend`. The unified root helper exposes the closed operations `manager.detect`, `manager.confirm_backend`, `manager.apply`, `manager.confirm`, and `manager.revert`.

`AgentService.PublishNotification` was added for #729 without a new protocol version (add-only, `UPD-2`): an older hub answers `UNIMPLEMENTED`, and an older agent never calls it.

## When you change something

1. Changing a `.proto` file: add fields, never reuse a number. Run `make proto` and `make proto-breaking`.
2. Changing the meaning of something an old peer would misread: raise `protocol.Version`, keep the old path for the old version, and add a golden file for the new message.
3. Never change the meaning of the update contract. If it is truly needed, write a design issue first.
4. Changing a helper file: add fields only.
5. Write the change as a decision in `docs/decisions/updates/compatibility/` ([how](decisions/README.md)).
