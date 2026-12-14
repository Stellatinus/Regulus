# Apps: Compose plus `x-regulus`, images by digest, requests an administrator approves (#288)

- **Status:** decided
- **Issues:** #288
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #1001
- **Moved from:** `docs/decisions.md`, "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Apps: Compose plus `x-regulus`, images by digest, requests an administrator approves (#288).** An app manifest is a Compose file with one extra key, `x-regulus`, that holds the id, the Regulus versions, the volumes with a role, resources, secret references, permissions, a publish request, limits and the backup consistency. Images are pinned by digest. The app asks for everything it needs from the host by named requests that the administrator approves; it never grants itself anything. Data lives in `<apps dir>/<id>/` owned by a dedicated user. The first catalog is the project's own, signed, with a `source` field for later ones (regulus-plugins#3). Updates have the core's three modes per app, with a rollback if the new version is not healthy, and a new digest of an old tag is a notice, not an install. A redundant hub replicates definitions, never data. Design in `docs/apps.md`.
