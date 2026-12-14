# Web UI: design system v3 (2026-11-25)

- **Status:** decided
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-11-25
- **Principles:** to be filled in by #1002
- **Moved from:** `docs/decisions.md`, "Web UI: design system v3 (2026-11-25)" (#990)

The maintainer drew a new console and handed it over as `docs/design-system/regulus-console-v3.html`. It is **the reference, not an inspiration**; the dashboard is rebuilt to it, and [design-system.md](../../../design-system.md) lists every place where it differs and why. It supersedes the machine-room direction (#91) for the shell and the nodes; the pages that are not redrawn yet (Users, Updates, Account, Services, the widgets) keep their content and take the new tokens.

- **Navigation:** the sidebar is gone. A **notch** at the top (brand, online count, live state, Settings, account) and a **dock** at the bottom (Dashboard, Nodes, Services, Automations if switched on, Admin). The earlier rejection of a bottom bar (four items) no longer holds: the dock has the five sections of the design, and plugins live inside Services, not as new items. The reference draws Settings in the dock with a sun; the maintainer asked for it in the notch as a cog.
- **Nodes, not Servers, in the navigation.** The page and the dock say **Nodes** (the maintainer's word in the design). The rest of the UI still says server where it means the machine (Add a server, a server's certificate); the glossary entry for *node* changed with this.
- **A node opens in a window over the list**, not on a page of its own. The address `#/servers/<id>` stays: it is what the cards link to, so a link, the back button and a reload all work, and the old tests of the page of a server still describe the window's content.
- **Services = plugins and apps; Automations = a setting.** Automations are a plugin that does not exist: the section appears in the dock only while a setting is on (off by default). The setting is kept **in this browser** (`regulus.feature.automations`); a hub-wide setting would need the hub to store it and is not designed. Admin holds Users and Updates as tabs.
- **Node types are a look until the hub has types.** The seven logos exist and the edit dialog picks one, but only the hub and the agent exist on the hub (node-types.md, #164). The picked type is stored in `localStorage` (`regulus.nodeTypes`), says so in the dialog, and the hub's own server cannot change type. When the hub stores a type, the dashboard reads it from the API and the local choice goes away. **Rejected:** sending it to the hub now (no API, and the name of a type is still provisional).
- **What the reference has and the data does not** is left out, not faked: the IP address, per-node package updates, node services and logs, Ping and Restart. They are listed in design-system.md with what each needs.
- **Fonts:** Inter and JetBrains Mono, bundled (`@fontsource-variable/inter`, `@fontsource/jetbrains-mono`) for the same reason as before (the CSP, #201); the reference loads them from Google. Archivo and IBM Plex Mono are removed.
- **Dark is the default theme**, as designed. Light and system remain, with a light set of the same tokens that the maintainer has not seen; it is a convenience, not part of the design.
- **Not checked:** the dashboard was run in a browser (Chromium, desktop and 390 px wide) against a mocked hub API, not against a real hub; the touch behaviour of the map and the screen reader use of the window and the filter popover were not tested with real devices. A `[Test]` issue asks for that.
