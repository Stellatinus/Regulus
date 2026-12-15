# Package script fixes from the audit (#398)

- **Status:** decided
- **Issues:** #398
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ARCH-8, UPD-6, ENG-1
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Package script fixes from the audit (#398).** `postinstall.sh` runs only for `configure`, `1` and `2` (the `abort-*` actions of dpkg exit at once). `preremove.sh` leaves `/etc/regulus/.removed` and `postinstall.sh` treats its presence as a fresh install (enable and start, then delete the marker), because dpkg gives the last configured version to the install that follows a `remove`; a purge deletes the marker. On Debian the group is created first (`addgroup`) and the user joins it (`adduser --ingroup`), so a group left without its user does not stop the install. The `.rpm` depends on `shadow-utils` for `useradd` and `groupadd`. **Accepted: rpm has no purge**, so `rpm -e` leaves `regulus.env` and the other settings files; the package manager convention is that an erase keeps configuration (ARCH-8), and `docs/installation.md` says what to delete. Not checked: the order of `0.1.0-beta.1` and `0.1.0` in the rpm version (nfpm may need a `~`), left to #401.
