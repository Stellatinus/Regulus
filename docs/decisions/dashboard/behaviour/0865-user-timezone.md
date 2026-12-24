# Per-user time zone and the zone of the maintenance window (#865)

- **Date:** 2026-12-23
- **Status:** Decided
- **Issues:** #865
- **Principles:** `ARCH-6`, `ARCH-9`, `NODE-6`, `UPD-4`, `UPD-5`, `UX-1`, `UX-3`, `UX-4`, `ENG-4`

## Decision

1. **Storage and default:** a user's IANA time zone (`timezone`) is kept in `user_profiles` (expand-only migration `0038_user_timezone.sql`), replicated between hubs (`NODE-6`) and edited through `PATCH /api/account/profile`. While it is empty the dashboard uses the browser's zone.
2. **Times shown:** every date and time the dashboard writes goes through `dashboard/src/time.ts`, which uses the account's zone. A zone the browser does not know counts as none.
3. **Maintenance window:** it belongs to the hub, not to one user, so it has its own zone (`update.window_timezone`), chosen next to the window. Empty, the default of every existing installation, means the hub's local time (`ARCH-9`). The zone of whoever saves the window is never applied by itself.
4. **Quiet hours:** `quiet_start` and `quiet_end` (`"HH:MM"`) are stored and `notify.IsQuiet` reads them in the user's zone, then the hub's, then UTC. Nothing calls it yet: the hub sends messages to channels, not to one person, so the dashboard draws the fields locked as Alpha (`UX-3`).
5. **Daylight saving time:** a time the clock skips moves to the first valid instant after the gap; a time it repeats counts the first time (`notify.InDailyWindow`).
6. **Time zone data:** the binary carries Go's `time/tzdata`, used only where the system has no database, so a zone is never refused for a missing package.
