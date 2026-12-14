# Check now in three places; the release is checked from the node (2026-12-08)

- **Status:** partly superseded
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-12-08
- **Principles:** to be filled in by #1002
- **Moved from:** `docs/decisions.md`, "Check now in three places; the release is checked from the node (2026-12-08)" (#990)

The maintainer's direction: updates are managed from the node, so the per-server section of Settings, Mesh updates is redundant and goes (#883).

- **Installation check and Database have a Check now.** Installation check reads `GET /api/updates` again (the hub recomputes the host check on each read). Database reads `GET /api/database`, which is the hub's **last** background check (every 15 seconds), so the button says whether the database answered, **not** that it is configured correctly: that needs a new endpoint that runs `regulus db check` (#884). The text says what it does and no more.
- **One Regulus Mesh card, with the release in it** (#912, 2026-12-09). The release was a second card with its own *Check now*, *Download* and *Install*, and the maintainer saw it as a duplicate of the Mesh card (the same hub, the same three calls). The card has three states, left to right, as the maintainer asked: no update, *Check now*; update available, *Download and install* and *Download update*; release downloaded, *Install update* and *Check now*. *Download and install* asks the confirmation once and installs when the download is staged: the hub downloads in the background, so the install cannot start before the release is verified. On the hub's own node both buttons are there; on another node *Check now* only reads the hub's state again, because a node has no release of its own to look for. Same calls as Settings (`POST /api/updates/{check,download,apply}`), no new backend, and the release card of Settings stays until #883.
- **What an offline node shows** (#913, 2026-12-09). A node that is offline and not disabled by hand sends no live data, so the node window draws no real-time telemetry and no card of system packages or of the operating system; the Regulus Mesh card keeps the offline banner and the last known version, and draws no button (a secondary node has no *Check now* to press when nothing can answer). The disks panel keeps what the hub last knew and the SSH terminal stays available: it is the way to a node whose agent is down, the reason the design of the reachability states in [Node reachability](../../../node-reachability.md) and #914 exists.
- **Settings keeps its Check now and the release card for now.** They go when the rest of Mesh updates (mode, channel, window) has a new place. The per-server cards are gone since #883 (next section); the settings are still open.
