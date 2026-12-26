-- regulus:reader-min 35
-- Cluster state and per-node role registry (#1248, NODE-2, NODE-3).
-- Replicated so cluster topology and node roles survive hub failover (NODE-6).

CREATE TABLE cluster_state (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    term       INTEGER NOT NULL DEFAULT 1,
    hubs_json  TEXT    NOT NULL DEFAULT '[]',
    updated_at TEXT    NOT NULL
) STRICT;

CREATE TABLE cluster_nodes (
    node_id    TEXT    PRIMARY KEY,
    role       TEXT    NOT NULL DEFAULT 'agent',
    pure_hub   INTEGER NOT NULL DEFAULT 0 CHECK (pure_hub IN (0, 1)),
    updated_at TEXT    NOT NULL
) STRICT;
