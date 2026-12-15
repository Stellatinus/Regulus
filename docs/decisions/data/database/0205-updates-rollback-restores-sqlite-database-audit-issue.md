# Updates: the rollback restores the SQLite database (audit issue #205)

- **Status:** partly superseded
- **Superseded by:** [Updates: a schema range and expand-only migrations (audit issue #247)](0247-updates-schema-range-expand-only-migrations-audit-issue.md) and UPD-5, for the PostgreSQL part: the rule that a release's migrations are ones the previous release can live with is written there, and the strict "unknown migration" check became the `reader_min` range. The SQLite snapshot stands.
- **Issues:** #205
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UPD-5, ENG-5, ARCH-3
- **Contradicts:** ARCH-3, the snapshot and the restore are taken by the separate update helper (being rewritten in #1013)
- **Moved from:** `docs/decisions.md`, "Updates: the rollback restores the SQLite database (audit issue #205)" (#990)

A rollback that put back only the program failed in the one case it exists for: the new version migrated the database and then did not come up, and the previous version refuses a database with a migration it does not know (`storage/migrate.go`). For SQLite the root helper now takes a consistent copy before the swap (`storage.SnapshotSQLite`), refuses the update if it cannot, and puts the copy back on a rollback only when the schema moved (`storage.RestoreSQLite`, after stopping the service and removing the write-ahead log, which belongs to the file being replaced). It accepts losing what the new version saved after the copy, and says so in the result. For PostgreSQL it does nothing and the documents tell the administrator to back up first: a server cannot be copied from the helper, and the real answer there is a rule that a release's migrations are ones the previous release can live with, which [#247](0247-updates-schema-range-expand-only-migrations-audit-issue.md) later wrote (UPD-5; the strict "unknown migration" check became the `reader_min` range).
