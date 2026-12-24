-- regulus:reader-min 35
-- Automation run history and schedule slot tracking (#1168, #476). Expand-only:
-- new tables so an earlier release starts cleanly. Both tables are replicated
-- so history and schedule deduplication survive a failover (NODE-6, ENG-6).

CREATE TABLE automation_runs (
    id            TEXT    NOT NULL PRIMARY KEY,
    automation_id TEXT    NOT NULL,
    version       INTEGER NOT NULL,
    owner         TEXT    NOT NULL,
    trigger_kind  TEXT    NOT NULL,
    trigger_ref   TEXT    NOT NULL DEFAULT '',
    outcome       TEXT    NOT NULL,
    steps         TEXT    NOT NULL,
    started_at    TEXT    NOT NULL,
    ended_at      TEXT    NOT NULL
) STRICT;

CREATE INDEX idx_automation_runs_auto_time ON automation_runs (automation_id, started_at DESC);

CREATE TABLE automation_schedule_state (
    automation_id TEXT NOT NULL PRIMARY KEY,
    last_slot     TEXT NOT NULL,
    updated_at    TEXT NOT NULL
) STRICT;
