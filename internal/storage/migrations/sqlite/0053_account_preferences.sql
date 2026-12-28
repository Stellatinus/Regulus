-- regulus:reader-min 35
-- Per-account dashboard preferences (#1364, ARCH-9, NODE-6).
CREATE TABLE account_preferences (
    user_id     INTEGER PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    preferences TEXT NOT NULL,
    updated_at  TEXT NOT NULL
) STRICT;
