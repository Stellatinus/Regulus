# The audit log: time retention and a separate budget for failures anyone can cause (audit issue #200)

- **Status:** decided
- **Issues:** #200
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #998
- **Moved from:** `docs/decisions.md`, "The audit log: time retention and a separate budget for failures anyone can cause (audit issue #200)" (#990)

The audit log was capped at 10,000 rows with a second `DELETE` after every insert, and a failed login or an invalid enrollment token (the agent port is reachable by anyone) counted like a user change, so a few thousand requests from many addresses (the limiters are per address, an IPv6 /64 each) pushed out the history an administrator needs. Now an insert only inserts. `auth.Service.Run`, started by `Hub.Serve`, prunes when the hub starts and every hour: events older than 90 days go, and then the oldest ones beyond a budget per class: the newest 5,000 for `login_failed` and `agent_enroll_failed`, 100,000 for everything else (a backstop only; those events need a login or the machine). We chose separate budgets in the same table over the issue's other option, one row with a count per repeated failure, because it needs no migration, keeps one row per attempt with its address, and gives the same guarantee. The cost: between two prunes a burst is bounded only by the limiters, and the rows of one flood are not merged. The list of unauthenticated events is `auth.unauthenticatedEvents`; a new event that a stranger can cause must be added there (the fleet's `agent_enroll_failed` is spelled in auth and kept equal by a test in `internal/hub`). The pruning queries were run on SQLite and on PostgreSQL 16.
