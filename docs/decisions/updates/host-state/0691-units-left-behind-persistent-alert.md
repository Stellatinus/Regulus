# Units left behind by an update are a stored alert, not only a notice (#691)

- **Status:** partly done
- **Issues:** #691, #690, #254
- **Date:** 2026-12-22
- **Principles:** UPD-1, UPD-4, UPD-6, UX-2, UX-3, SEC-10, SEC-4, SEC-6, SEC-12, ARCH-4, ARCH-6, NODE-6, ENG-1

**Why the notice vanished.** The notice of [#254](0254-updates-what-update-leaves-behind-shown-not-rewritten.md) was not a record: `GET /api/updates` compared this version's units with the machine's at each read (`hostsync.UnitDrift`), and nothing stored the answer. The update helper restarts the new hub, watches its health, and only when it stops runs `host-sync` (`ExecStopPost=+`), which writes the missing units into `/etc/systemd/system`. A unit with a copy there is not reported. So a page read between the restart and the end of the helper listed the missing units, and the next read, after a reload, listed nothing. Reproduced by `internal/hostsync/drift_reproduce_test.go`; not reproduced on a real updated hub.

**Decisions** (the alert layer of #690 is not built; this is the smallest part of it, on the alerts that exist):

1. **A condition of the alert engine**, `units_behind` (warning, at once), stored in `alerts` with the unit names and the command in its arguments. One per machine: `hub:units` for the hub, `agent:<id>:units` for an agent that reported units missing or different (#643); `inactive` is an administrator's matter and is not alerted. The hub names only units it knows and puts an agent's version into the command only after parsing it (ARCH-4).
2. **Unknown is not fine** (UX-2): an agent that is offline or does not report, and a hub that does not install its updates from the dashboard, keep the alert as it is.
3. **Closed by the hub** (reason `recovered`) after a minute of matching units. When the names or the command change, the old alert is closed as `replaced` and a new one opens, so each text and its dismissals stay together.
4. **Dismiss is per user** (the maintainer's decision on #690): `alert_dismissals`, replicated (NODE-6); the alert stays open for the others.
5. **The log keeps the whole text** (SEC-4): the audit entries of opening, closing and dismissing hold units and command in full (up to 4000 characters, not the usual 200), and so does the hub's log line. The commands hold no secret; an agent's has placeholders (SEC-6, SEC-12).
6. **Who sees it:** `core.update` (with `alerts.read` for the API), as #690 proposes.
7. **Shown** on the Updates page (every machine) and on the node's page (that machine), by one component. The fixed top-left card of #690, the bell of #533 and a link to the exact element are not built.

**Rejected:** not opening the alert until `host-sync` has run (the hub cannot tell when it has, and the text that was on screen would again be nowhere); a store of its own for notices (ARCH-6: the alerts already persist, resolve and are delivered).

**Consequence.** An update that adds only units `host-sync` writes leaves a closed alert that says the units match again, and the email or webhook channels hear of both changes.

**Existing installations:** nothing is added outside the executable. The new table is a migration the hub applies at start (expand-only), and the rule is written at start if it has no row.

**Not verified** on a real machine.
