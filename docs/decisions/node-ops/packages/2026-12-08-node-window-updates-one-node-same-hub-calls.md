# The node window updates one node: the same hub calls, apt marked at the end, Update all in an order (2026-12-08)

- **Status:** decided
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-12-08
- **Principles:** to be filled in by #999
- **Moved from:** `docs/decisions.md`, "The node window updates one node: the same hub calls, apt marked at the end, Update all in an order (2026-12-08)" (#990)

- **No new backend.** The Updates hub of the node window uses `GET /api/updates/apt`, `POST /api/updates/apt/{refresh,apply,stop}` and the rollout of one agent (`POST /api/updates/rollout` with `agents`), the calls the Settings page already used for several servers. The permission stays `core.update`.
- **Honest progress.** The hub knows the phase of a Mesh update and the result of a whole apt run, not each package as it happens. The Mesh bar shows the phase (a position, not a measured percentage); the apt list is marked *updated* or *not updated* when the run ends, by comparing with the packages that are still upgradable. Live per-package steps are #871.
- **Update all is apt first, then Mesh**, and Mesh starts only if apt ended well: Mesh restarts the agent, which would end an apt run in the middle.
- **The operating system card checks, and installs nothing** (#911, 2026-12-09). The maintainer asked for a real check in place of the disabled *Update OS* placeholder of #870. The check is the node's package lists read again (`POST /api/updates/apt/refresh`), the only data the hub has about the system of a node: the card says how many updates the system has, how many are security updates, or that there are none, with the time it checked. A newer **release** of the distribution still is not offered: that needs `do-release-upgrade` (or the release metadata of the distribution) on the node, which is an agent change and a protocol change, and it is not designed yet (#870 stays open). The count is the same the apt card shows, from the same data; the two cards answer two questions, how many packages and whether the system has updates, and one card may change when a real release check exists.
