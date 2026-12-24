-- regulus:reader-min 35
-- Remembered previous state for automation requirements with whenOff=keep (#1169, #803).
-- Replicated so a hub restart or failover mid-run restores the previous state (NODE-6).

CREATE TABLE automation_keep_state (
    id            TEXT NOT NULL PRIMARY KEY,
    run_id        TEXT NOT NULL,
    automation_id TEXT NOT NULL,
    node_id       TEXT NOT NULL,
    kind          TEXT NOT NULL,
    name          TEXT NOT NULL,
    created_at    TEXT NOT NULL,
    failed_at     TEXT NOT NULL DEFAULT ''
) STRICT;
