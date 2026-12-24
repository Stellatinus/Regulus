-- regulus:reader-min 35
-- Automation definitions v1 (#1167, #476). Expand-only: a new table, so the
-- previous release starts cleanly. Definitions are stored as drafts (enabled=0)
-- until enabled with step-up.

CREATE TABLE automations (
    id          TEXT    NOT NULL PRIMARY KEY,
    name        TEXT    NOT NULL,
    owner       TEXT    NOT NULL,
    version     INTEGER NOT NULL,
    enabled     INTEGER NOT NULL DEFAULT 0,
    definition  TEXT    NOT NULL,
    created_at  TEXT    NOT NULL,
    updated_at  TEXT    NOT NULL
) STRICT;
