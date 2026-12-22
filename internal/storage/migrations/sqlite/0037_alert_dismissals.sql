-- regulus:reader-min 35
-- Alerts a user dismissed (#691, #690): hidden for that user while the cause
-- stays. Expand-only: a new table, so the previous release starts cleanly.

CREATE TABLE alert_dismissals (
    alert_id     INTEGER NOT NULL,
    username     TEXT    NOT NULL,
    dismissed_at TEXT    NOT NULL,
    PRIMARY KEY (alert_id, username)
) STRICT;
