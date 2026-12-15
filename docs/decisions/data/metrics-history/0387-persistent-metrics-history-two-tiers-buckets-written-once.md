# Persistent metrics history: two tiers of buckets, written once a minute (#387)

- **Status:** decided
- **Issues:** #387
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ENG-6, ARCH-8
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Persistent metrics history: two tiers of buckets, written once a minute (#387).** The raw reports stay in memory for the live charts. The hub writes completed buckets to the database in one transaction a minute: 1-minute buckets for 3 days and 15-minute buckets for 90 days (both settings), pruned in batches like the audit log; per-disk history is separate (#149). The receive time stays the stamp; the agent's `collected_at` is trusted only for a replayed report inside the replay window and later than the last stored bucket (#334), so a wrong clock cannot rewrite the past. A request returns at most 1,000 points and picks its tier from `step`. The backup leaves the tables out by default. Design in `docs/architecture.md`, section 5.
