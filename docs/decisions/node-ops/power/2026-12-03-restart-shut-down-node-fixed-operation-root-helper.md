# Restart and shut down a node: a fixed-operation root helper, a planned stop kept in memory (2026-12-03)

- **Status:** partly superseded
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-12-03
- **Principles:** ARCH-3, SEC-2, SEC-4, UX-7, NODE-8, UPD-8, UPD-1, ENG-1
- **Contradicts:** ARCH-3 and SEC-2, a path-unit helper of its own and no local opt-in (being rewritten in #1008)
- **Moved from:** `docs/decisions.md`, "Restart and shut down a node: a fixed-operation root helper, a planned stop kept in memory (2026-12-03)" (#990)
- **See also:** [Restart a server from its page (#452)](0452-restart-from-server-page.md), which adds the update window, one server at a time, the hub last, the restart reason and the apps list.

Choices made for #705 ([node-power.md](../../../node-power.md)), open to correction:

- **A new permission, `servers.power`, not `servers.manage`.** Shutting a machine down can cut off the only way to reach it, so it is `admin` only by default and every request needs step-up. `operator` does not get it; a custom role can.
- **Root helper with two fixed operations, same pattern as the apt helper.** The agent never runs `systemctl` as root; it leaves a request that names `system.reboot` or `system.poweroff`. Separate units from the apt helper because the commands, and the hardening that can be kept, differ. The helper writes its result before the command, since the machine is going away.
- **Never offered to a node that is not connected** (NODE-8). Turning a node on is a different feature (power state, ping, "Switch on"), written down in #706 and not built here.
- **Confirmation levels.** Restart: a dialog. Shut down: a dialog and the node's name typed. The hub's own server: a second confirmation, because the dashboard goes with it. Refused while an update of the hub's own server is running.
- **The planned stop is in memory.** It makes the node show *Restarting* or *Off* and silences `agent_offline` for it; a restart that does not end in 10 minutes shows *Did not come back* and the alert applies again. The alternative, a table, was rejected as more than the feature needs: a hub restart (which is what restarting the hub's own server is) clears it, and the node simply shows its real state afterwards. A planned shut down that outlives the hub is therefore shown as plain offline until #706 gives the hub a state of its own.
- **Reaching existing installations is `host-sync`'s job** (units written when missing, never rewritten). Not verified on a real machine.

Superseded in part by [Power state and Wake-on-LAN (#706)](0706-power-state-wake-on-lan.md): the planned stop is kept in the database, and an off node can be switched on.
