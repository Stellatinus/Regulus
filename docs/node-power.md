# Restart and shut down a node (#705, #452)

From the node window an administrator can **restart** or **shut down** the server the node runs on. Two buttons sit between the pencil and the X: restart (orange) and shut down (red). They are drawn only for a person who holds `servers.power`, and only for a node that is **connected**: a node the hub cannot reach cannot receive a command, so Regulus never offers one for it. Turning a node that is off back **on** is a different feature, designed in [#706](https://github.com/Stellatinus/Regulus/issues/706) (power state and ping, "Switch on"); this page does not do it and nothing in Regulus can switch a machine on today.

#452 adds the rules of the system updates to the restart: the reason a restart is needed, the maintenance window, the apps that stop, one server at a time, and the hub's own server last.

**Design of the command model (#481, agreed 2026-12-13, not built yet):** the power actions move onto the generic asynchronous command envelope and gain the node's local consent for `privileged-actions` (two keys), the typed node name for every restart, the warning "The dashboard will go offline during the reboot." for the hub's own server, and a pending request stored in the shared database with the outcome recorded after a reconnect. See [node-commands.md](node-commands.md) for the differences from the flow described on this page.

## What a person sees

- **Restart** asks for confirmation. **Shut down** asks for confirmation and for the node's name typed exactly.
- Both need a recent proof of the password (step-up, [authentication](authentication.md)); an API token never can.
- When the system packages report that a restart is needed (`/var/run/reboot-required`), a **Restart required** badge sits next to the buttons and the confirmation says so (#452).
- The confirmation lists the **apps that stop** with the server, from what the node last reported. A node that has not reported its apps says so; it is not shown as "no apps".
- The confirmation shows the **maintenance window** of the update settings when one is set. Outside it the restart still works: the window advises and never blocks (#452).
- **One server is restarted at a time.** While another server is restarting, the Restart button of every other server is disabled with the reason `another_restart`; Shut down stays available.
- The hub's **own server** (the built-in agent, id `local`) asks a second time, with a checkbox that says the dashboard will stop answering while it is down. It is **restarted last**: while another server is restarting, its Restart button is disabled with the reason `hub_last` (#452).
- After the command is accepted the node shows **Waiting for the server**, **Shutting down** or **Off** instead of *Offline*, on its card and in its window. A restart that has not brought the node back after **10 minutes** shows *Did not come back*, with the reason in the tooltip, and the alert for a lost node applies again.
- A node that is not connected, or cannot take the command, has the buttons disabled with the reason in words next to them (UX-3; a revoked node has none). Reasons of a connected node: `no_helper` (the root helper is not installed there), `agent_too_old`, `update_only`, `disabled`, `busy`, `update_running`.

## How it works

| Step | Who | What |
|---|---|---|
| 0 | dashboard | `GET /api/agents/{id}/power` returns whether the buttons work, the stop in progress, `reboot_required`, the maintenance `window`, the `apps` that stop and `restart_blocked` ([http-api](http-api.md)) |
| 1 | dashboard | `POST /api/agents/{id}/restart` or `/shutdown`, body `{confirm_name, confirm_hub}` ([http-api](http-api.md)) |
| 2 | hub | checks `servers.power`, step-up, that the node is connected and able, that no update of the hub's own server is running, the typed name (shut down), the second confirmation (hub's server), that no other server is restarting, and that the hub's own server is restarted last; audits; sends the agent command `power_restart` or `power_shutdown` |
| 3 | agent | leaves a request in `<data dir>/power-apply/request.json` naming `system.reboot` or `system.poweroff`, nothing else |
| 4 | root helper | a path unit starts `regulus power-apply` as root; it checks the name against the fixed list, writes `result.json` (accepted) and only then runs `systemctl reboot` or `systemctl poweroff` |

The helper has **two fixed operations** and takes no argument, path or command line from a request (`internal/power`). The units are `regulus-power.path|service` on the hub's server and `regulus-agent-power.path|service` on an agent, the same pattern as the system packages' helper ([updates](updates.md#system-packages-apt-451)). It is written to not need the update switch of a machine to be on; without the helper a node still reports why it cannot, `no_helper`.

## What the hub remembers

The stop that was asked for is kept **in memory** (`internal/hub/power.go`), with who asked and when. It is what makes the dashboard say *Restarting* and what silences the `agent_offline` alert for that node while the stop is expected (a shut down node until it connects again, a restarting node for 10 minutes). It ends with the hub, which is also the end of the restart of the hub's own server: the dashboard comes back with no stop shown. Nothing is added to the database.

## Audit

`node_restart_requested`, `node_shutdown_requested` (user, node), `node_power_result` (action, outcome `accepted`, `failed` or `connection_lost`) and `node_power_denied` (reason: `permission`, `step_up`, `offline`, `capability`, `confirmation`, `busy`, `update`). Never anything typed.

## Compatibility

An agent of the previous release answers the new commands "unsupported command" and the node window says `agent_too_old`. The agent reports whether it can in `Heartbeat.power` (field 5); a hub older than this change ignores it ([versioning](versioning.md)). Both commands (`Command` 9 and 10) are add-only.

The fields #452 adds to `GET /api/agents/{id}/power` (`reboot_required`, `window`, `apps`, `apps_reported`, `restart_blocked`) are add-only: a dashboard older than them ignores them, and a node that does not report its apps shows `apps_reported: false`, never an empty list that looks like "no apps" ([versioning](versioning.md), UPD-4).

## An installation without the helper

An update from the dashboard replaces only the executable, so `internal/hostsync` writes the four power units when none exists and enables the two path units (hub's server and agent, each where it applies). It never overrides a unit an administrator or the package put there. Tested from an installation without them. See [updates](updates.md#bringing-an-installation-up-to-date).

## Not verified on a real machine

The reboot and poweroff themselves, the units under systemd, and the planned-stop display across a real reboot have not run on a real system (they are in the [verification lists](verified-systems.md) and in the `[Test]` issue of #705). The hub's own server restart has not been seen from a browser. The #452 additions (the restart-required badge, the window note, the apps list, one server at a time and the hub last) have not run on a real machine either; the `[Test]` issue of #705 carries them.
