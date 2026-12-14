# Hub backup: export in `storage`, stage first, restore at the backup's schema (#407, #408)

- **Status:** decided
- **Issues:** #407, #408
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UPD-5, ENG-5, ARCH-6, ENG-7
- **Moved from:** `docs/decisions.md`, "Hub backup: export in `storage`, stage first, restore at the backup's schema (#407, #408)" (#990)

The design of #253 (docs/backup.md) is implemented for the console. Choices beyond it:

- **The dialects stay in `internal/storage`.** `Export` and `Import` list tables, columns and foreign keys for SQLite and PostgreSQL and order tables by their references; `internal/backup` only knows the file. A new table needs nothing in either place.
- **Stage, then write.** Create stages the parts in a private directory (the manifest, first in the file, needs their checksums); Restore extracts the whole file into a private directory and checks it before it moves or writes anything. The cost is twice the size on disk for the time it runs.
- **The restore starts at the backup's schema and migrates forward**, instead of importing into the newest schema: a release that renamed or rebuilt a table does not have to keep reading old rows. Importing needs only that tables and columns of the file exist in that schema.
- **Sessions and pending logins are not backed up**; the metrics history only on request; `password_resets`, `api_tokens` and `alerts` are, because they are part of the hub's state and the file is encrypted.
- **PostgreSQL is never emptied.** `--force` moves files aside, which a database cannot do; a database with tables is refused.
- **No dependency on `pg_dump` or on a `psql` client**, as decided; the cost is that a huge table is read through the hub's own connection.
- **Not done:** the dashboard (download, passphrase dialog), schedules and retention, the `pre-update` backup, `--with-config`, restore from the dashboard, `backup.create` and `backup.restore` permissions and the other audit events (`backup_created`, ...). All done since: the download, `--with-config`, `backup.create` and the events in [#418](0418-backup-made-from-dashboard.md); schedules, retention, the `pre-update` backup, restore from the dashboard and `backup.restore` in [#651](0651-hub-backup-scheduled-pre-update-backups-restore-from.md).
