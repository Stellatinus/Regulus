# Persistent metrics history: storage, flush and pruning (#405)

- **Status:** decided
- **Issues:** #405, #1041
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ENG-6, UX-2, ENG-5, GOV-2
- **Moved from:** `docs/decisions.md`, "Persistent metrics history: storage, flush and pruning (#405)" (#990)

The design of #387 (docs/architecture.md) is implemented up to the database: table `metric_buckets` on both backends, one batch write a minute, hourly batched pruning and the settings `metrics_retention_1m` and `metrics_retention_15m`. Choices the design left open:

- **The 15-minute tier is made in SQL from the 1-minute rows**, in the transaction that completes its window, and not from an accumulator in memory. A hub that restarts in the middle of a window therefore still makes the whole window; only the minute that was open at the stop is lost. The price is that the 1-minute rows must exist for at least a window: while the 15-minute tier is on they are kept for at least one hour whatever `metrics_retention_1m` says. `INSERT ... ON CONFLICT DO NOTHING` makes both writes safe to repeat.
- **Weighted means.** A 15-minute value is the mean of the minute values weighted by the reports in each minute, and only over the minutes that have the value (a null CPU or rate is not a zero, UX-2).
- **What a row holds**: the memory and swap totals next to what is in use (a chart draws a share), the rates summed over the physical interfaces by the same rule as the dashboard, and the fullest file system as one percentage. Per-disk history stays out.
- **A failed write keeps its buckets** for the next minute, up to 200,000; the oldest go first. The pruning of a tier set to 0 deletes whatever it holds. **Maintainer decision (#1041):** keep oldest-first eviction for internal data buffers (`history buffer`, `replay ring`, `metric samples`) **with an admin notification when items are dropped**; the `docs/principles.md` (`ENG-6`) scope clarification awaits a `principles-approved` PR (`GOV-2`).
- **Not done here**: `GET /api/agents/{id}/metrics` with `from`/`to` and the 1,000-point limit, the longer dashboard ranges (#334 depends on them), and the replay of reports kept by an agent. Open issues exist or are to be opened for them. (Done since: the API and the ranges in [#416](0416-api-chart-ranges-stored-metrics-history.md), the replay in [#334](../../fleet/agents/0334-replaying-reports-outage.md).)
