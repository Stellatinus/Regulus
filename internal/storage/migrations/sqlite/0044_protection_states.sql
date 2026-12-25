-- regulus:reader-min 35
-- Latest detected protection manager state per server (#762).
-- Replicated so a redundant hub has the same protection state after failover.

CREATE TABLE protection_states (
    node_id          TEXT NOT NULL,
    manager          TEXT NOT NULL,
    backend          TEXT NOT NULL DEFAULT '',
    version          TEXT NOT NULL DEFAULT '',
    state            TEXT NOT NULL DEFAULT 'absent',
    backend_changed  INTEGER NOT NULL DEFAULT 0,
    previous_backend TEXT NOT NULL DEFAULT '',
    observation_json TEXT NOT NULL DEFAULT '',
    updated_at       TEXT NOT NULL,
    PRIMARY KEY (node_id, manager)
) STRICT;
