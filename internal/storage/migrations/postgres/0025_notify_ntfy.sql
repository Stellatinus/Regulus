-- A third kind of notification channel, 'ntfy' (#725, docs/notifications.md):
-- a push message to a phone through an ntfy server. The kind of a channel is
-- checked by the table, so the check is replaced by one that also takes
-- 'ntfy'. Nothing else changes, so the previous release starts on this
-- database to read: a row of the new kind is one it does not know how to send, and it
-- skips it. The change is strict (no reader-min): a rollback past it restores
-- the database (docs/updates.md, "Rollback and the schema range").
ALTER TABLE notify_channels DROP CONSTRAINT notify_channels_kind_check;
ALTER TABLE notify_channels ADD CONSTRAINT notify_channels_kind_check CHECK (kind IN ('email', 'webhook', 'ntfy'));
