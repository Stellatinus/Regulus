# A refusal by the helper is known within a heartbeat (#411)

- **Status:** decided
- **Issues:** #411
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UPD-2, UPD-3
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **A refusal by the helper is known within a heartbeat (#411).** `Heartbeat` has an optional `update_result` (field 2, add-only, protocol 1, the same message as in `Hello`). The agent adds it to a heartbeat whenever `result.json` differs from the result the hub already has (the one of `Hello`, or of an earlier heartbeat); the hub sanitizes it like the one in `Hello`, keeps it in the session and wakes the rollout watching that server, which judges it with the same rule (`helperVerdict`). A helper that refuses a request now fails the server in seconds, with its message, in the same session. The check runs on every heartbeat (a small file read, 15 s by default). An older agent sends none, and the timeout decides as before; an older hub ignores the field (UPD-2).
