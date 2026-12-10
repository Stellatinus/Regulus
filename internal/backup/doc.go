// Package backup makes and restores the encrypted backup file of a hub
// (docs/backup.md, #253): one tar stream, encrypted with a passphrase by age
// (filippo.io/age), holding a manifest, the portable export of the database
// (one JSON-lines file per table, the same for SQLite and PostgreSQL), the
// secret key and the CA directory.
//
// Create writes a backup while the hub runs; Extract decrypts a backup and
// checks every checksum without touching anything of the installation;
// Restore puts one into an empty data directory and database, migrating it
// forward. Keep, List and Prune manage the directory of the hub's own backups
// (data_dir/backups, #651); Stage and ApplyPending are the two halves of the
// restore from the dashboard (check while the hub runs, then import into a
// staging place and swap in the restore mode, undone on failure or after a
// crash). It does not schedule backups, decide when to restore, send backups
// anywhere, serve them over HTTP or ask for a passphrase: the hub
// (internal/hub) and the console command (cmd/regulus) do. It does not back up the configuration files (root
// owns them) and it does not know SQL: reading and writing the tables is
// internal/storage.
package backup
