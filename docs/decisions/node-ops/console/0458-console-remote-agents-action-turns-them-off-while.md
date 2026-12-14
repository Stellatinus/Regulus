# Console: the remote agents action turns them off while they are on (#458)

- **Status:** decided
- **Issues:** #458
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #999
- **Moved from:** `docs/decisions.md`, "Console: the remote agents action turns them off while they are on (#458)" (#990)

The `a` action of the console's Actions tab turns remote agents on (`agent_listen: ":8443"`) or, while they are on, off (empties `agent_listen`); both restart the hub. When the hub got the address from the dashboard (database, #423) the file does not decide it, so the console refuses with that reason instead of writing a file that changes nothing; turning it off from the dashboard is #459.
