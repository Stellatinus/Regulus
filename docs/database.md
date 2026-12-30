# Database

The hub keeps its accounts, sessions, layouts, enrolled agents and update state in one database. Two backends exist: **SQLite**, the default, which needs nothing, and **PostgreSQL**, which you prepare and point the hub at. The administrator chooses between them in the installer ([Installation](installation.md#choosing-the-database), #123); moving existing data from one to the other is `regulus db migrate` ([below](#moving-to-the-other-database), #124). The settings below can also be set by hand.

Both backends run the same code: the tests of the storage, auth, fleet, hub, update and command packages run on SQLite and on PostgreSQL in CI. The PostgreSQL job runs on versions 14 and 16 (14 is the minimum, 16 is the newest we test), and a separate CI job connects with `sslmode=verify-full` and `sslrootcert` to a PostgreSQL 16 that has TLS on (see below). What has **not** been checked yet is a PostgreSQL install through the installer on a real VM, including `--db-local` with `apt`, `postinstall.sh` under `dpkg`, an `apt` upgrade, and a database on another host (tracked in `#1456` and the checklist in `docs/verified-systems.md`).

## Settings

| Key | Environment | Default | Meaning |
|---|---|---|---|
| `database.type` | `REGULUS_DATABASE_TYPE` | `sqlite` | `sqlite` or `postgres` |
| `database.host` | `REGULUS_DATABASE_HOST` | empty | PostgreSQL host (required for `postgres`) |
| `database.port` | `REGULUS_DATABASE_PORT` | `5432` | PostgreSQL port |
| `database.name` | `REGULUS_DATABASE_NAME` | `regulus` | database name |
| `database.user` | `REGULUS_DATABASE_USER` | `regulus` | role the hub connects as |
| `database.password` | `REGULUS_DATABASE_PASSWORD` | empty | **environment only**, see below |
| `database.sslmode` | `REGULUS_DATABASE_SSLMODE` | `prefer` | `disable`, `allow`, `prefer`, `require`, `verify-ca`, `verify-full` |
| `database.sslrootcert` | `REGULUS_DATABASE_SSLROOTCERT` | empty | CA file for `verify-ca` and `verify-full` |
| `database.schema` | `REGULUS_DATABASE_SCHEMA` | empty (`public`) | schema that holds the tables |

All of them need a restart. They appear in `regulus config list`, in the console and in the dashboard settings.

**The password.** It is read only from the environment, in practice from `/etc/regulus/regulus.env` (mode `0640`, `root:regulus`, loaded by the service unit). It is not a YAML key: the hub refuses a `password:` in `config.yaml` (the file is parsed with unknown keys rejected), `regulus config set database.password` refuses with an explanation, and everywhere a setting is shown (`config get`, `config list`, the console, the dashboard) the value appears as `********` when set. Logs and `regulus db check` never include it, and error messages from the database are rewritten so they do not echo connection strings.

**TLS.** The default `prefer` encrypts when the server offers it and does not check the certificate; it is meant for a PostgreSQL on the same machine or a trusted network. For a database on another host use `verify-full` with `sslrootcert`. CI checks that `verify-full` with the right CA connects over an encrypted session, and that it refuses a host name the certificate does not name, a root that did not issue the certificate and a missing root file, without showing the password (`TestPostgresVerifyFull*`, which need `REGULUS_TEST_TLS_URL` and `REGULUS_TEST_TLS_CA` and are skipped without them). That uses a throwaway CA and a certificate for `localhost` on one machine; it does not cover a real remote host, a certificate chain with an intermediate, or `verify-ca`.

## Preparing PostgreSQL

Supported versions: **14 or newer** (14 is in Ubuntu 22.04, 16 in Ubuntu 24.04). `regulus db check` refuses older ones. The tests run on 14 and 16 (matrix in `.github/workflows/ci.yml`).

Run as a PostgreSQL superuser (for example `sudo -u postgres psql`):

```sql
CREATE ROLE regulus LOGIN PASSWORD 'choose-a-long-random-password';
CREATE DATABASE regulus OWNER regulus;
\c regulus
CREATE EXTENSION IF NOT EXISTS citext;
```

- The role must own the database (or at least be able to create tables in the schema). The migrations create tables, indexes and, once, the `citext` extension (account and role names compare without regard to case, like the `COLLATE NOCASE` columns of SQLite). `citext` is a *trusted* extension from PostgreSQL 13, so the owner can create it, but creating it yourself as above avoids needing that. On Debian and Ubuntu it is in `postgresql-contrib` (installed with the server since PostgreSQL 10 packages).
- The extension is created in schema `public`, and `public` stays on the hub's search path even with a custom `database.schema`.
- A custom schema must exist: `CREATE SCHEMA regulus AUTHORIZATION regulus;`. The hub refuses to start if `database.schema` names a schema it cannot see, instead of quietly using `public`.
- If the database is on another host: `listen_addresses` in `postgresql.conf`, a `hostssl regulus regulus <hub address>/32 scram-sha-256` line in `pg_hba.conf`, and the firewall open on port 5432 only from the hub.

Then check it, as root, from the hub machine (it reads `/etc/regulus/regulus.env` for the password):

```bash
sudo regulus db check
```

It connects with the configured settings and prints the backend, the server version, the schema version and whether the role can create tables and the extension, without changing anything that stays. Exit status `0` is usable, `1` is not (the message says what to fix: wrong password, host unreachable, database missing, missing privilege, schema from a newer Regulus), `2` is a usage error.

### The same check from the dashboard (#884)

**Settings, Database, Check now** runs the same checks on demand, with the settings the hub runs on (`POST /api/database/check`, permission `settings.view`; [HTTP API](http-api.md#database-check-884)), and lists each with its result: the engine, whether the database answers, whether the version is supported (PostgreSQL 14 or newer), the privileges (PostgreSQL: create tables and the `citext` extension), the migrations level (applied and known) and the TLS mode (the configured `sslmode`, and whether the server reports the connection as encrypted). It is a fresh check that connects, not the last background check of `GET /api/database` (one boolean, every 15 seconds). The logic is the one of the command, `storage.Check`; `storage.Inspect` only turns its result into the list. The answer never holds the password, the connection string, the address, the user or the database's own error text: a failed check carries a **code** (`auth_failed`, `unreachable`, `database_missing`, `schema_newer`, ...) and the dashboard writes the text, in English and Italian. The command prints the full sentence, which can quote what the server said, and the dashboard does not. One check runs at a time (`409`).
## Moving to the other database

The hub's data moves from SQLite to PostgreSQL or back (#124) in three ways, which run the same code: **Settings → Database** in the dashboard and the **Actions** tab of the console (`d`), which ask the running hub to do it in a maintenance mode, and `regulus db migrate`, which runs with the hub stopped and suits scripts.

### From the dashboard or the console

Who holds the permission `storage.migrate` (administrators by default) sees **Move to the other database** under Settings → Database. The console offers the same action as `d`, when it runs as root or as the hub's user.

1. Fill in the target: for PostgreSQL the host, port, database, user, password, TLS mode, CA file and schema (the password is typed once and never shown again); for SQLite only whether an existing `regulus.db` may be renamed. **Run the checks**: the same list as below, each with its state.
2. **Copy and verify** (the dashboard asks for the password again). The hub goes into **maintenance**: every page can still be read, but every change is refused with a clear message (`503`, code `maintenance`) and a banner says why on every page; the servers are disconnected and connect again by themselves when it ends; the hub's own timers stop. Progress is shown table by table.
3. When the copy is verified the hub **stays in maintenance** and shows the rows and the checksum of every table. **Prepare the switch** (password again) and run the command it shows on the hub's machine: `sudo regulus db switch`. It checks the copy again, writes the settings into `/etc/regulus/regulus.env` and restarts the hub on the new database. The console running as root does this step itself. The hub cannot do it on its own because it runs as the unprivileged user `regulus`.
4. **Cancel** at any point before the switch: the hub leaves maintenance and goes on with its current database. A copy that was already made stays in the target, so a new try needs an empty target (or the rename for SQLite).

Every step is in the audit log (`database_migration_started`, `_verified`, `_failed`, `_cancelled`, `database_switch_prepared`). A switch made while the hub was stopped (from the command line or the console) is recorded as `database_moved` at the next start. A move is refused while an update of the hub or a rollout to the agents runs, and while another hub uses the database.

### From the command line

`regulus db migrate` runs **with the hub stopped**:

```bash
sudo systemctl stop regulus
sudo regulus db migrate --to postgres --db-host db.example.lan --db-sslmode verify-full \
     --db-sslrootcert /etc/regulus/db-ca.pem --check          # the checks only
sudo regulus db migrate --to postgres --db-host db.example.lan --db-sslmode verify-full \
     --db-sslrootcert /etc/regulus/db-ca.pem                  # asks the password, copies, verifies
sudo regulus db switch --no-restart && sudo systemctl start regulus
```

What it does, in order:

1. **Checks**, all shown before anything starts (`--check` stops there; `--json` for scripts): the two backends differ; the hub's database is at the schema of this release; the target answers, is PostgreSQL 14 or newer and the user can create tables and `citext` (the checks of `regulus db check`); the target is empty; the free space in the data directory is at least twice the size of the data; no other hub uses the database. The command takes the data directory's lock, so it refuses to run beside a hub.
2. **The copy**, every table including sessions, pending logins, password-reset links and the metrics history, so users stay signed in. It reads a consistent view of the source and writes the target **in one transaction**: on PostgreSQL the schema is created in that same transaction; on SQLite the new file is built as `regulus.db.migrating` and renamed only at the end. Tables go in the order of their foreign keys; on PostgreSQL the id sequences are moved past the copied ids; foreign keys are checked at the end.
3. **Verification**: before the transaction commits, every table of the target is read back and its row count and checksum (a hash of every row, the same whichever backend gives the values) compared with what was read from the source; any difference rolls everything back. After the commit the source is read again: if it changed meanwhile the migration fails and the copy must not be used.
4. **The switch is prepared, not made**: the target settings, password included, go into `database-switch.json` in the data directory (mode `0600`). `sudo regulus db switch` checks that the target still holds exactly the verified copy, writes the settings into `/etc/regulus/regulus.env` the way the installer does (the password in double quotes, never in `config.yaml`), removes the file and restarts the service (`--no-restart` prints the command instead). `regulus db migrate --switch` does both at once.

**The source is never changed or deleted**, and `secret.key` and `pki/` stay in the data directory, so two-factor secrets and agent certificates stay valid on the new backend. A SQLite target that already has `regulus.db` is refused unless `--move-aside` is given, which renames it to `regulus.db.before-migration-TIME`; a PostgreSQL target with the hub's tables is always refused (Regulus never empties a database).

**The way back** is the untouched source: `sudo regulus db switch --to sqlite` points the settings at the old `regulus.db` again (only `REGULUS_DATABASE_TYPE` changes; the PostgreSQL lines stay, so `--to postgres` returns). Whatever was written to the other database since the move is not in it; to keep it, migrate again instead.

The password is never a flag: `--password-file FILE` or a prompt without echo. It is not printed, and an error from the database is rewritten without it.

## What to back up

With PostgreSQL the data is in the database, but **the key stays on the hub's disk**: the TOTP secrets are encrypted with a key derived from `secret.key` in `data_dir`, and the certificate authority for agents is in `data_dir/pki`. Back up the database **and** `data_dir` together. A database restored without `secret.key` cannot decrypt two-factor secrets.

## The stored metrics history

The table `metric_buckets` (migration 0018, #405) holds the completed buckets of the metrics history in two tiers, 1 minute and 15 minutes (`metrics_retention_1m`, default 3 days; `metrics_retention_15m`, default 90 days; [Configuration](configuration.md)). The hub writes the buckets of all agents in one transaction a minute and deletes the old rows once an hour, 5,000 at a time. A row is about 100 bytes with its index: with the defaults ten servers use about 13 MB and 200 servers about 260 MB (860,000 rows in the 1-minute tier and 1.7 million in the 15-minute tier). The table is the largest one the hub has; the backup of #253 leaves it out by default.

## The disk health history (#149)

Migration 0029 (expand-only, `reader-min` 25) adds `smart_agents` (each server's last state of the S.M.A.R.T. reading), `smart_disks` (each disk's last reading, by identity key) and `smart_samples` (the history: one row per kept sample, primary key identity key and time, the values as JSON, `daily` on the one kept for a day). The hub keeps one sample per disk every `disk_health_interval` (default 1 hour), thins samples older than 90 days to one a day and deletes those older than `disk_health_retention` (default 10 years), once an hour, 5,000 rows at a time. With the defaults a disk has about 2,200 rows for its last 90 days and 365 for each year before. The backup includes the three tables. See [Disk health](disk-health.md).

## Failure behaviour

- At start the hub waits up to 60 seconds for PostgreSQL to answer, then exits with the reason; the service manager starts it again. A database that comes up a little after the hub (after a reboot) needs nobody.
- While running, the connection pool (at most 10 connections, recycled after 30 minutes) opens new connections by itself after PostgreSQL restarts. Requests made during the outage fail with an error; the hub does not exit. Every 15 seconds the hub checks the database, logs **once** when it stops answering and once when it answers again, and reports it in `regulus status` and in the Health section of the console (`check.database`). Those read what the last check recorded and never wait for the database themselves (the one query they make, for the agent certificates, gives up after half a second and counts as the database not answering), so they answer at once even when PostgreSQL drops packets instead of refusing them (#313). The dashboard shows it too: a banner above every page, also before sign-in, says when the database stops answering and when it answers again (in English or Italian, by browser language). It comes from `GET /api/database`, which needs **no login** because the hub cannot check a session while the database is down; it carries one boolean (`ok`) and never the reason, which stays in the log, `regulus status` and the console. `/healthz` still answers `ok`, because the installer and the update helper wait for it and a hub that outlives its database is not dead.

## Migrations

The two backends have their own migration files (`internal/storage/migrations/sqlite` and `.../postgres`) with the same numbers and names, because the SQL dialects differ (types, defaults, how a table is rebuilt). A test applies both and compares tables, columns, null-ability, primary and foreign keys (with their actions) and indexes. Rules that hold on both: each migration runs in a transaction, and a hub refuses to start on a database that has migrations it does not know (written by a newer Regulus). On PostgreSQL the whole run holds an advisory lock, so two hubs that start together on one database (for example a redundant hub, #103) migrate it once, one after the other.

## The inventory of the servers

The table `agent_inventory` (migration 0028, #62) holds the last inventory of each server, one row per agent: the agent id, `inventory_version`, the `fingerprint` the agent worked out, what made it send (`trigger_kind`: `change` when the agent saw the machine change, `request` when the hub or a person asked), when it was taken and received, its size, and the snapshot itself as JSON (`snapshot_json`, at most 224 KiB). A newer snapshot replaces the row; nothing else is kept. It is written by the same writer as the last-seen times, off the agent's stream. The row of a revoked agent stays, as the agent's own row does (removing it is a follow-up). It holds account names, package lists and listening ports, so a backup of the database holds them too.
