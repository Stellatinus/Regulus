# The interval of the update check is a setting (#686)

- **Status:** decided
- **Issues:** #686
- **Date:** 2026-12-15
- **Principles:** ARCH-9, ENG-6

The hub looked for new releases every six hours and the value could not be
changed (only `updates.check` on or off). Now the interval is a setting.

## What was decided

- **The dashboard chooses the interval** in Settings, Mesh updates, written as
  hours and minutes. It is **saved as a whole number of minutes** (60 for an
  hour, 150 for two hours and a half), in the hub's database like the mode and
  the channel, and travels as `check_every_minutes` in `PUT /api/updates/settings`
  and `GET /api/updates`. A duration string was rejected: its form (`6h0m0s`)
  did not match the dashboard's, and seconds mean nothing here.
- **The count starts when it is saved.** Saving a new interval stores the
  moment (`update.check_from`); the next check is one interval after that
  moment, the running schedule is counted again at once, and the same interval
  goes on after each check. After a restart the hub waits out what is left
  since the later of the last check and that moment. Saving the mode or the
  channel alone writes nothing for the interval, so it does not pin the default.
- **The configuration file wins** (ARCH-9). `updates.check_every` (a whole
  number of minutes written as a duration, with `REGULUS_UPDATES_CHECK_EVERY`
  beside it) is empty by default, which leaves the choice to the dashboard.
  When it is set, `GET /api/updates` says so (`check_every_locked`), the page
  shows the fields locked with the reason, and a different value sent to the API
  is refused (`update_interval_locked`). A value saved earlier from the
  dashboard is kept but does not count while the file sets one.
- **Bounds: 60 to 10080 minutes** (one hour to seven days), refused outside
  them with a message (`update_interval_invalid`), never silently clamped
  (ENG-6). Below an hour the anonymous limit of the GitHub API (60 requests an
  hour per address, #447) starts to matter.
- **The stale warning follows the interval.** The threshold is the larger of
  three days and twelve intervals, never more than 30 days
  (`StaleAfterFor`). The meaning of `check_stale` does not change.
- **`GET /api/updates` also says when the next check is** (`next_check`), so a
  person sees it without waiting. The hub still adds a small random delay
  (a tenth of the interval at most) after each check, so the time is
  approximate.
- A change of the interval is written to the audit log with the mode and the
  channel.

## What was rejected

- A default of six hours stored in the configuration: it could not tell a value
  the administrator set in the file from the default, so the file could not win.
- A free number of minutes in the file only: an administrator would still need
  the console for a change the page can make, and the value would be invisible
  on the page.
- Clamping a value outside the bounds: a silent change is worse than a refusal.
- A fixed threshold of three days for the stale warning: with a daily interval
  it would never fire, and with a weekly one it would fire on every hub.

## An installation of the previous version

This is a setting with a default, so an updated installation keeps 6 hours and
needs no `host-sync`: `internal/hostsync` has nothing to bring. An older
dashboard that sends no `check_every_minutes` leaves the interval as it is.
