# Safe Docker image pruning and disk-full protection (#1344)

- **Status:** decided
- **Issues:** #1344
- **Date:** 2026-12-28
- **Principles:** ECO-5, ENG-5, ENG-6

## Decision

1. **Pre-flight disk-space checks live in the core** (`internal/apps/diskguard.go`). Before any app install or update runs, the hub/agent verifies that free disk space on the target filesystem exceeds the required threshold (failing cleanly with `disk_space_low` rather than filling the disk, `ENG-5`). A low-disk warning is surfaced before critical exhaustion.
2. **Scheduled image pruning lives as a built-in automation action** (`apps.prune_images`), rather than an opaque core background timer. This keeps scheduled maintenance visible, auditable, and permission-gated alongside other automations while reusing the core's safe-pruning implementation (`ECO-5`: only dangling or unreferenced images not used by any active Regulus app are removed; unmanaged containers/images are never touched without explicit admin scope).

## Rejected alternative

Running an unconditional core cron job (`docker image prune -a`) was rejected because it violates `ECO-5` (risking removal of unmanaged images) and hides maintenance schedules from the Automations view.
