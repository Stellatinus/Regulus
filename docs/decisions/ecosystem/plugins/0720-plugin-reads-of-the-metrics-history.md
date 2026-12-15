# Plugin reads of the metrics history, the first case of the general rule (#720)

- **Status:** decided (design only: nothing here is built)
- **Issues:** #720, #520, #261, #387, #416, #624
- **Date:** 2026-12-15 (the maintainer approved the proposal on 2026-12-14)
- **Principles:** ECO-2, ECO-4, SEC-10, SEC-13, ENG-2, ENG-6, UX-2, ARCH-6, ARCH-7

Advanced Metrics (Regulus-Plugins) presents and analyses the metrics the hub already stores. A plugin page can read only a fixed list (`inventory.disks`, `inventory.disk_moves`); it needs reads of the **stored series**.

## What the maintainer decided

1. The reads are **not another fixed entry**: they are the first case of the general rule of #520. The rule (which plugin may use which operation, and how the permissions are enforced) is designed there; this decision gives it the first operations and their limits.
2. Three protections are **mandatory**: a **maximum number of points** per answer (the answer is downsampled), a **maximum time window**, and a **rate limit per plugin**.

## The operations

Both are read-only, run in the bridge (`POST /api/plugins/{id}/call`) and answer from the **same code as `GET /api/agents/{id}/metrics`** (ARCH-6, ARCH-7): a plugin sees exactly what the dashboard's chart of that node would show.

- **`metrics.series`** `{node, metric, from, to, step?}`: the points of one metric of one node. `metric` is one of what a stored bucket holds today (CPU, load 1, memory and swap in use and in total, network receive and send, the fullest disk's percentage); an unknown name is refused.
- **`metrics.summary`** `{node, metric, from, to}`: the minimum, maximum, average and percentiles of the series over the window.

**What the numbers are, said in the answer (ENG-2, UX-2).** The hub stores **one averaged value per bucket** (1 minute for 3 days, 15 minutes for 90 days, [#387](../../data/metrics-history/0387-persistent-metrics-history-two-tiers-buckets-written-once.md)), not the raw reports. So a minimum, a maximum and a percentile are those **of the bucket averages**, never of the real samples, and a short spike disappears in the average. The answer carries `basis: "bucket_average"`, the tier it came from (`source`), `step_seconds` and `retention_seconds`, the same fields as the API of #416; a window older than the finer tier's retention is answered by the coarser tier and says so. A gap is a gap: a bucket with no samples is not a zero. A plugin must not present a bucket average as a measured peak.

## The limits

All are settings with a default in code and a ceiling (ARCH-9, UPD-4); when one is hit **the answer says so** and the newcomer is refused, nobody else is evicted (ENG-6).

| Limit | Default (proposed) | When exceeded |
|---|---|---|
| Points in one `metrics.series` answer | 500 | the hub **downsamples**: it rounds the step up to a whole number of the tier's buckets until the count fits, and the answer says `downsampled: true` and its `step_seconds` |
| Window of one call | the retention of the stored history, never more than 90 days | refused with a code (`plugin_range_too_long`) |
| Calls per plugin | 30 a minute, shared by all viewers of that plugin | refused with `plugin_rate_limited` and the seconds to wait |
| Nodes per call | one | a page asks once for each node it draws |

The numbers are a **proposal and have not been measured**: the cost of a 90-day read is checked on a Raspberry Pi Zero 2 W in a `[Test]` issue before the ceiling is fixed (ENG-2, ARCH-8). The per-disk history of #149 is separate and **not part of this first case**.

## Who may read

The call runs only when **all** hold, the narrower winning, and every check is the hub's own (SEC-10):

1. the plugin is installed and running, and its manifest requests the permission `<id>.metrics.read`, which an administrator **approved** (ECO-4);
2. the viewer holds `servers.read` and may see that node (the evaluator of the API, not a copy);
3. the plugin's own permission narrows the node set when it asks for fewer.

A plugin reads **metadata of the machine, never content** (SEC-13): metrics only. The audit log records that a plugin read a node's history by plugin and operation, never the values (SEC-12).

## Rejected

- One more fixed entry in `internal/plugin/bridge.go` for the history: it would be the list that #520 exists to replace.
- Raw reports or per-second data: they are not stored.
- Letting a plugin choose its own limits.

## Implementation issues

Done as part of #520: the two operations, the limits and their settings, the audit entry, and a `[Test]` that measures a 90-day read on a small machine. The operation list and the limits go into [the manifest permissions page](../../../plugins/manifest.md) when built. Opened in the pull request that records this decision.
