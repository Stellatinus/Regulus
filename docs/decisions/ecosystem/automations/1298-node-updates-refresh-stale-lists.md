# Automations: node.updates refreshes stale package lists before upgrading (#1298)

- **Status:** decided
- **Issues:** #1298
- **Date:** 2026-12-28
- **Principles:** UPD-8, ENG-5, ARCH-8

## Decision

The maintainer decided (2026-12-28) that when an unattended `node.updates` automation action encounters package lists older than one hour (`apt_lists_stale` / `AptRefreshError`), Regulus refreshes the package lists (`apt-get update` via `RefreshAndWaitApt`) on the stale servers first and then retries `StartAptApply`.
