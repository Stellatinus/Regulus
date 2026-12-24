# The cluster trust root and the hub-to-redundant channel (#107)

- **Status:** decided
- **Issues:** #107
- **Date:** 2026-12-15 (approved by the maintainer 2026-12-14)
- **Principles:** SEC-1, SEC-3, SEC-4, SEC-6, SEC-7, SEC-8, SEC-12, ARCH-5, NODE-2, NODE-7, UPD-2, ENG-1, ENG-6, ENG-7
- **Answers:** question 1 ("Trust") of #101

The maintainer chose three things on 2026-12-14 (comment on #107): **delegation** by an intermediate certificate signed by the cluster root; **gRPC over TLS 1.3 with mutual TLS, started by the redundant hub**; **automatic renewal and revocation**. This file records them with the details they need, the other options that were rejected, the threat model and the lifecycle. The details (validity times, the shape of the signed statements) are proposed for the maintainer to validate; every number is a proposal, not a measurement (ENG-1). When it was written nothing existed in the code (see "Choices made in #1075" for what has changed since). Guide: [hub-redundancy.md, section 5](../../../hub-redundancy.md#5-trust-and-the-secure-channel-107).

## What exists today (read from the code)

- The hub creates one CA (`pki/ca.crt`, `ca.key`, P-256, 20 years) and every agent **pins its fingerprint**. Agent client certificates last 5 years and are renewed with a new key in the last 365 days (#128, #653). Every certificate has one **kind** (`regulus:<kind>:<id>`) and each service accepts only its own (#316, SEC-3).
- The hub's listener certificate is signed directly by the CA, valid one year, made again at every start and replaced 30 days before it ends.
- **An agent of today refuses a hub whose leaf is signed by an intermediate.** `verifyPinned` (`internal/pki/agent.go`) takes the pinned CA from the chain the hub sends and verifies the leaf against it **with no pool of intermediates**. This matters for the design: see "Agents that cannot follow".

## 1. The trust model: B, delegation

**Chosen: B.** The cluster root stays with the active hub. Each redundant hub receives, in advance, an **intermediate certificate** that the root signed for a key the redundant hub generated itself. Agents keep pinning the **root fingerprint** they pin today, so no agent that is enrolled has to change.

- **The intermediate** is a CA certificate with a new kind, `hub-delegation` (added to `internal/pki/kind.go`, as #316 requires), path length 0 (it can sign leaves, never another CA), the hub's id, and a validity (proposal: 90 days, renewed at one third left). Its private key is made on the redundant hub and never leaves it; the root signs a request.
- **What a delegated hub may issue**: its own listener certificate (kind `hub`) and agent client certificates (kind `agent`: enrollment and renewal, #128), so a redundant hub that took over can keep enrolling and renewing. It cannot issue a delegation, so it cannot create another hub.
- **What agents verify** (`verifyPinned` extended): the chain is leaf, intermediate, root; the root has the pinned fingerprint; the leaf has the kind `hub`; an intermediate has the kind `hub-delegation`, path length 0, is in date and is not on the revocation list (section 6); the hub id of the delegation is one of the hubs in the agent's ordered list. A leaf signed directly by the root is accepted as today.
- **Rejected A, shared CA.** Copying the CA key (even encrypted) to the redundant hub makes a second machine that can mint any certificate for the group, the key's life cannot be limited, and a stolen redundant hub is then as valuable as the primary. The maintainer's reason for B.
- **Rejected C, a pre-distributed fingerprint of the standby's CA.** An agent would pin two roots; every new redundant hub is a new fingerprint to push to every agent *before* it is needed, and the pins grow with every replacement. It also breaks the single pin of SEC-3 and "the pinned CA only signs one hub's certificates".
- **Rejected D, a leaf signed in advance by the root for the redundant hub.** An agent of today would accept it, but an agent that does not understand terms cannot be protected from a hub that is not the current one (NODE-2): it would follow a stale hub. Failover for an agent has to be a feature that agent *has*, so the leaf adds nothing but a second mechanism.

## 2. Agents that cannot follow

An agent built before delegation (and terms) support refuses a delegated hub, and must not follow a hub change at all, because it cannot check the term (NODE-2): temporary unavailability is preferred to two active hubs. This is not a bug to work around.

- Such an agent keeps working with the active hub exactly as today.
- The hub shows it as **"not failover-capable"** (not reported, never ok: UX-2, UPD-2) in the readiness view of a redundant hub and in the pre-flight of a planned switch (#977). It is updated first (UPD-7): hub, then its nodes.
- The `hub-delegation` kind and the verification change are add-only on the wire; an agent updated before its hub loses nothing.

## 3. Cluster identity across a change of the active hub

- **What agents pin:** one value, the root fingerprint. It does not change when the hub changes.
- **A replacement with its data (T4 of [the role table](../roles/0104-node-roles-and-state-machine.md))** keeps the same root. In the guided, mutually approved switch (#977) the root key is sent, sealed and over the channel, to the new active hub, which then **issues new delegations** for the redundant hubs; the old hub's copy of the key is deleted, and its own delegation revoked or kept, by the administrator's choice of its new role. The root key is never on two hubs at once after the switch.
- **A clean start** (no data) is a new CA and so **a different group**: agents refuse it (their pin does not match) and must be enrolled again through the guided procedure, with an explicit warning (maintainer, #109; NODE-7).
- **A failover (the active hub is gone)** leaves the root key where it was: on the old hub. The redundant hub works on its delegation. While it does, it cannot make delegations (no new redundant hub can be paired) and it must be renewed by the root holder, which is not there. See section 6.

## 4. The hub-to-redundant channel

- **Transport:** the gRPC over TLS 1.3 with mutual TLS that the agents use. **No MQTT:** a broker is a new dependency and a new single point of failure for a channel whose whole point is to survive one (ENG-7); no case was found that gRPC does not cover.
- **Who starts it:** the redundant hub dials the active hub (ARCH-5). The active hub already listens for agents; the channel is **a new service on the same listener, not a new port**, and every method of it is gated by a new kind, `replication` (the client certificate of the channel). It is **off until a redundant hub is paired** (SEC-1) and a certificate of any other kind is refused before anything else is read.
- **Mutual authentication:** the active hub's listener certificate is checked against the pinned root by the redundant hub, exactly as an agent does; the redundant hub presents its `replication` certificate, signed by the root and bound to its hub id.
- **Pairing** uses the promotion token of #105: the candidate generates it, the administrator enters it on the active hub with step-up (SEC-4). The hub signs the delegation and the channel certificate only then. The audit entry records the action and the names of the fields, never the token (SEC-12).
- **Keepalive and reconnection:** the numbers and the rule of `internal/protocol/keepalive.go` (the hub's minimum never above the redundant hub's interval); reconnection with back-off. Every size and rate on the channel has a bound; over a bound the newcomer is refused and the answer says so (ENG-6).
- **Rotation:** the channel certificate is renewed together with the delegation (section 6). A rotation is a new certificate on the next reconnect, never a change of the pin.
- **Resources:** the channel carries a change log (#106). The target is a Raspberry Pi class machine (ARCH-8); the cost of the channel on one is **not measured**.

## 5. Announcing a hub change, and the promotion token

- **The signed statement.** `(term, hub id, addresses, issued_at)` signed by the key of the hub that is to be the active one, with its chain attached. An agent accepts it only if the chain verifies as in section 1, the `term` is **strictly higher** than the highest it has seen, and nothing was revoked. The same term with another hub id is refused and shown as a conflict. A planned change (#977, #109) is signed by the old hub and sent over the connection the agent already has; in a failover the new hub presents it at connection. **The decision to switch** is the rule of #108, not this file's: the statement only proves who the hub is and in which term.
- **Replay.** Strictly increasing terms make an old statement worthless (NODE-2). No clock is needed.
- **What the promotion token proves.** It proves that the person at the candidate's console and the person at the active hub are the same: it links two machines through a human. It does **not** prove anything about the candidate's software. So it is: random, at least 128 bits, stored hashed on the hub (as enrollment tokens are), single use, valid at most 6 hours (maintainer, #103), **bound to the candidate's agent id and to a fingerprint of the key it made for the request**, shown once (SEC-6), limited in attempts, and entering it needs step-up and an audit entry. A short code derived from the candidate's key is shown on both sides to compare by eye, so a token used with a different machine is noticed.

## 6. Certificate lifecycle

| Step | Rule (proposal unless said) |
|---|---|
| Creation | The redundant hub makes its key and a request; the root signs the delegation. A private key never travels. |
| Renewal | Automatic, over the channel, when a third of the validity is left (maintainer: renewal wanted). If the channel is down for the whole validity, the delegation **expires and the redundant hub cannot take over**; the replication health shows the date, and the out-of-band channel (#112) warns well before. |
| Revocation | When a redundant hub is demoted or replaced (T6, T8), the root signs a **revocation statement** with the delegation's serial and the term. It is carried like the announcements, agents keep a **bounded** list (ENG-6) and refuse a listed delegation; the node's key is deleted from it. Go's verification does not check revocation, so this is in `verifyPinned`. |
| A retired hub brought back | Its term is old, so an agent that knows the newer term refuses it. An agent that never learned the new term (it was off for long) can still accept an unrevoked delegation **until it expires**: the validity is the bound of that risk, so it is short on purpose. |
| Expiry of agent certificates in an outage | Agent certificates last 5 years and renew in the last 365 days; only a hub outage longer than that year can expire one, and the agent then has to enrol again. |
| **The root holder is lost** | The root key is on the active hub **and in its encrypted backup** (`pki/` is in the backup, `docs/backup.md`). Restoring that backup onto another hub makes it the root holder; the old delegations stay valid and are re-issued. If there is no backup, the group has to be enrolled again with a new CA (NODE-7); say so in the documentation. |

## 7. Threat model

| Threat | What an attacker gets | Mitigation |
|---|---|---|
| A stolen agent | Its own certificate and key | Revocation at the hub as today (#391); no hub capability, the agent holds no delegation |
| A stolen redundant hub | A delegation and its key, a copy of the data and the secrets | The delegation is revoked and short; path length 0 means no other CA; its key is sealed on disk; it cannot sign an announcement for a term it was not given (a higher term needs the rule of #108 on the agent's side). **Residual:** the copy of the data is exposed: it is encrypted at rest as the hub's is (SEC-6) and the secrets were made again for it (#103, point 7) |
| A stolen promotion token | A pairing | Single use, bound to one agent id and one key, at most 6 hours, step-up needed on the active hub, the code compared by eye |
| A network attacker: man in the middle | Nothing | Mutual TLS 1.3 with a pin; no certificate check is skipped (SEC-3, SEC-7) |
| A network attacker: replay | Nothing | Strictly increasing terms; no clock |
| A network attacker: partition | The hubs cut off from each other | A majority is needed for an automatic failover (NODE-2, #108): availability is given up, never a second active hub |
| A node that announces itself as a hub | Nothing | It has no chain to the pinned root, or the wrong kind, or an unknown hub id |
| The administrator's password phished | The pairing of a hub they control | Step-up with the second factor, the confirmation of SEC-4 and an audit entry; the password alone is not enough |
| A retired hub brought back online | Possibly agents that missed the change | Fenced by the term, revoked, short validity (section 6); it starts read-only (T9) |
| A compromised active hub | Everything the group trusts | Out of scope of this design: the active hub **is** the root of trust; the mitigation is the root custody of section 6 and the backup |

## 8. Hardware

The design uses what a Raspberry Pi Zero 2 W already runs (TLS 1.3, ECDSA P-256, gRPC); it adds no dependency (ENG-7). It was **not measured** on that machine; [#1080](https://github.com/Stellatinus/Regulus/issues/1080) asks for the measurement of a hub. Microcontroller hubs are in the backlog (#113) and do not constrain this.

## Choices made in #1075

- **Serials live in the audit log** (`replication_paired`, `delegation_renewed`), not in a new table: they are only needed to name a delegation in a revocation (SEC-12: a serial is not a secret).
- **A revocation unpairs the hub**, so no new delegation or data reaches it; a revoked or removed agent is refused the channel too (SEC-1). Pairing it again takes a new token and step-up.
- **The signed statement is kept** in the node state record, to be sent later. It is not sent to agents yet, and no route or command revokes.
- **A failed renewal** waits 1 minute, then twice as long, up to 1 hour (ENG-6).
- **A restore does not make a CA**: the check only loads it, and `regulus restore` prints the fingerprint for a person to compare (SEC-3, NODE-7). The dashboard restore does not print it.

## Implementation issues

[#1072](https://github.com/Stellatinus/Regulus/issues/1072) kinds, delegation and verification; [#1073](https://github.com/Stellatinus/Regulus/issues/1073) the channel and pairing; [#1074](https://github.com/Stellatinus/Regulus/issues/1074) signed statements and the term check; [#1075](https://github.com/Stellatinus/Regulus/issues/1075) renewal, revocation and the root key. Related: #105 (the promotion flow), #106 (replication), #108, #109, #977.

## Not verified

Everything here is design. The behaviour of an agent of today against a delegated hub is read from `verifyPinned`, not run. Each implementation issue ends with a test against real certificates; a run on real machines needs a `[Test]` issue (ENG-1).
