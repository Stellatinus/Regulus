-- regulus:reader-min 35
-- Confirmed manager backends per node (#1300, NODE-6).
CREATE TABLE IF NOT EXISTS node_confirmed_backends (
    node_id    TEXT NOT NULL,
    manager    TEXT NOT NULL,
    backend    TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (node_id, manager)
) STRICT;
