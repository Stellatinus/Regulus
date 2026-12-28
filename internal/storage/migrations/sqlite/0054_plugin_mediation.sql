-- regulus:reader-min 35
-- Host API mediation counters and effect records per plugin (#1128, NODE-6, SEC-12).
CREATE TABLE plugin_api_counters (
    plugin_id     TEXT NOT NULL,
    op            TEXT NOT NULL,
    calls         INTEGER NOT NULL DEFAULT 0,
    denied        INTEGER NOT NULL DEFAULT 0,
    last_call_at  TEXT NOT NULL DEFAULT '',
    last_denied_at TEXT NOT NULL DEFAULT '',
    last_audit_at TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (plugin_id, op)
) STRICT;

CREATE TABLE plugin_effects (
    id         TEXT PRIMARY KEY,
    plugin_id  TEXT NOT NULL,
    op         TEXT NOT NULL,
    target_id  TEXT NOT NULL,
    inverse_op TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
) STRICT;

CREATE INDEX idx_plugin_effects_plugin_id ON plugin_effects (plugin_id, created_at DESC);
