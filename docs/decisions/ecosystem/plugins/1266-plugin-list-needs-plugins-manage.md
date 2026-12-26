# The list of plugins needs plugins.manage (#1266)

- **Status:** decided
- **Issues:** #1266
- **Date:** 2026-12-26
- **Principles:** SEC-1, SEC-10, UX-3, UPD-4

`GET /api/plugins` answered to `servers.read`, which every built-in role has, while the dashboard drew the list only for who holds `plugins.manage`. The maintainer decided to **narrow the API to `plugins.manage`**: the hub now protects what the interface hides (SEC-10, UX-3), and the list, with the plugins' error messages, is read only by who manages plugins (SEC-1). It replaces "`GET /api/plugins` needs `servers.read`" of [#262](0262-plugins-hub-their-state.md).

- **It changes access for existing API tokens.** A token that holds `servers.read` and not `plugins.manage` now gets `403`, and so does a role without `plugins.manage` (the built-in `viewer` and `operator`, and custom roles without it). A script that needs the list must use a token with `plugins.manage`, which only a user who holds it can make. That permission also lets a token pin and unpin a plugin version; installing, updating and removing ask for step-up, which a token never passes (SEC-5).
- **UPD-4.** The answer is unchanged: no field, value or code is removed or renamed, so what a reader of an allowed request sees still only grows. What changes is who may ask, on the maintainer's decision, before any stable release.
- **Unchanged.** `GET /api/plugins/ui` and the pages of plugins stay open to any signed-in user (a node window draws plugin tabs from it, filtered by the tab's permission), and the `plugins.changed` event still reaches every live stream because it carries no state. The console and `regulus status` read the hub over its local socket, not this route.
- **Rejected:** recording the old access as intended.
