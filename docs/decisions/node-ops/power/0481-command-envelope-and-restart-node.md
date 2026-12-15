# A command envelope for nodes, and restarting the hub's server (#481)

- **Status:** decided
- **Issues:** #481
- **Date:** 2026-12-15 (approved by the maintainer 2026-12-13)
- **Principles:** ARCH-3, ARCH-4, ARCH-5, ARCH-6, ARCH-9, SEC-1, SEC-2, SEC-4, SEC-6, SEC-10, SEC-12, NODE-6, UX-1, UX-2, UX-4, UX-7, UPD-1, UPD-2, UPD-4, UPD-6, UPD-8, ENG-1, ENG-5
- **Answers:** the design asked by #481; extends the restart and shut down flow of #705 and #452 ([node power](../../../node-power.md)) and aligns it with SEC-2 (two keys). The full design is [node-commands.md](../../../node-commands.md).

The maintainer approved on 2026-12-13 (comment on #481):

1. One **generic asynchronous command envelope** over the existing hub → agent gRPC stream: `CommandRequest` and `CommandResult` with a request id, an immediate ack, progress and result events, and a timeout.
2. Restarting the **hub's own server** is allowed, with the extra strong warning "The dashboard will go offline during the reboot.", the typed node name and step-up.
3. The mandatory rules for power actions: **step-up re-authentication** (#279), a **confirmation dialog that names the node and asks for its name typed**, **two-key enforcement** (the node refuses when its local `privileged-actions` opt-in is not enabled), and a **mandatory audit entry** for the request and the outcome.

Nothing described here as new is built. What exists today is the flow in [node-power.md](../../../node-power.md).

## Decision

1. **Envelope.** `CommandRequest { request_id, kind, args, deadline }` → immediate `accepted` or `refused {code, args}` → optional progress (at most one per second) → one `success` or `failed {code, args}`. The wire messages stay `Command` and `CommandResult` of the update contract, **add-only**: ack, progress and refusal use unused oneof field numbers, the reserved numbers stay reserved, and no existing field changes meaning (UPD-2). The state machine on the hub is `sent → accepted → running → done | failed | refused | timed_out | connection_lost`.
2. **Deadlines and bounds.** One deadline table in the hub (proposed: ping 5 s, inventory 30 s, apt refresh 2 min, apt upgrade 30 min, apply update 5 min, app request 2 min, host repair 2 min, power: ack 90 s, helper pickup 60 s, outcome 10 min). At most 16 commands in flight per node and 256 on the hub, beyond which new ones are refused with `busy`; at most one state-changing command per node at a time, a newcomer refused with `busy` and the running one never cancelled; read-only commands may run alongside. An update-only session accepts only `ping` and `ApplyUpdate`. Duplicates and late results are ignored and logged; requests are deduplicated by `request_id`. Nothing is resent automatically after a lost connection. The console "Ping" is the link quality probe ([link-quality.md](../../../link-quality.md)) under `servers.ping`.
3. **Two keys (`privileged-actions`).** The capability `privileged-actions` joins the capabilities that need the node's consent (`capability.NeedsConsent`), is listed in `docs/node-types.md` as `consent` and in `docs/node-type-changes.md` as allowed in `allow`, and is off by default (empty `allow`). It can be enabled only with root on the node (`sudo regulus agent allow add privileged-actions`, or `--allow` at install), never by a protocol message; the node reports it in `Hello`/`Heartbeat` and refuses a power command without it with `not_allowed`, whatever the hub says (SEC-2, SEC-10). An agent that does not yet enforce the opt-in is refused with `agent_too_old` for power. This refines the earlier proposal (#164) where `privileged-actions` needed no node consent.
4. **Confirmation and step-up.** Every restart and every shut down requires the node's name typed in the dialog, a recent step-up and the permission `servers.power`; an API token can never step up (SEC-4). For the hub's own server the dialog adds **"The dashboard will go offline during the reboot."** and replaces the old second checkbox with the typed name. The hub's own server remains restarted last (`hub_last`) and the disabled reasons stay, adding `not_allowed`.
5. **Persistence and audit.** The pending power request lives in the shared database (SQLite and PostgreSQL, migration; NODE-6), not only in memory. The helper writes the outcome to a fixed result file on the node before the machine goes down; the agent reports it for the request id when it reconnects, and the hub records it. A request without outcome after 10 minutes is *Did not come back*. Audit entries: existing `node_restart_requested`, `node_shutdown_requested`, `node_power_result`, `node_power_denied`, written once for every request, outcome and refusal, including after a hub restart; detail is node, action and outcome, never secrets (SEC-12).
6. **No new node unit.** The existing power helper units keep the same two fixed operations `system.reboot` and `system.poweroff` (ARCH-4); an existing installation needs no unit change for this design and gets the new table on its first start (UPD-6). Waking a machine (#706) and arbitrary commands remain out of scope.

## Implementation issues

Recorded in [node-commands.md](../../../node-commands.md), milestone M4 proposed: command envelope; two-key `privileged-actions`; restart, shut down and the hub's own server (persistence and outcome); `[Test]` on a real hub and node. Each has a Done when line in the design page.

Everything above is design. Nothing was run (ENG-1).
