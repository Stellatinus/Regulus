# Regulus Access: direction (not final; epic #152)

- **Status:** decided
- **Issues:** #152
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ARCH-5, SEC-3, NODE-3, SEC-2
- **Moved from:** `docs/decisions.md`, "Regulus Access: direction (not final; epic #152)" (#990)

Agreed in conversation on 2026-11-13, **proposed**, to be confirmed in the design issues of #152. Nothing is implemented. Recorded here so the reasoning is not lost. **Confirmed on 2026-12-14** by the maintainer's decisions on those design issues, one file each in [design](../design/); each point below names the one that settled it. Only the free-tier plugin is not covered by them and stays a direction.

- **The phone connects to the hub, not to the nodes.** It is always the client, so mobile networks and NAT do not matter, and no node opens a new port (ARCH-5). Identity is a device certificate from the group's CA with the key in the Android Keystore; mTLS over TLS 1.3 already encrypts, so no extra encryption layer. mTLS does not depend on the phone's address (SEC-3). *Settled:* [#156](../design/0156-access-protocol-authorization.md) (the `AccessService` ends at the hub) and [#154](../design/0154-access-identity.md) (the identity).
- **Rejected for the first version:** a public Access listener on every node (multiplies the attack surface), and a mandatory overlay network (Tailscale, WireGuard): not needed for security. The overlay stays an optional way not to expose anything. *Settled:* [#155](../design/0155-access-reachability.md) (the overlay through a dedicated plugin).
- **Away from home: the access gateway** (#161), a public node that forwards the phone's connection to the active hub. mTLS stays end to end phone to hub; the gateway holds no secrets. It follows a failover to the redundant hub. Its extra capabilities: notifications (second step) and authentication for other programs (later, **separate design**, because it would make a public machine hold keys). *Settled:* [#161](../design/0161-access-gateway.md) (relay first, chain check, several gateways).
- **At home: the local address first** (#162), as an ordered address list with the CA fingerprint checked on every path; no discovery in the first version. *Settled, with modifications:* [#162](../design/0162-access-local-network.md) (a 1 to 2 second timeout, only on the Wi-Fi networks the person named as home networks, a reachability hint and never a trust rule, SEC-3) and [#155](../design/0155-access-reachability.md) (the list is signed by the hub).
- **Node types** are one role plus capabilities, and every node keeps the same connection to the hub inside; see [node-types.md](../../../node-types.md) (#160). Direct node-to-node links are left for later and, when they exist, are authorised by the hub. *Settled:* #160, decided by the maintainer on 2026-12-13: the hub's registry is the only authority for type and capabilities (NODE-3), with the two keys for exposure (SEC-2).
- **Passkeys (#50)** stay for the web login; Access uses the device key. *Settled:* [#154](../design/0154-access-identity.md).
- **Free-tier cloud servers:** a plugin to measure use and optionally keep a server active (regulus-plugins#4) is only built after the provider's current terms are read.
