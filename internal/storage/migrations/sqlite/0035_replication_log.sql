-- regulus:reader-min 34
-- Replication change log and peer acknowledgement state (#106, #1082).
-- Expand-only: adds new tables so the previous release starts cleanly.

CREATE TABLE replication_log (
    seq            INTEGER PRIMARY KEY AUTOINCREMENT,
    table_name     TEXT    NOT NULL,
    op             TEXT    NOT NULL CHECK (op IN ('upsert', 'delete')),
    row_key        TEXT    NOT NULL,
    row_image      TEXT    NOT NULL DEFAULT '',
    term           INTEGER NOT NULL DEFAULT 0,
    schema_version INTEGER NOT NULL,
    byte_size      INTEGER NOT NULL,
    created_at     TEXT    NOT NULL
) STRICT;

CREATE INDEX replication_log_by_table ON replication_log (table_name);

CREATE TABLE replication_peers (
    hub_id     TEXT    PRIMARY KEY,
    ack_seq    INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT    NOT NULL
) STRICT;

CREATE TABLE replication_state (
    id            INTEGER PRIMARY KEY CHECK (id = 1),
    resync_needed INTEGER NOT NULL DEFAULT 0 CHECK (resync_needed IN (0, 1)),
    reason        TEXT    NOT NULL DEFAULT ''
) STRICT;
