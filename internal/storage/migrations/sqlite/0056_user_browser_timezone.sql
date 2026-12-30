-- regulus:reader-min 35
-- Browser time zone detected on login for automatic time zone fallback (#865).

ALTER TABLE user_profiles
    ADD COLUMN browser_timezone TEXT NOT NULL DEFAULT '';
