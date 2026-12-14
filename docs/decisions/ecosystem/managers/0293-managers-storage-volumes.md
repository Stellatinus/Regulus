# Managers: storage and volumes (#293)

- **Status:** decided
- **Issues:** #293
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #1001
- **Moved from:** `docs/decisions.md`, "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Managers, #293: Storage and volumes: observe first (mounts, LVM through the helper, ZFS and Btrfs health), layered view disk to app volume; changing is level 3 and later; unresponsive mounts are a state; an app volume on another disk is a mount or a resource, never a bigger part of the filesystem.** See `docs/managers-and-apps.md`.
