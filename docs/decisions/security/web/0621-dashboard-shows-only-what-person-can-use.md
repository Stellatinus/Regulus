# The dashboard shows only what a person can use (#621, #629)

- **Status:** decided
- **Issues:** #621, #629
- **Date:** 2026-12-01 (first in git history)
- **Principles:** SEC-10, UX-3, ARCH-9
- **Contradicts:** ARCH-9, for the Features switches kept in the browser (#1054; #474 is the design for switches kept on the hub)
- **Rewritten:** 2026-12-22 (#1020): the rule below replaces "hide, do not explain"
- **Moved from:** `docs/decisions.md`, "The dashboard shows only what a person can use (#621, #629)" (#990)

A viewer saw the whole dock, the system categories of Settings and a Disks tab that answered "no permission" (#621, #629). The first rule was "hide, do not explain". Since #1020 there is **one rule (UX-3), written in one place** (`dashboard/src/access.ts`, ARCH-6):

| Case | What is drawn |
|---|---|
| The person lacks the permission | nothing at all, whole sections and tabs included; no "you have no permission" note |
| Allowed, but off or missing here | the feature, with the reason and how to enable it (`Availability state="unavailable"`) |
| Allowed, but partly built | the feature locked and labelled alpha or beta (`Availability state="alpha"` or `"beta"`) |

Hiding protects nothing: the hub refuses on its own (SEC-10). `TestEveryPermissionedRouteRefusesARoleWithoutPermissions` asks every endpoint that `openapi.yaml` marks with a permission, as a role that holds none, and wants `403`.

- **Sections.** Nodes (and the online count of the top bar and the dashboard widgets) need `servers.read`, Disks `inventory.read`, Services `plugins.manage` or `apps.manage`, Automations and the system categories of Settings `settings.view` (admin only by default); the Admin tabs need their own permissions. The dock and the address bar read the same table.
- **Inside a page.** The terminal of a node is drawn only with `terminal.open`; the File editor (designed, not built, #237) only for those too, locked as alpha, until it has permissions of its own. In Services each half (plugins, apps) and in the store its cards are drawn only with their permission. A control the person may not use (the node's name, the apps bind address, the terminal over HTTP switch, turning remote agents on) is not drawn; a value they may read stays as text.
- **Unavailable, with the reason.** Restart and shut down on a node that is not connected are drawn disabled with the reason (a revoked node has none); plugins or apps switched off; passkeys without HTTPS; the store without its helper; remote agents set in the configuration file.
- **Switched-off features and the dock.** As decided in [#474](../../dashboard/behaviour/0474-feature-switches-plugins-apps-automations-kept-hub.md), the dock has no entry for a feature that is off; an administrator sees it, with how to turn it on, in Settings, Features.
- **Locked as alpha.** Time zone (#865), automatic apt and system updates (#868), automations (drafts only, #476), Hybrid mode of an automated app (#815), the File editor (#237).

A plugin names the core permission its node tab needs (`node_tab.permission`); when it does not, the hub derives it from the bridge operations the plugin requests. The Features switches still live in the browser (#1054). `GET /api/plugins` answers to `servers.read` although the list is drawn only with `plugins.manage`: it changes nothing, and narrowing it would change the HTTP API for tokens. Verified by unit tests only, not on a real machine.
