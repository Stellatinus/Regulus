-- A third kind of notification channel, 'ntfy' (#725, docs/notifications.md):
-- a push message to a phone through an ntfy server. The kind of a channel is
-- checked by the table, and SQLite cannot change a check, so the table is
-- rebuilt with the same columns and the same rows and a check that also takes
-- 'ntfy'. Nothing else changes, so the previous release starts on this
-- database to read: a row of the new kind is one it does not know how to send, and it
-- skips it. The change is strict (no reader-min): a rollback past it restores
-- the database (docs/updates.md, "Rollback and the schema range").
CREATE TABLE notify_channels_new (
    id         INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL UNIQUE,
    kind       TEXT    NOT NULL CHECK (kind IN ('email', 'webhook', 'ntfy')),
    enabled    INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    events     TEXT    NOT NULL DEFAULT 'alerts',
    language   TEXT    NOT NULL DEFAULT 'en',
    config     TEXT    NOT NULL DEFAULT '{}',
    secrets    TEXT    NOT NULL DEFAULT '',
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL,
    updated_by TEXT    NOT NULL DEFAULT ''
) STRICT;

INSERT INTO notify_channels_new (id, name, kind, enabled, events, language, config, secrets, created_at, updated_at, updated_by)
SELECT id, name, kind, enabled, events, language, config, secrets, created_at, updated_at, updated_by FROM notify_channels;

DROP TABLE notify_channels;

ALTER TABLE notify_channels_new RENAME TO notify_channels;
