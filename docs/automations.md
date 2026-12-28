# Automations

Automations let an administrator run closed, permission-checked operations across one or more nodes on a schedule, an alert, or a system event (#476, #803).

- **The runtime and model live in Regulus (`internal/automation`).** Regulus validates every automation, checks permissions against the owner's current rights (`SEC-5`), and executes only closed core operations (`ARCH-4`).
- **`Regulus-Automations` is only the store** of ready-made packages (`ECO-1`, `ECO-4`). A package declares its trigger, requirements, and actions; Regulus validates and installs it the same way as hand-written automations.

## Triggers, conditions, and actions

- **Triggers (`v1`):** `schedule.daily` (`HH:MM`), `schedule.cron` (5-field UTC cron), `alert.opened` / `alert.resolved`, and `event.app_update_available` / `event.job_finished`.
- **Conditions:** `always`, `time_window` (`From`–`To` `HH:MM`), `node_online`, `hubs_only`.
- **Closed core actions (`ARCH-4`):**
  - `notify` (`alerts.read` / `notifications`)
  - `node.updates` (`updates.run`)
  - `app.start`, `app.stop` (`apps.manage`)
  - `apps.update` (`apps.manage`) — updates selected apps inside the maintenance window with the guards of [Apps](apps.md) (newer manifest version only, no downgrade to a less stable channel, no new unapproved permissions, rollback if unhealthy).

## Cross-node requirements (`#803`)

An automation may declare `requires`: a list of `(node, kind, name, when_off)` entries for apps, containers, services, or plugins on any enrolled node. Before actions run, the engine checks each requirement and applies its `when_off` policy:

- **`start` (default):** start the dependency if it is off and leave it running.
- **`keep`:** start the dependency if it is off, record the previous state in `automation_keep_state` (`NODE-6`), run the actions, and stop it again afterwards (even across a hub restart/failover).
- **`fail`:** do not start it; fail the run with `requirement_off`.

If a required node is in maintenance mode (`#735`), the engine respects maintenance mode and skips/postpones the run with an audit entry.

## Cross-node transfers (`#803`)

An automation may declare bounded `transfers` (`from`, `to`, relative `path`, `max_bytes` capped at `64 MiB`, max 16 per automation, `ENG-6`). By maintainer decision (`2026-12-14`), transfers run as a closed operation on the root helper/agent with a dedicated permission, size limits, and audit logging (`SEC-4`, `SEC-12`). Until runtime execution (#1402) lands, declaring a transfer passes validation (`regulus automation check`) while enabling or running it is refused (`transfers_not_supported`).

## Persistence and failover (`NODE-6`)

`automations`, `automation_runs`, `automation_keep_state`, and `apps_auto_update` are replicated tables (`ClassReplicated`), so schedules, run history, in-flight `keep` state, and automatic app update selections survive hub failover.

## Automatic app updates (`#587`)

Turning on automatic app updates for the first time in **Apps** warns the administrator (in English and Italian) that `app-auto-update` (`apps.update`) will be installed, requires step-up re-authentication (`SEC-4`) and explicit confirmation (`confirm_install: true`), and atomically creates and enables the automation in `internal/automation`.
