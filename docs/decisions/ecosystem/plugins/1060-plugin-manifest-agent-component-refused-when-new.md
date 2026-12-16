# A new plugin manifest may not declare an agent component (#1060)

- **Status:** decided
- **Issues:** #1060, #496, #566
- **Date:** 2026-12-16
- **Principles:** ECO-2, UPD-4

Plugins run on hubs only (ECO-2), yet `plugin.RoleAgent` was still accepted in manifests: a manifest could declare `components.agent`, which nothing starts. The maintainer decided (in chat, 2026-12-16) between refusing it and accepting it with a warning:

- **A new manifest that declares an agent component is refused**, with a clear error (`ErrAgentComponent`: plugins run on hubs only; remove the component). "New" is the manifest of a package the store unpacks to install or update, and the directory `regulus plugin check` is asked about. `plugin.ParseManifest` and `plugin.Check` follow this rule, so that the safe choice is the default one.
- **A manifest already installed stays loadable** (UPD-4: an old file never stops a program, it is ignored with a warning). Discovery, the supervisor, the dashboard page, repair, rollback and the store's reads of installed directories use `plugin.ParseInstalledManifest`, which accepts the agent component; the supervisor logs "components.agent is ignored" (`Manifest.Warnings`) and starts only the hub component. An installation therefore needs nothing on update (no `host-sync` step: nothing is added outside the executable).

Consequence: an update of an installed plugin whose new version still declares an agent component is refused by the store until its author removes it; the installed version keeps running. The example plugin of this repository dropped its agent component. `RoleAgent` stays as a constant because the supervisor still knows the role; removing it is separate work.

Rejected: accepting new agent components with a warning (a manifest that declares what nothing starts would go on being published, against ECO-2); refusing installed manifests too (would break installations on update, against UPD-4).
