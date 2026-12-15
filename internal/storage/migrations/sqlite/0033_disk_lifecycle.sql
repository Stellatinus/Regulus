-- regulus:reader-min 32
-- Disk lifecycle log and metadata (#150). Expand-only: adds disk_metadata
-- and disk_events tables so the previous release starts cleanly.

CREATE TABLE disk_metadata (
    identity_key  TEXT PRIMARY KEY,
    status        TEXT NOT NULL DEFAULT 'active',
    purchase_date TEXT NOT NULL DEFAULT '',
    price_cents   INTEGER NOT NULL DEFAULT 0,
    currency      TEXT NOT NULL DEFAULT 'EUR',
    warranty_end  TEXT NOT NULL DEFAULT '',
    notes         TEXT NOT NULL DEFAULT '',
    retired_at    TEXT NOT NULL DEFAULT '',
    updated_at    TEXT NOT NULL DEFAULT '',
    updated_by    TEXT NOT NULL DEFAULT ''
) STRICT;

CREATE TABLE disk_events (
    id           INTEGER PRIMARY KEY,
    at           TEXT NOT NULL,
    identity_key TEXT NOT NULL,
    event        TEXT NOT NULL,
    agent_id     TEXT NOT NULL DEFAULT '',
    from_agent   TEXT NOT NULL DEFAULT '',
    to_agent     TEXT NOT NULL DEFAULT '',
    actor        TEXT NOT NULL DEFAULT '',
    note         TEXT NOT NULL DEFAULT ''
) STRICT;

CREATE INDEX disk_events_by_identity ON disk_events (identity_key, id);
