# Updates: the rollout judges a server after the helper's stability window (audit issue #211)

- **Status:** partly superseded
- **Superseded by:** [The rollout judges by the helper's result](0337-rollout-judges-by-helper-s-result-when-agent.md) and [A refusal by the helper is known within a heartbeat](0411-refusal-by-helper-known-within-heartbeat.md), for the "Not done" item: the agent now reports the helper's `result.json`, and the rule by versions and time below is the fallback for an agent that does not
- **Issues:** #211
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UX-2, NODE-8, UPD-3
- **Moved from:** `docs/decisions.md`, "Updates: the rollout judges a server after the helper's stability window (audit issue #211)" (#990)

The rollout counted a server as updated on its first connection with the new version, and as failed on any reconnection with another one. The helper on the server keeps watching for its `Stable` period after the agent connects, so a server could be counted as updated and then be rolled back (and a large wave went on past the failure), and a network blip before the helper ran stopped a rollout whose update then installed. Choices:

- **Success is a session with the new version that lasts `settle`** (30 s: the helper's 15 s plus its polling and the reconnection). **Failure** is a return to another version after the new one was seen, or, when `returnTimeout` (10 min) ends, no session with the new version. A session with the old version alone is **inconclusive** until then. So a rollback the hub never saw the new version of (the new agent could not connect) is reported after 10 minutes instead of at once: slower, but never wrong (UX-2).
- **The hub watches connections, not only the registry** (`agentServer.watch`): a new version that is rolled back seconds after it connected would otherwise fall between two looks.
- **Persisted in `settings`** (no migration): the last rollout as JSON (`rollout.last`) and the failed version (`rollout.failed_target`). A failure stops the automatic mode for that version **whoever started the rollout** (before, only an automatic one), and a rollout that ends `done` clears it. A rollout running at a restart is loaded as `stopped`, its waiting servers as the new status `unknown`. A saved rollout to another version than the hub's is not shown (the page would read it as one to the current version).
- **A stop leaves `unknown`**, not `failed`, for a server that already had the update: what it does with it is not known.
- **Not done:** the agent reporting the helper's `result.json` in its next `Hello`, which would give the real outcome instead of an inference from versions and time; it touches the update contract (an added field), so it is a separate issue.
- The shared `WaitGroup` of the rollout (a `Wait` in `StopRollout` could race with an `Add` in `StartRollout`) became a `done` channel per run.
