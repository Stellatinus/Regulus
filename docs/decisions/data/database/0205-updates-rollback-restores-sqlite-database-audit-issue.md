# Updates: the rollback restores the SQLite database (audit issue #205)

- **Status:** decided
- **Issues:** #205
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #995
- **Moved from:** `docs/decisions.md`, "Updates: the rollback restores the SQLite database (audit issue #205)" (#990)

A rollback that put back only the program failed in the one case it exists for: the new version migrated the database and then did not come up, and the previous version refuses a database with a migration it does not know (`storage/migrate.go`). For SQLite the root helper now takes a consistent copy before the swap (`storage.SnapshotSQLite`), refuses the update if it cannot, and puts the copy back on a rollback only when the schema moved (`storage.RestoreSQLite`, after stopping the service and removing the write-ahead log, which belongs to the file being replaced). It accepts losing what the new version saved after the copy, and says so in the result. For PostgreSQL it does nothing and the documents tell the administrator to back up first: a server cannot be copied from the helper, and the real answer there is a rule that a release's migrations are ones the previous release can live with, which is not written yet (the strict "unknown migration" check stays).
