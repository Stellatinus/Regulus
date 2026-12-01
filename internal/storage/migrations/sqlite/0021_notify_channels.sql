-- regulus:reader-min 15
-- Channels of delivery (#414, docs/alerts.md "Where messages go",
-- docs/notifications.md): where a message about an alert (and later about a
-- failover or an access) is sent, by email or by a signed webhook. It only adds
-- a table, so the previous release starts on a database that has it
-- (docs/updates.md).
--
-- config is JSON with what is not secret (the host and port of the mail
-- server, the sender, the recipients). secrets is the JSON of what is (the
-- SMTP password, the webhook URL and its signing secret) encrypted with a key
-- derived from secret.key (AES-256-GCM); the API never returns it. events is a
-- comma-separated list of the kinds of event the channel takes ('alerts'; later
-- 'failover', 'access'). language is the language of the messages, en or it.
CREATE TABLE notify_channels (
    id         INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL UNIQUE,
    kind       TEXT    NOT NULL CHECK (kind IN ('email', 'webhook')),
    enabled    INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    events     TEXT    NOT NULL DEFAULT 'alerts',
    language   TEXT    NOT NULL DEFAULT 'en',
    config     TEXT    NOT NULL DEFAULT '{}',
    secrets    TEXT    NOT NULL DEFAULT '',
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL,
    updated_by TEXT    NOT NULL DEFAULT ''
) STRICT;
