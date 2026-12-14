# Regulus Access: reachability, the overlay and the address list (#155)

- **Status:** decided
- **Issues:** #155, #152
- **Date:** 2026-12-14
- **Principles:** ARCH-5, SEC-8, ECO-8, NODE-2
- **Recorded from:** the maintainer's decision in a comment on #155 (2026-12-14). Nothing is implemented.

The proposal of #155 was approved.

- **The optional overlay** (Tailscale, Headscale, WireGuard) is integrated in the first version through a **dedicated Regulus plugin** (ECO-8). The overlay stays optional ([direction](../direction/0152-regulus-access-direction-not-final-epic.md)): a direction of 2026-11-13 in a comment on #152 that made it mandatory was not kept.
- **The address list on the phone** is signed by the hub with the group's CA and synchronized on every connection and after a failover (applies SEC-8: the phone checks it against the pinned CA).
- How the list is used at home is [#162](0162-access-local-network.md); several gateways in the list is [#161](0161-access-gateway.md).
