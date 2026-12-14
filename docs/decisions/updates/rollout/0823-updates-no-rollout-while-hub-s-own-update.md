# Updates: no rollout while the hub's own update is not finished (#823)

- **Status:** decided
- **Issues:** #823
- **Date:** 2026-12-09 (first in git history)
- **Principles:** UPD-7, ARCH-6, SEC-10, ENG-1
- **Moved from:** `docs/decisions.md`, "Updates: no rollout while the hub's own update is not finished (#823)" (#990)

Applies UPD-7: `StartRollout` refuses with `rollout_hub_updating` (`409`) while `update.Manager.HubUpdating` is true, and `autoRollout` does the same, so the dashboard is only a view of the rule (SEC-10). "Not finished" is read from the two files the helper shares with the hub, and not from a timer or from the version: a request waiting in `update-apply/` (asked for), or a result still `installing` (installing, restarting, and the helper's health watch, which writes its outcome only after it), and an `installing` result older than 30 minutes is not believed, as in `Status`. A repair of the host is not an update of the version and is left out. The rule needs no extra case for a rollback: after one the hub runs the version it had, the target of a rollout is always the version the hub runs, and no server is offered the version that failed. The status carries `hub_updating` so the page can say "update the hub first" instead of showing a button that would be refused. Not verified on a real machine (docs/verified-systems.md, Advanced and Complete).
