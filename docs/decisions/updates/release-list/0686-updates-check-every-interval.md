# The interval of the update check is a setting (#686)

- **Status:** decided
- **Issues:** #686
- **Date:** 2026-12-15
- **Principles:** ARCH-9, ENG-6

The hub looked for new releases every six hours and the value could not be
changed (only `updates.check` on or off). Now the interval is a setting.

## What was decided

- **`updates.check_every`** is the default in the configuration file, with
  `REGULUS_UPDATES_CHECK_EVERY` beside it. The default stays **6 hours**.
- **The dashboard chooses the interval** in Settings, Mesh updates: 1 hour,
  6 hours, 12 hours or a day, saved with `PUT /api/updates/settings`
  (`check_every`) and kept in the hub's database, like the mode and the
  channel. The configuration file is the default and the emergency override
  (ARCH-9), so an interval set in the file wins and the select shows the value
  the hub really uses (`check_every` in `GET /api/updates`).
- **Bounds: one hour to seven days**, refused outside them with a message,
  never silently clamped (ENG-6). Below an hour the anonymous limit of the
  GitHub API (60 requests an hour per address, #447) starts to matter.
- **The stale warning follows the interval.** The threshold is the larger of
  three days and twelve intervals, never more than 30 days
  (`StaleAfterFor`). The meaning of `check_stale` does not change.
- **`GET /api/updates` also says when the next check is** (`next_check`), so a
  person sees it without waiting.
- **The restart rule stays**: after a restart the hub waits out what is left of
  the interval since the last check.

## What was rejected

- A free number of minutes in the file only: an administrator would still need
  the console for a change the page can make, and the value would be invisible
  on the page.
- Clamping a value outside the bounds: a silent change is worse than a refusal.
- A fixed threshold of three days for the stale warning: with a daily interval
  it would never fire, and with a weekly one it would fire on every hub.

## An installation of the previous version

This is a setting with a default, so an updated installation keeps 6 hours and
needs no `host-sync`: `internal/hostsync` has nothing to bring.
