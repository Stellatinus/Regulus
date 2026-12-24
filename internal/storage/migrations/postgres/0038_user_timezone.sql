-- regulus:reader-min 35
-- Per-user IANA time zone and notification quiet hours (#865).
-- Expand-only: adds defaulted columns to user_profiles so older readers
-- continue to start cleanly.

ALTER TABLE user_profiles ADD COLUMN timezone TEXT NOT NULL DEFAULT '';
ALTER TABLE user_profiles ADD COLUMN quiet_start TEXT NOT NULL DEFAULT '';
ALTER TABLE user_profiles ADD COLUMN quiet_end TEXT NOT NULL DEFAULT '';
