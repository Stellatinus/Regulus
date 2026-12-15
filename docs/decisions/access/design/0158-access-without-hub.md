# Regulus Access: when the active hub is down (#158)

- **Status:** decided
- **Issues:** #158, #152
- **Date:** 2026-12-14
- **Principles:** NODE-2, SEC-4, UX-2, UX-7
- **Recorded from:** the maintainer's decision in a comment on #158 (2026-12-14). Nothing is implemented.

The proposal of #158 was approved.

- **No hub, no Access in the first version:** the phone always works through an active or a redundant hub. "A dead hub without a redundant hub" is left out of the first version.
- **A stolen phone cannot switch hubs alone:** forcing a hub switch or a promotion needs biometric step-up plus a cancellable delay or a second approval (SEC-4, NODE-2).
- **A redundant hub with stale data during recovery:** the app shows the replication lag and asks for an explicit confirmation before destructive actions (UX-2, UX-7).
