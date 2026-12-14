# Updates: a hub without its status socket can still be updated (audit issue #312)

- **Status:** decided
- **Issues:** #312
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #994
- **Moved from:** `docs/decisions.md`, "Updates: a hub without its status socket can still be updated (audit issue #312)" (#990)

The root helper judged a hub healthy only through the local status socket, which the hub treats as optional (it runs without one when the path is longer than 107 bytes, or the socket cannot be made). Every update of such a hub was rolled back. Of the two ways the issue offers, the helper now accepts a second signal (option a), and does not merely warn (option b): the hub writes `<data_dir>/running.json` (version, start time, and why it has no socket) each time it starts serving, and the helper reads it when the socket does not answer, with the same rule as for an agent's `connected.json`: only a start after the restart counts, and the service must stay active for the stable period. `/healthz` was not used because the helper would have to read the hub's configuration (address, TLS) to reach it, and a listen address may not be reachable from the machine itself. The socket stays the first choice, because an answer proves the hub serves requests, not only that it got as far as starting. The file is a helper file (a contract between versions: add only). A rollback message names both the socket and the file.

The administrator is told (#338): `GET /api/updates` carries `status_socket`, the reason from `running.json` (absent while the hub has its socket), and the Updates page shows it in English and Italian with what it means: `regulus status` shows no live data, and an update **from** a release that does not yet write `running.json` rolls back on such a hub. The hub hands the reason to the update manager when it starts serving (`Manager.SetStatusSocket`).
