# Every app is listed, whatever its channel (2026-12-07)

- **Status:** decided
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-12-07
- **Principles:** to be filled in by #1001
- **Moved from:** `docs/decisions.md`, "Every app is listed, whatever its channel (2026-12-07)" (#990)

ntfy, published only as `0.1.0-alpha.1`, did not appear on a hub on stable although the index was valid and the source read "Index verified": the catalogue dropped every version the hub's channel does not offer, and with it the app. The maintainer's rule: an app is always public, and the administrator chooses the channel. `AppsCatalogue` now lists every app and every version; a version on a less stable channel than the hub follows is `compatible: false` with a reason that names the channel to choose, and is never `latest`, so the page shows the app with Install disabled. Installing still follows the hub's channel (`pickApp` is unchanged). Not decided: installing one app's alpha on a stable hub without changing the hub's channel (a per-app channel, as plugins propose).
