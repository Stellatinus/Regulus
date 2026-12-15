# Database: Check now runs the checks of `regulus db check` (#884)

- **Status:** decided
- **Issues:** #884
- **Date:** 2026-12-09 (first in git history)
- **Principles:** ARCH-6, UX-1, SEC-6, ENG-6, ENG-1
- **Moved from:** `docs/decisions.md`, "Database: Check now runs the checks of `regulus db check` (#884)" (#990)

- **A fresh check, not the last one.** `GET /api/database` stays the public boolean of the 15-second background check (the banner needs it while the database is down). Settings, Database, *Check now* calls a new `POST /api/database/check` that connects now and runs `storage.Check`, the same code as `regulus db check` (applies ARCH-6, the command was not copied: `storage.Inspect` turns the `Report` and the error into a list of checks). This replaces what "Check now in three places" (2026-12-08) said the button could not do.
- **Permission: `settings.view`.** The Database category is shown to whoever has it, the answer is read-only, and the check is the same a person with the Database page would otherwise ask an administrator to run by hand. `core.update` was the other candidate and was rejected: it is about installing software, and a custom role may reasonably see Settings and the database state without being allowed to update the hub. The route is a `POST` (it opens a connection and takes the migration lock briefly, so it is not a read to cache or prefetch) and needs a JSON body like every POST; it is not a step-up action because it changes nothing.
- **Codes, never database text.** A failed check carries a code (`auth_failed`, `unreachable`, ...), and the numbers its sentence needs (`min`, `applied`, `known`); the sentence of `Explain` can quote what the server said (a user name, a host, a privilege), so only the command prints it. `Explain` and the `Problem` type of `storage.Check` give both from one place. The address, the user and the database name are not in the answer either. The dashboard has a text for each code in both languages.
- **TLS mode in use.** The configured `sslmode`, plus whether the server reports the connection as encrypted (`pg_stat_ssl` for the connection's backend); when the server cannot say, only the mode is shown.
- **One at a time.** A second request while a check runs gets `409` `database_check_busy`; a check is bounded to 20 seconds. The check takes the migration advisory lock for the privilege test, as the command does.
- Verified in CI on SQLite and on PostgreSQL (the hub and storage tests); not run on a real machine (`docs/verified-systems.md`, Complete).
