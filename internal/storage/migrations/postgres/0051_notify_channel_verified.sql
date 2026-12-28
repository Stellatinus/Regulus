-- regulus:reader-min 35
-- Track last successful test-notification delivery per channel (#1346).
ALTER TABLE notify_channels ADD COLUMN IF NOT EXISTS verified_at TEXT NOT NULL DEFAULT '';
