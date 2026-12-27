-- regulus:reader-min 35
-- Automatic app update selection and schedule (#587, NODE-6).
-- Replicated so app auto-update choices survive hub failover.

CREATE TABLE apps_auto_update (
    id                   INTEGER PRIMARY KEY CHECK (id = 1),
    apps_json            TEXT    NOT NULL DEFAULT '[]',
    window_hhmm          TEXT    NOT NULL DEFAULT '03:00',
    automation_installed INTEGER NOT NULL DEFAULT 0 CHECK (automation_installed IN (0, 1)),
    updated_at           TEXT    NOT NULL
) STRICT;
