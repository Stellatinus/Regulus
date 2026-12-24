# Automations across nodes (#803, Regulus-Automations#6)

- **Status:** proposed
- **Issues:** #803, #6
- **Date:** 2026-12-06 (first in git history)
- **Principles:** ECO-1, ECO-4, SEC-12
- **Moved from:** `docs/decisions.md`, "Automations across nodes (#803, Regulus-Automations#6)" (#990)

- **Proposed:** an automation declares the nodes and things it touches; for each requirement a policy: **start if off**, **keep the state**, or **fail**. **The logic and the runtime are in this repository; Regulus-Automations is only the store** of packages that declare the keys (it has no runtime, which keeps one place for trust and audit: ECO-1).
- **Open:** how data moves between nodes (operation, permission, limits), and how it relates to `needs` between plugins (#518), plugin to automation (#689) and apps (#747).
- **Written into the designer (2026-12-15):** the model's `requires` and `whenOff` and the dry run of them are in [the automation designer](../../../automations-designer.md) and [its decision](0476-automation-designer.md); the points above stay open.
- **Rights and restore (#1169).** An `app` requirement needs `apps.manage` like the same act by hand (SEC-5). Only a thing that is off is started, so only that is stopped again (UPD-6, ECO-5). A failed restore raises an alert and one audit entry, never a silent leave-on. **Open:** deleting or disabling an automation keeps its pending restores; an app removed by hand leaves its restore pending, with its alert open.
- **Remembered previous state (#1169, NODE-6):** stored in `automation_keep_state` in the shared replicated database before starting a `whenOff: keep` requirement, deleted after stopping it at the end of the run, and restored by `RestorePendingKeepStates` on active hub startup/tick (auditing `automation_keep_restore_failed` if restore fails).
