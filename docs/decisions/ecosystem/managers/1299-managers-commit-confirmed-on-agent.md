# Managers: the commit-confirmed revert is driven by the agent (#1299)

- **Status:** decided
- **Issues:** #1299, #409, #287
- **Date:** 2026-12-25
- **Principles:** ARCH-3, ARCH-4, ENG-5, ENG-6, UPD-2, SEC-4, SEC-12

- **Before anything changes** the backend says which operation of its own closed list would undo the change (`PlanRevert`, which only reads), and the root helper stores that plan. Then the change runs. A change that fails half way is undone at once.
- **The agent drives the window.** It stores the plan too (`manager-reverts/` in its data directory, in the hub's data directory for the hub's own server), runs the 60-second timer, and re-arms it or reverts at once after a restart. At start it asks the helper (`manager.pending`) for changes it never heard of, for example because it stopped before the answer of `manager.apply`.
- **The helper trusts ids only** (ARCH-4). `manager.confirm` and `manager.revert` name a manager and a change id; what a revert runs is the plan the helper stored itself. While it holds a plan, every change of that manager is refused, across restarts.
- **A revert that cannot be delivered** to the helper is kept and tried again every 5 seconds, and the change can no longer be confirmed. **A revert that ran and failed** is not retried: the change stays in place. Both are reported to the hub (`ManagerRevertEvent`), which logs them and writes `manager_revert_failed` in the audit log.

**Rejected:** the agent sending the revert operation and its parameters to the helper (it would let the caller run any operation of the applier past its guard level); storing the plan after the change (a crash or a full disk in between leaves a change nothing undoes).
