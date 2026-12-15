# The backup is made from the dashboard (#418)

- **Status:** decided
- **Issues:** #418
- **Date:** 2026-11-30 (first in git history)
- **Principles:** SEC-4, SEC-6, SEC-12, ARCH-3, ENG-5, ENG-1
- **Moved from:** `docs/decisions.md`, a bullet under "The core's disk panel is reduced; page-only plugins are listed (0.4.1-beta.3, 2026-11-29)" (#990)

- **#418, the backup is made from the dashboard.** `POST /api/backup` (not `GET`: the passphrase must not be in an address), `backup.create` for admins only, step-up, at least 12 characters, one at a time. *Build in a temporary file, then send,* rather than streaming the encryption into the response: the length is known, a failure is a `500` with a code and not a truncated file the browser saves as if it were good, and `backup_created` can be recorded before sending. The price is one more copy of the database on the data directory's disk for the length of the request (removed with `defer`). *Events:* `backup_created`, `backup_downloaded`, `backup_failed` (the reason stays in the log); the three are grouped as security, because a backup holds every key of the hub. *`--with-config`:* the console reads `config.yaml` and `regulus.env` as root into `config/` entries; **restore never writes into `/etc`**, it writes `data_dir/restored-config/` for the administrator to copy, so a backup cannot overwrite the configuration of a running machine and a restore does not need root. A file named by `--with-config` that cannot be read is an error, never a silent omission. *Not done:* scheduled and `pre-update` backups, restore from the dashboard (steps 4 and 5 of `docs/backup.md`; done since in [#651](0651-hub-backup-scheduled-pre-update-backups-restore-from.md)). Not verified in a browser or on a real machine (a `[Test]` issue).
