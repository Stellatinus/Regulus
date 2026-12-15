# The rollout judges by the helper's result when the agent reports it (#337)

- **Status:** decided
- **Issues:** #337
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UPD-2, UPD-3, UX-1
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **The rollout judges by the helper's result when the agent reports it (#337).** `Hello` has an optional `update_result` (field 6, add-only, protocol 1) with the content of the helper's `result.json`. When the reconnected agent reports a `rolled_back` or `failed` result for the target version that it had not reported before the rollout started, the server fails at once with the helper's message (`helper_rolled_back`, `helper_failed`, translated in the dashboard) instead of waiting out the return timeout. The comparison is "different from what it reported before", not a comparison of the agent's and the hub's clocks. The rule by versions and time ([#211](0211-updates-rollout-judges-server-after-helper-s-stability.md)) stays as the fallback for an older agent or a missing file (UPD-2). A `failed` update that changes nothing does not restart the agent, so no new Hello arrives: that case is covered by `Heartbeat.update_result` ([#411](0411-refusal-by-helper-known-within-heartbeat.md)).
