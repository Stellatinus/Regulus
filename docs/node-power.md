# Restart and shut down a node (#705)

From the node window an administrator can **restart** or **shut down** the server the node runs on. Two buttons sit between the pencil and the X: restart (orange) and shut down (red). They are drawn only for a person who holds `servers.power`, and only for a node that is **connected**: a node the hub cannot reach cannot receive a command, so Regulus never offers one for it. Turning a node that is off back **on** is a different feature, designed in [#706](https://github.com/Stellatinus/Regulus/issues/706) (power state and ping, "Switch on"); this page does not do it and nothing in Regulus can switch a machine on today.

## What a person sees

- **Restart** asks for confirmation. **Shut down** asks for confirmation and for the node's name typed exactly.
- Both need a recent proof of the password (step-up, [authentication](authentication.md)); an API token never can.
- The hub's **own server** (the built-in agent, id `local`) asks a second time, with a checkbox that says the dashboard will stop answering while it is down.
- After the command is accepted the node shows **Restarting**, **Shutting down** or **Off** instead of *Offline*, on its card and in its window. A restart that has not brought the node back after **10 minutes** shows *Did not come back* and the alert for a lost node applies again.
- A connected node that cannot take the command has the buttons disabled, with the reason as the tooltip: `no_helper` (the root helper is not installed there), `agent_too_old`, `update_only`, `disabled`, `busy`, `update_running`.

## How it works

| Step | Who | What |
|---|---|---|
| 1 | dashboard | `POST /api/agents/{id}/restart` or `/shutdown`, body `{confirm_name, confirm_hub}` ([http-api](http-api.md)) |
| 2 | hub | checks `servers.power`, step-up, that the node is connected and able, that no update of the hub's own server is running, the typed name (shut down) and the second confirmation (hub's server); audits; sends the agent command `power_restart` or `power_shutdown` |
| 3 | agent | leaves a request in `<data dir>/power-apply/request.json` naming `system.reboot` or `system.poweroff`, nothing else |
| 4 | root helper | a path unit starts `regulus power-apply` as root; it checks the name against the fixed list, writes `result.json` (accepted) and only then runs `systemctl reboot` or `systemctl poweroff` |

The helper has **two fixed operations** and takes no argument, path or command line from a request (`internal/power`). The units are `regulus-power.path|service` on the hub's server and `regulus-agent-power.path|service` on an agent, the same pattern as the system packages' helper ([updates](updates.md#system-packages-apt-451)). It is written to not need the update switch of a machine to be on; without the helper a node still reports why it cannot, `no_helper`.

## What the hub remembers

The stop that was asked for is kept **in memory** (`internal/hub/power.go`), with who asked and when. It is what makes the dashboard say *Restarting* and what silences the `agent_offline` alert for that node while the stop is expected (a shut down node until it connects again, a restarting node for 10 minutes). It ends with the hub, which is also the end of the restart of the hub's own server: the dashboard comes back with no stop shown. Nothing is added to the database.

## Audit

`node_restart_requested`, `node_shutdown_requested` (user, node), `node_power_result` (action, outcome `accepted`, `failed` or `connection_lost`) and `node_power_denied` (reason: `permission`, `step_up`, `offline`, `capability`, `confirmation`, `busy`, `update`). Never anything typed.

## Compatibility

An agent of the previous release answers the new commands "unsupported command" and the node window says `agent_too_old`. The agent reports whether it can in `Heartbeat.power` (field 5); a hub older than this change ignores it ([versioning](versioning.md)). Both commands (`Command` 9 and 10) are add-only.

## An installation without the helper

An update from the dashboard replaces only the executable, so `internal/hostsync` writes the four power units when none exists and enables the two path units (hub's server and agent, each where it applies). It never overrides a unit an administrator or the package put there. Tested from an installation without them. See [updates](updates.md#bringing-an-installation-up-to-date).

## Not verified on a real machine

The reboot and poweroff themselves, the units under systemd, and the planned-stop display across a real reboot have not run on a real system (they are in the [verification lists](verified-systems.md) and in the `[Test]` issue of #705). The hub's own server restart has not been seen from a browser.
