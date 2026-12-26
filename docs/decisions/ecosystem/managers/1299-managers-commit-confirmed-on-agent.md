# Managers: the commit-confirmed revert is driven by the agent (#1299)

- **Status:** decided
- **Issues:** #1299, #1312, #409, #287
- **Date:** 2026-12-25
- **Principles:** ARCH-3, ARCH-4, ENG-5, ENG-6, UPD-2, SEC-4, SEC-12

- **Before anything changes** the backend says which operation of its own closed list would undo the change (`PlanRevert`, which only reads), and the root helper stores that plan. Then the change runs. A change that fails half way is undone at once.
- **The agent drives the window.** It stores the plan too (`manager-reverts/` in its data directory, in the hub's data directory for the hub's own server), runs the 60-second timer, and re-arms it or reverts at once after a restart. At start it asks the helper (`manager.pending`) for changes it never heard of, for example because it stopped before the answer of `manager.apply`.
- **The helper trusts ids only** (ARCH-4). `manager.confirm` and `manager.revert` name a manager and a change id; what a revert runs is the plan the helper stored itself. While it holds a plan, every change of that manager is refused, across restarts.
- **A revert that cannot be delivered** to the helper is kept and tried again every 5 seconds, and the change can no longer be confirmed. **A revert that ran and failed** is not retried: the change stays in place. Both are reported to the hub (`ManagerRevertEvent`), which logs them and writes `manager_revert_failed` in the audit log.

- **A report waits on disk** until the hub has it (#1312): `manager-reverts/reports/pending.json` in the same data directory, at most 64 reports (the newcomer is dropped, ENG-6). The agent creates it itself, inside a directory every installation already lets it write, so nothing is needed from `regulus host-sync` (UPD-1). The protocol has no acknowledgement for these reports, so a report is forgotten only when the connection it was sent on is still up 45 seconds later, longer than the keepalive takes to give up on a silent hub; otherwise it is sent again. The hub can therefore log one twice. This shows that the hub's end of the connection read it, not that the hub wrote its audit row: a hub that stops between the two loses that row (ENG-1). An acknowledgement in the protocol would close this.

**Rejected:** the agent sending the revert operation and its parameters to the helper (it would let the caller run any operation of the applier past its guard level); storing the plan after the change (a crash or a full disk in between leaves a change nothing undoes).
