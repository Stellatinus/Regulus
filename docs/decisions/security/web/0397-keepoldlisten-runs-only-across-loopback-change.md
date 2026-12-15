# `keep_old_listen` runs only across the loopback change (#397)

- **Status:** decided
- **Issues:** #397
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UPD-6, SEC-7
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **`keep_old_listen` runs only across the loopback change (#397).** The package keeps `:8080` for a hub that listened on every interface (#197) only when the version being replaced is older than 0.3.0, the first release with the loopback default: `$2` for dpkg, `rpm -q` of the old package in `%pre`. An unknown old version acts as before. Without this check every upgrade read a deleted or commented `listen` line as the old default and wrote `REGULUS_LISTEN=:8080`, reopening the dashboard over plain HTTP.
