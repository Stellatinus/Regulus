# Hub backup: scheduled and pre-update backups, and the restore from the dashboard (#651)

- **Status:** decided
- **Issues:** #651
- **Date:** 2026-12-10 (first in git history)
- **Principles:** to be filled in by #995
- **Moved from:** `docs/decisions.md`, "Hub backup: scheduled and pre-update backups, and the restore from the dashboard (#651)" (#990)

Steps 4 and 5 of #253; the design and its failure cases are in [Hub backup](../../../backup.md#restore-from-the-dashboard-design-651). Choices, open to correction:

- **The hub restarts inside its own process**, not through systemd: `Serve` returns `ErrRestart`, the hub is closed (database, lock, listeners), `hub.RestoreMode` runs and `hub.RunWithRestore` starts a new hub. No sudo rule, no helper and no unit were added; the hub has no other way to restart itself (it runs as `regulus` with `Restart=on-failure`), and an exit code that relies on systemd would not work without it. The PID stays the same.
- **The restore mode runs at every start** (`regulus hub`), before the database is opened, so a crash in the middle is settled by the next start. An interrupted restore is **undone, never retried** (a restore that killed the process once must not run in a loop); on PostgreSQL, a committed swap (the `_pre_restore_` schema exists) counts as done.
- **Import into a staging place, then swap.** SQLite: a file in `restore-pending/data/`, swapped by renames with `restore-old-<time>/` keeping the previous files. PostgreSQL: a schema `<schema>_restore`, swapped with `ALTER TABLE ... SET SCHEMA` in one transaction that also takes the active-hub advisory lock of the live schema (refused if another hub holds it); the previous tables stay in `<schema>_pre_restore_<time>`. This needs `CREATE` on the database for the hub's user; without it the restore fails at the staging step and nothing changes. The hub never deletes the previous data.
- **Only files kept on the hub** (`data_dir/backups/`) are restored from the dashboard. An upload from the browser is a follow-up: it needs a size limit, a temporary file and the same checks, and the case it serves (a lost disk) has no dashboard anyway.
- **The schedule lives in the database** (`settings`: `backup.schedule`, `backup.passphrase`, `backup.last`), not in `config.yaml`, like the update mode: the dashboard cannot write root's file, and one place per setting. Neither the console nor the TUI shows it yet (they had no backup settings to extend; `regulus backup` stays the console's way).
- **The passphrase is stored sealed with `secret.key`** (`auth.SecretBox`, purpose `regulus backup passphrase v1`). What that protects and what it does not is said next to the field. A backup restored brings its own sealed passphrase and its own `secret.key`, which match.
- **A failed `pre-update` backup does not stop the update**, and a hub without a stored passphrase updates without one (logged; the Settings page of a PostgreSQL hub says so): the decision of #383 stands. The hook is `update.Options.BeforeApply`, in the hub's process before the request file is written; the request, the helper and `pending.json` are unchanged (frozen update contract).
- **Audit codes:** the events are the ones of the design (`backup_created`, `backup_failed`, `backup_deleted`, `backup_restored`) plus `backup_schedule_changed`, `backup_restore_requested` and `backup_restore_failed`. A kept backup uses its own detail codes (`backup_kept`, `backup_kept_failed`) because they carry the kind and the file.
- **One backup or restore at a time**, for the download too: a channel semaphore on the hub; a request gets `409 backup_busy`, the timer and the pre-update backup wait.
- **No migration.** Everything new is in the `settings` table, in files of the data directory the hub creates itself (mode 0700) and in the executable, so an updated installation gets it without `host-sync`.
- **Not verified on a real machine**: systemd, a package install, a large database, a real PostgreSQL server of another host, a browser (the `[Test]` proposed with #651). The Go tests cover every failure case of the design on SQLite and, with `REGULUS_TEST_DATABASE_URL`, on PostgreSQL 16 (run locally for this change).
