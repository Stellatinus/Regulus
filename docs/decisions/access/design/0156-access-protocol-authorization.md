# Regulus Access: protocol and authorization (#156)

- **Status:** decided
- **Issues:** #156, #152
- **Date:** 2026-12-14
- **Principles:** SEC-4, NODE-2, UPD-7, ARCH-2
- **Recorded from:** the maintainer's decision in a comment on #156 (2026-12-14). Nothing is implemented.

The proposal of #156 was approved.

- **Where it ends:** the `AccessService` is terminated at the active hub (and at the redundant hub when it is active), not on every node. An action on a node is a command the hub sends over the agent connection; direct node access is not a goal. The gateway forwards the gRPC connection as encrypted bytes and does not interpret it, so the protocol has no gateway-specific messages in the first version.
- **Client:** Kotlin and gRPC code generated from the `.proto` files with `buf`, with the OkHttp transport.
- **Approvals of pending actions sent from the phone** are single-use, short-lived and signed, bound to the action, the node and the current term (SEC-4, NODE-2).
- **Versions:** the N / N-1 rule between the Access app and the hub, with a clear warning when the app is outside the window (UPD-7). The protocol is a contract of its own (ARCH-2).
