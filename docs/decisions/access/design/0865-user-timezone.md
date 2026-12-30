# Per-user time zone, browser fallback, and quiet hours (#865)

- **Date:** 2026-12-29
- **Status:** accepted
- **Issues:** #865
- **Principles:** `ARCH-9`, `NODE-6`, `UPD-4`, `UPD-5`, `UX-1`, `UX-2`, `UX-3`, `ENG-3`

## Context

`user_profiles` already held `timezone`, `quiet_start`, and `quiet_end`, and `notify.InDailyWindow` / `notify.IsQuiet` implemented the IANA DST rule (spring-forward gap advances to the first valid instant; fall-back fold selects the first occurrence). Two parts were open before #865 could be closed:

1. When a user leaves their account time zone unset (automatic), the server had no record of the user's browser time zone for server-side quiet hours.
2. Quiet hours in the Account → Time zone tab were locked (`Availability state="alpha"`), and the maintenance window in Updates did not show the equivalent time in the user's zone.

## Decision

1. **Storage & default:** Keep `timezone` (explicit IANA zone) and add `browser_timezone` (expand-only migration `0056_user_browser_timezone.sql`) on `user_profiles`, updated on login from `X-Regulus-Timezone`. When `timezone` is empty, `EffectiveTimezone` uses `browser_timezone` (automatically adapting when the user logs in from another country) and falls back to the hub's local time zone.
2. **Quiet hours vs maintenance window:**
   - Notification quiet hours are evaluated in the user's effective time zone (`notify.IsQuiet`). Non-critical notifications (`Level != LevelCritical`) are held when all matching recipients (or all configured quiet-hour profiles for broadcast channels) are in quiet hours.
   - The update maintenance window remains evaluated in its configured hub/system time zone (`window_timezone`, defaulting to hub local time), and the dashboard displays the converted window in the user's effective time zone when they differ.
3. **DST rule:** Standard IANA `time.LoadLocation` via `notify.InDailyWindow` (spring-forward gap -> first valid instant after gap; fall-back fold -> first occurrence).
