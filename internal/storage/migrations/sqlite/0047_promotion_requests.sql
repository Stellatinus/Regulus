-- regulus:reader-min 35
-- Pending hub promotion requests (#105, NODE-6, ENG-6).
-- At most one pending request per group (id = 1); replicated so pending
-- promotion state survives hub failover.

CREATE TABLE promotion_requests (
    id           INTEGER PRIMARY KEY CHECK (id = 1),
    agent_id     TEXT    NOT NULL,
    agent_name   TEXT    NOT NULL,
    token_hash   TEXT    NOT NULL,
    requested_at TEXT    NOT NULL,
    expires_at   TEXT    NOT NULL
) STRICT;
