# The dashboard shows only what a person can use (#621, #629)

- **Status:** decided
- **Issues:** #621, #629
- **Date:** 2026-12-01 (first in git history)
- **Principles:** SEC-10, UX-3, ARCH-9
- **Contradicts:** UX-3, for "hide, do not explain": an administrator must see every feature with the reason it is off, and a feature not ready is shown locked (being rewritten in #1020); ARCH-9, for the Features switches kept in the browser (no issue in the #1006–#1022 list; #474 is the older issue for switches kept on the hub)
- **Moved from:** `docs/decisions.md`, "The dashboard shows only what a person can use (#621, #629)" (#990)

A viewer saw the whole dock, the system categories of Settings and a Disks tab that answered "no permission". The rule now is one: **hide, do not explain**. A new permission, `settings.view` (admin only by default), guards the system categories of Settings (Features, Network, Database, Metrics) and the Automations section; they show what the hub reads from its configuration and have no endpoint, so the permission decides what the dashboard shows and nothing else. Services needs `plugins.manage`. The Features switches live in the browser (#474) and are therefore reachable only from `settings.view`. A plugin names the core permission its node tab needs (`node_tab.permission`); when it does not, the hub derives it from the bridge operations the plugin requests, so the Disks plugin already installed hides its tab from a viewer without a new release. The dock keeps *Dashboard* and *Nodes* for everyone who holds `servers.read` (the maintainer may narrow a viewer to the dashboard alone). The endpoints are unchanged and still refuse (SEC-10). Not verified: every endpoint behind each Settings category as a viewer with a real request: there is none (the screens read nothing from the hub except the persistent per-browser settings), so no test of refusal applies.
