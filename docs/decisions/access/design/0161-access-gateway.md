# Access gateway node (#161)

- **Status:** decided
- **Issues:** #161, #152
- **Date:** 2026-12-14
- **Principles:** SEC-3, ARCH-5, SEC-2, NODE-3
- **Recorded from:** the maintainer's decision in a comment on #161 (2026-12-14). Nothing is implemented.

The proposal of #161 was approved.

- **The relay checks the chain:** the gateway verifies the client certificate chain against the group CA's public certificate before forwarding, and rejects at once a client not signed by it, without holding any secret (SEC-3). mTLS stays end to end, phone to hub.
- **Phases:** the first version is a relay only; notifications are the second step ([#157](0157-access-notifications.md)); an authentication server is left to a design of its own.
- **More than one gateway:** the phone's ordered address list can hold several gateway nodes, so one unreachable gateway does not cut access.
- The gateway is a node type, that is a preset over capabilities given by the hub (NODE-3), and its inbound listener is a capability that needs the hub's grant and the node's local opt-in (SEC-2).
