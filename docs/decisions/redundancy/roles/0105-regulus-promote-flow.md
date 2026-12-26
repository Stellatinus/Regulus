# Promotion flow and `regulus promote` (#105)

- **Status:** open
- **Issues:** #105, #102
- **Date:** 2026-12-25
- **Principles:** UX-2, SEC-1, SEC-2, SEC-4, SEC-5, SEC-6, NODE-3, NODE-6, ENG-3

## Context

Turning an enrolled agent into a redundant hub (`T3`) or a new active hub (`T4`), and demoting a hub back to an agent (`T6`, `T8`), needs a user-facing flow (#105, #102). No maintainer decision on #105 is recorded here: [0103](../standby/0103-promote-epic-status.md) still lists it as blocked, and the parts it depends on (roles, pairing, replication, switch) are not built. What follows is what the partial code does today and what is proposed, not an agreed design.

## What the code does today

**Promotion and demotion are not available.** No role transition is wired, so the hub refuses and changes nothing:

- `/api/redundancy/promote`, `.../approve`, `.../cancel` and `/api/redundancy/demote` answer `501` "not available yet". Approve and demote still ask for `hub.promote` and step-up first; no token is consumed and no success is audited (UX-2).
- `AgentService.RequestPromotion` refuses, so `regulus promote request` prints no token. It needs `--hub`.
- `regulus promote approve` and `demote` only say they are not available: an API token cannot pass step-up (SEC-4, SEC-5).
- The key `accept_promotion_autonomously` of `agent.yaml` is read and reported in `Heartbeat`, and has no effect.
- The dashboard has a draft banner (`PromoteBanner`) that no screen mounts.

## Not implemented

- Applying any role transition, and preparing the hub directories on a promoted node (that needs a named root-helper operation, ARCH-3, ARCH-4, with an entry in `host-sync` for existing installations, UPD-1).
- Keeping pending requests in the shared database: the partial code keeps them in one hub's memory, so it must not be enabled before this is done (NODE-6).
- The registry's node roles and hub count (the demotion checks use placeholders).
- A working command line and dashboard for approve and demote, data transfer and clean start.

## Proposed, not agreed

One `regulus promote` command surface; step-up mandatory from the first release (SEC-4); one pending request per group, at most 6 hours, a 192-bit single-use token of which only the SHA-256 hash leaves the candidate; `accept_promotion_autonomously` off by default and changeable only on the node (SEC-2), never replacing step-up or the typed confirmation.
