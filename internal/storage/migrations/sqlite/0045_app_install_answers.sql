-- regulus:reader-min 35
-- Install answers stored by setting id for quick install and profiles (#907).
-- Replicated so answers survive hub failover (NODE-6).

CREATE TABLE app_install_answers (
    node_id      TEXT NOT NULL,
    app_id       TEXT NOT NULL,
    version      TEXT NOT NULL,
    answers_json TEXT NOT NULL DEFAULT '{}',
    secret_ids   TEXT NOT NULL DEFAULT '[]',
    updated_at   TEXT NOT NULL,
    PRIMARY KEY (node_id, app_id)
) STRICT;
