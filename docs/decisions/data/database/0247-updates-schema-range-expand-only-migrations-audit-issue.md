# Updates: a schema range and expand-only migrations (audit issue #247)

- **Status:** decided
- **Issues:** #247
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UPD-5, UPD-4, ENG-4
- **Moved from:** `docs/decisions.md`, "Updates: a schema range and expand-only migrations (audit issue #247)" (#990)

The strict check ("refuse every migration this binary does not know") made every rollback on PostgreSQL end with a program that cannot start, because the helper cannot copy a database server. Each migration now records `reader_min`, the lowest migration version a binary must know to work on a database that has it; it defaults to the migration's own version (strict, the old behaviour) and an expand-only migration lowers it with `-- regulus:reader-min N`. A binary refuses a database only when an unknown migration needs more than it knows. The rule is that a release's migrations expand and a later release contracts; a test fails for a destructive statement in a migration newer than the baseline unless the migration is strict and listed (`contractMigrations` — migration 0025 (#724) is listed as a pre-1.0.0 exception path of UPD-5 because it rebuilds a table in the same release). `reader_min` is added to `schema_migrations` by the runner, not by a numbered migration, because the runner has to read it before it can judge any migration. **Not done:** the helper does not refuse to update a PostgreSQL hub without a confirmed backup (the Updates page says what a rollback does not restore, and the backup is the administrator's call); the previous release's program is not run against the new schema in CI, only its migrations; the lowest supported schema is not a separate check, since a binary migrates an older database forward.
