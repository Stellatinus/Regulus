# Updates: the Repair button creates what is missing, through the update helper (#787)

- **Status:** proposed
- **Issues:** #787
- **Date:** 2026-12-06 (first in git history)
- **Principles:** to be filled in by #994
- **Moved from:** `docs/decisions.md`, "Updates: the Repair button creates what is missing, through the update helper (#787)" (#990)

**Why.** Telling an administrator to run `host-sync` or `install.sh` in a terminal is not acceptable on a server with data in it. Repairing from the dashboard is one way among others; the commands stay documented, and a backup is recommended before them.

**Decisions (proposed by an agent, not yet agreed by the maintainer).** (1) **Only what is missing is created** (units, the plugins directory, `plugins_dir`). A unit that exists and differs is still shown and not rewritten, for the reasons of #254 above: a copy in `/etc/systemd/system` would shadow the package's. (2) **The repair goes through the update helper** that every installation that installs its updates already has. A new `regulus-hostsync.path` would be a unit the installation lacks, which is the problem being solved. The step runs in `ExecStopPost=+`, the only place the helper's executable runs as root outside its sandbox (`ProtectSystem=strict` forbids writing `/etc/systemd/system`). (3) **The request names ids, never paths or commands**; the helper recomputes what is missing (`hostsync.Check`) and refuses anything else, so a compromised hub user can at most create the units this version embeds, which `host-sync` writes after every update anyway. (4) **One list.** `Sync` (after an update) and `Repair` (the button) run the same steps filtered by scope, and the check reads the same lists, so what the page offers is what the sync fixes; the dashboard's own copy of the list was the bug of #782. (5) **A repair does not enable a helper the administrator disabled**: it enables only the path unit it has just written. (6) **No backup is taken by the button:** creating a missing unit changes nothing that exists, so a backup is recommended only before the manual commands.

**Open.** Differing units still need `install.sh`. Agents have no page, so an agent's missing units are listed (`Check` knows the agent's) only on a server where the hub also runs; a node's own check is not shown anywhere. **Not verified on a real machine** (`[Test]` issue in M7); the tests use a fake directory tree and a fake `systemctl`.
