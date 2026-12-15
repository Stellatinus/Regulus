# Managers: RAID (#285)

- **Status:** decided
- **Issues:** #285
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ARCH-8, ECO-5
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Managers, #285: RAID: observe only. mdadm, ZFS and Btrfs are read, hardware controllers are left out, cloud disks are reported only; managing arrays is not built in this series; a RAID member keeps its disk identity; no new server redundancy beyond the hub (#103) and a backup destination node (a preset over capabilities, #1017).** See `docs/managers-and-apps.md`.
