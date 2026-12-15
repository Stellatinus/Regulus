# CPU unknown is null, not 0 (#340)

- **Status:** decided
- **Issues:** #340, #1061
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UX-2, UPD-2, ARCH-2
- **Moved from:** `docs/decisions.md`, "CPU unknown is null, not 0 (#340)" (#990)

An agent that cannot read `/proc/stat` sent a CPU share of 0 and looked idle. The signal was already in the report: such an agent lists `cpu` in `MetricsReport.unavailable` (#230). Choices:

- **No protocol change.** The issue proposed making `usage_percent` optional. Changing a singular proto3 field to `optional` changes its presence, and `buf breaking` (the rule of `docs/versioning.md`) reports it as breaking, so it was not done. The list `unavailable` already says the same, is add-only, and an agent that wrote it before this change is covered without being updated.
- **The hub turns it into null.** `cpu_percent` in `GET /api/agents/{id}/metrics` and in the stream is `null` when the report lists `cpu`, a number otherwise (`internal/hub/api.go`, `cpuPercent`; OpenAPI says `[number, "null"]`). A `?step=` bucket averages the reports that have a value and is `null` when none has. An agent from before #230 does not list anything: its version is known from the Hello message, so a report from a release older than `v0.3.0-alpha.1` (the first with #230) is marked `cpu` unavailable when it is stored and when it is replayed, and its CPU also reads as `null` (#1061).
- **The dashboard shows it as not available.** `MetricsPoint.cpu_percent` is `number | null` (a missing or non-numeric value is still refused), the CPU widget says "not available" for a null latest point, and the chart leaves a gap for a null in its history.
