# Updates: a cancelled check is not a failed check (#453)

- **Status:** decided
- **Issues:** #453
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #994
- **Moved from:** `docs/decisions.md`, "Updates: a cancelled check is not a failed check (#453)" (#990)

A check asked for from the dashboard runs detached from the HTTP request (`context.WithoutCancel` in `Manager.Check`), within its own 30-second limit, so a reload or another page does not cut it off half way. A check that is cut off because its caller went away (the hub stopping during the background check) records nothing: `CheckError` and `FailingSince` are only for answers the release server did not give. Before, both showed up as "the last check failed … context canceled". Unit test only.
