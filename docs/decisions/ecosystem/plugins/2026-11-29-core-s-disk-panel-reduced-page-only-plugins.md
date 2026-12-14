# The core's disk panel is reduced; page-only plugins are listed (0.4.1-beta.3, 2026-11-29)

- **Status:** decided
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-11-29
- **Principles:** to be filled in by #1001
- **Moved from:** `docs/decisions.md`, "The core's disk panel is reduced; page-only plugins are listed (0.4.1-beta.3, 2026-11-29)" (#990)

First test of the Disks plugin from the Store on a real hub, found by the maintainer:

- **The core's Physical disks panel shows device, disk, size and state, and nothing else.** Identity, serial, conflicts, the "identity follows the disk" explanation and the moves of disks are the plugin's: the core asks for no `GET /api/disks/moves` and has no code for them, so Regulus gets lighter as the plugin takes the feature (the purpose of plugins). The hub's routes and tables stay: the plugin reads them through its read door, and an older dashboard keeps working (`docs/versioning.md`). Supersedes the earlier wording of `docs/disks.md` ("the panel stays as it is until the store can install the plugin").
- **A plugin that is only a page now has a state, `loaded`.** The supervisor skipped every plugin with no process for its role, so Disks (UI-only) was installed, served its tab, and was missing from *Services, Installed*, which said the directory held no plugin. It is now listed as *installed*. A new state value is added without removing anything; a client that does not know it shows it as it is.
- **The Installed list has no "Hub" heading**: plugins are on the hubs only (#496), so the label said nothing. An empty list says so and links to the Store.

**Not verified on a real machine:** the Installed list with the real Disks plugin on a hub; tested with a supervisor test and in jsdom.
