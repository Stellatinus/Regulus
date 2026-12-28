# Node role from the hub registry, local files for packaging only (#1015)

- **Status:** decided
- **Issues:** #1015
- **Date:** 2026-12-28
- **Principles:** NODE-1, NODE-3, UX-2, UPD-1, UPD-2

## Decision

1. **The hub registry decides the role.** A node's role comes from the hub registry, delivered in `Welcome` and `Command.UpdateClusterState` and persisted in `node-state.json` (`internal/noderole`). When a node has not yet received a role from the hub, the agent console displays `not known` (`non noto`) instead of inferring `agent` (`UX-2`).
2. **Local files are for packaging only.** `/etc/regulus/role` (`internal/console/agentview.go`) and `regulus-update.path` / `regulus-agent-update.path` (`internal/hostsync/check.go`) only record which packaging/systemd units were installed on the machine. The agent console shows `/etc/regulus/role` separately as `Installed as` (`Installato come`).
3. **Compatibility.** Existing installations continue to receive unit updates via `regulus host-sync` (`UPD-1`), and older agents without `supports_cluster_state` continue to work (`UPD-2`).
