# Console on an agent-only server: its own view (#434)

- **Status:** decided
- **Issues:** #434
- **Date:** 2026-11-28 (first in git history)
- **Principles:** NODE-3, UX-2, ARCH-2, ENG-1
- **Contradicts:** NODE-3, the role read from `/etc/regulus/role` (being rewritten in #1015)
- **Moved from:** `docs/decisions.md`, "Console on an agent-only server: its own view (#434)" (#990)

- **The role decides the view.** `/etc/regulus/role` (`agent`, written by `install.sh --role agent`) makes `regulus`, `regulus console` and `regulus status` show an agent view; without the file, or with another word, the hub view is unchanged. Before this the console asked `systemctl is-active regulus` on a server where only `regulus-agent.service` runs, and showed the hub's screens.
- **The screens are Status and Logs, and one action.** Status: the role, the state of `regulus-agent.service`, the version of this binary, the hub address and the link to it, the agent id (the CN of its certificate), the host name, when the certificate ends, the data directory, the configuration file and the problems that stop it from being read. Logs: the unit's journal. Action: restart the service (`r`, asked first). There are no Settings (the agent has no `config set`; `agent.yaml` is edited by hand), no Health checks and no Actions tab, because nothing on this server is the hub's. Re-enrolling is a text hint, not an action: it needs a new token from the hub's dashboard.
- **The link to the hub is read from the agent's log, not from the hub.** The agent has no local status socket, and adding one is a design of its own (it would be a new contract between the agent and the console). The view reads the newest of the messages `connected to the hub`, `connection to the hub lost`, `another connection with this agent's identity` and `the hub does not accept this agent`, and says "not known" when the recent log has none (a log that rotated away, or a journal this user cannot read). It says so on the screen. The messages are in `internal/agent` and `cmd/regulus/agent.go`; `internal/console/agentview.go` lists them, and a test pins the words.
- **Not shown, on purpose or for lack of a source:** the hub's version (the agent does not know it locally), the agent's *name* in the hub (it is the hub's record; the host name is shown instead), and the hub's list of servers.
- **Exit status** of `regulus status` on an agent server is `0` when the unit is active, `3` when it is not, `1` when the configuration cannot be read, as on a hub.
- **Not verified on a real machine:** that `sudo regulus` on a real agent server (Ubuntu, systemd, journald) shows the agent as connected. It is tested with stubs for `systemctl` and the journal. It belongs to #271 and #324.
