# Hub backup: one `age`-encrypted file, a portable export, restore offline from the console (#253)

- **Status:** decided
- **Issues:** #253
- **Date:** 2026-11-28 (first in git history)
- **Principles:** SEC-8, SEC-6, UPD-5, ENG-5
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Hub backup: one `age`-encrypted file, a portable export, restore offline from the console (#253).** The file holds the database (SQLite `VACUUM INTO`, PostgreSQL exported table by table through the hub's own connection, in one format for both so #124 can reuse it), `secret.key`, `pki/` and a manifest; the metrics tables and the root-owned `config.yaml` and `regulus.env` are left out by default. It is encrypted with a passphrase using `filippo.io/age` (applies SEC-8; no plain option). Scheduled backups and a `pre-update` backup go to `data_dir/backups/`, which also gives PostgreSQL a rollback (#247). Restore runs with the hub stopped, verifies before it writes, migrates an older backup forward and refuses a newer one; agents enrolled after the backup must enroll again. Dashboard restore comes after the console one (done since: [#651](0651-hub-backup-scheduled-pre-update-backups-restore-from.md)). Design in `docs/backup.md`.
