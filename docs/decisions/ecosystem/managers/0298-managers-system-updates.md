# Managers: system updates (#298)

- **Status:** decided
- **Issues:** #298
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UPD-8, ARCH-8, ARCH-4
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Managers, #298: System updates: apt then dnf, observe first, apply security updates one server at a time inside the shared maintenance window with a stop at the first failure; fixed helper operations (ARCH-4); reboot never automatic (UPD-8); the manager holds the regulus package and warns before upgrading the runtime or the kernel.** See `docs/managers-and-apps.md`.
