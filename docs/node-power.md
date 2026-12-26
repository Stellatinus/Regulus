# Restart and shut down a node (#705, #452)

From the node window an administrator can **restart** or **shut down** the server the node runs on. Two buttons sit between the pencil and the X: restart (orange) and shut down (red). They are drawn only for a person who holds `servers.power`, and work only for a node that is **connected**: a node that is not connected cannot receive a command (the buttons are then disabled with the reason). A node that was shut down from Regulus can be switched **on** again with [Wake-on-LAN](#switch-on-706).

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

## The power state of a node (#706)

The hub never connects to a node to find out (ARCH-5): it says only what it already knows.

| State | Shown | When |
|---|---|---|
| (connected) | *Online* | connected, nothing asked |
| `restarting`, `shutting_down`, `off`, `restart_timeout` | *Waiting for the server*, *Shutting down*, *Off*, *Did not come back* | a restart or shut down asked from Regulus |
| `waking`, `wake_timeout` | *Switching on*, *Did not switch on* | a Wake-on-LAN packet was sent; 5 minutes to connect |
| `connecting_failed` | *Connection error*, with the reason | not connected, but the hub refused its last connection in the past 5 minutes: it is on |
| `not_heard` | *Not known* | not connected for 2 minutes or more and nothing else is known. **Never shown as off** (UX-2) |

`connecting_failed` needs to know which node tried, so only a verified identity counts: a client certificate signed by the hub's CA that is expired or not valid yet, an agent id that does not match the certificate, the hub in maintenance, or the hub unable to check the agent. An agent that does not accept the **hub's** certificate (a wrong pin) ends the handshake before it sends its own, so the hub cannot name it: the node shows *Not known*. An agent refused for its version keeps the status *incompatible*, a revoked one *revoked*. These records are in memory (at most 1024) and end with the hub.

## Switch on (#706)

For a node that is `off` or `wake_timeout`, a person with `servers.power` gets **Switch on**, after a confirmation and a recent proof of the password. The hub sends nothing to the node: it asks up to three **connected agents on the same network** to broadcast a magic packet (UDP port 9) for up to four of the node's wired MAC addresses.

- **Where the addresses come from:** the inventory the agents already report and the hub already stores ([inventory](inventory.md)): interfaces with their MAC and the routing table. A node without a wired interface in it (a container, Wi-Fi only, an agent older than the inventory) cannot be woken: `no_mac`.
- **"Same network":** both are directly on the same IPv4 network (a route without a gateway) of a wired or wireless interface, or of the bridge that carries the default route (never the private bridge of containers), and their default gateways do not differ. No such agent, or none that reports it can send the packet: `no_neighbour`. Two separate sites that use the same private addresses **and** the same gateway address cannot be told apart; the packet then goes to the wrong network, nothing wakes, and the request times out.
- The button is disabled with that reason in words (UX-3).
- The agent sends only to the broadcast address of a network it is on itself: the hub names the network, never an address.
- The machine must have Wake-on-LAN turned on in its firmware and its network card; Regulus does not set it and cannot check it.
- The node ends as connected when it connects, or shows *Did not switch on* after 5 minutes; it can be tried again. The audit log has `node_wake_requested`, `node_power_result` (`accepted` or `failed`, then `connected` or `timeout`) and `node_power_denied`.

## How it works

| Step | Who | What |
|---|---|---|
| 0 | dashboard | `GET /api/agents/{id}/power` returns whether the buttons work, the stop in progress, `reboot_required`, the maintenance `window`, the `apps` that stop and `restart_blocked` ([http-api](http-api.md)) |
| 1 | dashboard | `POST /api/agents/{id}/restart` or `/shutdown`, body `{confirm_name, confirm_hub}` ([http-api](http-api.md)) |
| 2 | hub | checks `servers.power`, step-up, that the node is connected and able, that no update of the hub's own server is running, the typed name (shut down), the second confirmation (hub's server), that no other server is restarting, and that the hub's own server is restarted last; audits; sends the agent command `power_restart` or `power_shutdown` |
| 3 | agent | asks the unified root helper for `system.reboot` or `system.poweroff`; if the helper is not there, refuses (no `privileged_actions`) or is an older one that does not know the operation, leaves a request in `<data dir>/power-apply/request.json` instead |
| 4 | root helper | the unified helper (`regulus root-helper`, a local socket) runs the operation where `privileged_actions: true` is set in `agent.yaml` (`config.yaml` on the hub's server); for a request file a path unit starts `regulus power-apply` as root. Both check the name against the fixed list, write `result.json` (accepted) and only then run `systemctl reboot` or `systemctl poweroff` |

The helper has **two fixed operations** and takes no argument, path or command line from a request (`internal/power`). The path units are `regulus-power.path|service` on the hub's server and `regulus-agent-power.path|service` on an agent. They stay so that an installation that has them keeps restarting and shutting down after an update (UPD-1, UPD-6); on that path there is no `privileged_actions` check, and `systemctl disable --now` of the path unit turns it off. Without either way the node reports why it cannot, `no_helper` (no unit file), or the command fails and says what to turn on.

## What the hub remembers

The stop that was asked for (and a wake), with who asked and when, is kept in the table `node_power` (#706, NODE-6): it survives a restart of the hub and is replicated to a redundant hub. It is removed when the node connects again. It is what makes the dashboard say *Off* and what silences the `agent_offline` alert while the stop is expected (a shut down node until it connects again, a restarting node for 10 minutes; a node that was shut down and is then seen trying to connect is alerted again). After a restart of the hub every remembered stop counts as *the node has left*, so the first connection ends it: a node that was told to shut down, had not yet stopped and reconnects to the restarted hub is shown online and, when it then goes, *Not known*.

## Audit

`node_restart_requested`, `node_shutdown_requested` (user, node), `node_power_result` (action, outcome `accepted`, `failed` or `connection_lost`) and `node_power_denied` (reason: `permission`, `step_up`, `offline`, `capability`, `confirmation`, `busy`, `update`). Never anything typed.

## Compatibility

An agent of the previous release answers the new commands "unsupported command" and the node window says `agent_too_old`. The agent reports whether it can in `Heartbeat.power` (field 5); a hub older than this change ignores it ([versioning](versioning.md)). Both commands (`Command` 9 and 10) are add-only.

The fields #452 adds to `GET /api/agents/{id}/power` (`reboot_required`, `window`, `apps`, `apps_reported`, `restart_blocked`) are add-only: a dashboard older than them ignores them, and a node that does not report its apps shows `apps_reported: false`, never an empty list that looks like "no apps" ([versioning](versioning.md), UPD-4).

## An installation without the helper

An update from the dashboard replaces only the executable, so `internal/hostsync` writes the four power units when none exists and enables the two path units (hub's server and agent, each where it applies). It never overrides a unit an administrator or the package put there. Tested from an installation without them. See [updates](updates.md#bringing-an-installation-up-to-date).

## Not verified on a real machine

Wake-on-LAN and the states of #706 have run only in tests (no magic packet has been broadcast on a real network). The reboot and poweroff themselves, the units under systemd, and the planned-stop display across a real reboot have not run on a real system (they are in the [verification lists](verified-systems.md) and in the `[Test]` issue of #705). The hub's own server restart has not been seen from a browser. The #452 additions (the restart-required badge, the window note, the apps list, one server at a time and the hub last) have not run on a real machine either; the `[Test]` issue of #705 carries them.
