# Per-user time zone, quiet hours and maintenance window (#865)

- **Date:** 2026-12-23
- **Status:** Decided
- **Issues:** #865
- **Principles:** `ARCH-6`, `ARCH-9`, `NODE-6`, `SEC-12`, `UPD-4`, `UPD-5`, `UX-1`, `UX-4`, `ENG-4`

## Decision

1. **Storage and fallback:** Each user's preferred IANA time zone (`timezone`) and optional notification quiet hours (`quiet_start`, `quiet_end`, `"HH:MM"`) are stored in `user_profiles` (expand-only migration `0038_user_timezone.sql`), replicated across hubs (`NODE-6`), and edited through `PATCH /api/account/profile`. When `timezone` is unset (`""`), the dashboard falls back to the browser's IANA zone (`Intl.DateTimeFormat`) and then the hub's zone / `UTC`; server-side evaluation falls back to the hub's zone and then `UTC`.
2. **Interpretation of windows:**
   - **Notification quiet hours** are interpreted in the user's effective time zone (`notify.IsQuiet`).
   - **Update maintenance windows** (`update.Settings.WindowTimezone`, persisted under `update.window_timezone`) are interpreted in the hub's configured window time zone, falling back to the hub's local time (`time.Local`) when unset (`ARCH-9`).
3. **Daylight saving time (DST):** Daily windows (`notify.InDailyWindow`) follow standard IANA tzdata rules:
   - On a **spring-forward** gap (a non-existent wall-clock time), the boundary advances to the first valid instant after the gap.
   - On a **fall-back** fold (an ambiguous wall-clock time), the boundary selects the first occurrence.
