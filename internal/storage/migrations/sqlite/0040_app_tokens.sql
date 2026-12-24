-- regulus:reader-min 35
-- Per-app API tokens (#1103, #731). Expand-only: a new table, so the
-- previous release starts cleanly. Tokens are stored hashed (SHA-256) and
-- replicated for failover (NODE-6, SEC-6).

CREATE TABLE app_tokens (
    app_id     TEXT NOT NULL,
    node_id    TEXT NOT NULL,
    token_hash TEXT NOT NULL,
    created_at TEXT NOT NULL,
    revoked_at TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (app_id, node_id)
) STRICT;

CREATE UNIQUE INDEX app_tokens_token_hash ON app_tokens (token_hash);
