# The plugin store has its own repository (2026-11-25)

- **Status:** decided
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-11-25
- **Principles:** to be filled in by #1001
- **Moved from:** `docs/decisions.md`, "The plugin store has its own repository (2026-11-25)" (#990)

The plugin store (the signed `index.json`, the plugins themselves, their CI and releases) lives in [Stellatinus/regulus-plugins](https://github.com/Stellatinus/regulus-plugins), not here. Reasons: (1) every hub trusts the core's updates only when they are signed by the release workflow of this repository, so plugins signed by another repository's workflow cannot be taken for a core update, nor the other way round; (2) the plugin releases (tags `plugin/<id>/vX.Y.Z`) would otherwise fill the list of core releases that the hub reads, and each page of it counts against GitHub's 60 anonymous requests an hour (#213); (3) each plugin can have its own CI and releases without touching the core. What stays here: the runtime, the plugin contract (`proto/regulus/plugin/v1`), the SDK, `plugins/example-hello` (the tests of the runtime use it), the host side of plugins (#261), the isolation (#267) and the dashboard widgets (#21). The four issues about the store were recreated there (the originals are closed with a link): `regulus-plugins#1` (lifecycle, formerly #20), `#2` (example plugin and guide, formerly #22), `#3` (third-party plugins, formerly #23) and `#4` (free-tier cloud plugin, formerly #163). Their milestones (M6) did not move, because that repository has no milestones yet. The design of the store is in [plugins/store.md](../../../plugins/store.md) (2026-11-25, below).
