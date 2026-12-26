# Plugins on the hub and their state (#262)

- **Status:** partly superseded
- **Superseded by:** [Plugins are on the hubs only: the agent-side runtime is removed (#566)](0566-plugins-hubs-only-agent-side-runtime-removed.md), for everything about agents and by [The list of plugins needs plugins.manage (#1266)](1266-plugin-list-needs-plugins-manage.md) for who may read `GET /api/plugins`; for agents: agents run and report no plugins, so "Agents report their plugins with their metrics", the agents' half of "One JSON shape" and "The agents' plugins are in the dashboard only" no longer hold
- **Issues:** #262
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ECO-2, SEC-6, UPD-2, ENG-6
- **Moved from:** `docs/decisions.md`, "Plugins on the hub and their state (#262)" (#990)

- **The hub runs its plugins like an agent does.** `plugins_dir` (`--plugins-dir`, `REGULUS_PLUGINS_DIR`), off by default, read at start, also settable with `regulus config set`. The supervisor (role `hub`) starts in `Hub.Serve` beside the HTTP and agent servers and is stopped before `Serve` returns. Sockets in `<data_dir>/plugins-run`, plugin data in `<data_dir>/plugins-data/<id>`.
- **The database password stays out.** The hub's environment holds `REGULUS_DATABASE_PASSWORD`; the supervisor builds each plugin's environment from nothing (it never copies `os.Environ`), and a test runs a plugin on a hub whose environment holds the password and checks what the plugin saw.
- **Agents report their plugins with their metrics**, not in a new message: `MetricsReport.plugins` and `plugins_enabled` (fields 7 and 8), added to protocol 1 without raising `protocol.Version`, because an older hub ignores unknown fields and an older agent sends none (which reads as "no plugins directory"). The hub keeps the last list with the agent and removes it from the stored report, so it does not fill the hour of metrics history. Lists and texts are cut like the rest of a report (64 entries, 256 bytes).
- **`GET /api/plugins` needs `servers.read`**: the state of what runs on the servers is read like the servers themselves, by every role. It says nothing a viewer could use to change anything; the plugins' errors are messages for an administrator (exit status, health message), not secrets. **Replaced by [#1266](1266-plugin-list-needs-plugins-manage.md):** it needs `plugins.manage`.
- **One JSON shape for the hub and for agents** (`id`, `version`, `state`, `restarts`, `last_error`, `since`); the process id is not sent.
- **The console** shows the hub's plugins on the Status tab and in `regulus status`, only when the hub has a plugins directory, so nothing changes for a hub without one. The agents' plugins are in the dashboard only.
- **Done later (#319):** see [Invalid plugins, the Health check and live plugin changes (#319)](0319-invalid-plugins-health-check-live-plugin-changes.md).
