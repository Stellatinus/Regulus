# Plugin widgets run in a sandboxed frame, never in the dashboard's page (#315)

- **Status:** decided
- **Issues:** #315
- **Date:** 2026-11-28 (first in git history)
- **Principles:** SEC-11, ECO-2, SEC-10
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Plugin widgets run in a sandboxed frame, never in the dashboard's page (#315).** A module from the hub's origin would run with the viewer's session and could call any API the viewer can, so the manifest's permissions could not bind it. Widgets run in `<iframe sandbox="allow-scripts">` without `allow-same-origin` (opaque origin, no cookie), served with a `sandbox` Content-Security-Policy of their own and no `connect-src`, and talk to the dashboard only by `postMessage`; the dashboard turns each message into an API call for the plugin id, which the hub checks against the approved permissions and the viewer's own. Read-only first. No exception for first-party plugins. This was written ahead of any code and is a proposal in the sense of AGENTS.md: it is the default #21 starts from, and a better design can replace it in that issue. Details in `docs/plugins/README.md`. Applies SEC-11.
