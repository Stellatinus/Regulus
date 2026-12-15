# Apps: Compose plus `x-regulus`, images by digest, requests an administrator approves (#288)

- **Status:** partly superseded
- **Superseded by:** [Apps: Docker detection and install, custom apps, a root helper for the runtime, any node](0737-apps-docker-detection-install-custom-apps-root-helper.md), for where an app's files live: `/var/lib/regulus-apps/<id>/`, owned by root, written by the apps helper
- **Issues:** #288
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ECO-3, ECO-4, UPD-8, ECO-1
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Apps: Compose plus `x-regulus`, images by digest, requests an administrator approves (#288).** An app manifest is a Compose file with one extra key, `x-regulus`, that holds the id, the Regulus versions, the volumes with a role, resources, secret references, permissions, a publish request, limits and the backup consistency. Applies ECO-3 (images pinned by digest, named requests an administrator approves) and ECO-4. Data lives in `<apps dir>/<id>/` owned by a dedicated user. The first catalog is the project's own, signed, with a `source` field for later ones (regulus-plugins#3). Updates have the core's three modes per app, with a rollback if the new version is not healthy, and a new digest of an old tag is a notice, not an install (UPD-8). A redundant hub replicates definitions, never data. Design in `docs/apps.md`.
