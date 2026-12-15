# Plugins: manifest and runtime (#19)

- **Status:** partly superseded
- **Superseded by:** [Plugins are on the hubs only: the agent-side runtime is removed (#566)](0566-plugins-hubs-only-agent-side-runtime-removed.md), for the agent side: "Agent first" and the restart rule's "until the agent restarts" (the supervisor runs on hubs only, ECO-2); [The store backend, install, update and remove (2026-11-26)](../store/2026-11-26-store-backend-install-update-remove.md), for signatures and installation, which this list leaves out
- **Issues:** #19
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ECO-2, SEC-6, SEC-1
- **Contradicts:** ECO-2: plugins are not each in a sandboxed process (they run as the hub's user, `docs/plugins/runtime.md`, "Security"; #1055; the isolation design is [#267](0267-plugin-isolation-without-containers.md), not built), and permissions are not checked on every call (being rewritten in #1019)
- **Moved from:** `docs/decisions.md`, "Plugins: manifest and runtime (#19)" (#990)

Choices made while writing the runtime, so they are not rediscovered:

- **Processes and gRPC on a Unix socket**, as #19 and the tech stack decided. Not the Go `plugin` package (same address space, a crash is the host's crash, exact build match needed) and not WebAssembly (no access to the system, which plugins such as Docker need).
- **The plugin serves, the host connects.** The host names the socket path (`REGULUS_PLUGIN_SOCKET`) in a directory of its own, mode 0700, so no other user can reach the socket, and a plugin can be written in any language with a gRPC server. The host checks the plugin's identity (`Describe`) against the manifest before anything else.
- **The contract is two calls** (`Describe`, `Health`). What a plugin can do is a separate design step (open question 1 in [plugins](../../../plugins/README.md)), not invented here.
- **Restart rules** like systemd's: exponential pause from 1 s to 1 min, reset after a minute of running, and **failed for good** after more than 5 stops in 10 minutes, until the agent restarts. A broken plugin then costs nothing more.
- **Process group per plugin**, `SIGTERM` then `SIGKILL` after 10 s, and the group is killed also when the plugin exits by itself: a plugin cannot leave processes behind.
- **Clean environment**: a plugin gets only the variables it needs, never the agent's (which may hold settings or, on the hub, the database password).
- **The manifest is strict** (unknown keys refused), like the configuration file, and `<X.Y.Z` in `requires` also leaves out the pre-releases of X.Y.Z, unlike plain SemVer.
- **Directory = id, links refused** for plugin directories, and a command that leads outside its plugin directory after following links is refused.
- **Agent first.** The supervisor was first wired into `regulus agent` (`plugins_dir`, off by default); the hub followed in #262 (below).
- **Not done, on purpose:** signatures, installation, enforcement of permissions, a user per plugin. Until regulus-plugins#1, the plugins directory must be writable by root only: who can write it decides what runs.
