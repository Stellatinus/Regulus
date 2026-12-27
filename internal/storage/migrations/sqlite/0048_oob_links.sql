-- regulus:reader-min 35
-- Out-of-band Telegram account links (#1151, NODE-6).
-- Replicated so linked accounts survive hub failover.

CREATE TABLE oob_links (
    user_id   INTEGER PRIMARY KEY,
    username  TEXT    NOT NULL,
    sender_id TEXT    NOT NULL UNIQUE,
    linked_at TEXT    NOT NULL
) STRICT;
