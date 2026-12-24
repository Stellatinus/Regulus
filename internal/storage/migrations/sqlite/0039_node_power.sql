-- regulus:reader-min 35
-- The stops and Wake-on-LAN requests asked for from Regulus (#706), so that
-- "off" survives a restart of the hub and a failover. One row per server,
-- removed when it connects again. Expand-only: a new table, so the previous
-- release starts cleanly.

CREATE TABLE node_power (
    agent_id      TEXT    NOT NULL PRIMARY KEY,
    action        TEXT    NOT NULL,
    requested_by  TEXT    NOT NULL,
    requested_at  TEXT    NOT NULL,
    wake_by       TEXT    NOT NULL DEFAULT '',
    wake_at       TEXT    NOT NULL DEFAULT '',
    wake_reported INTEGER NOT NULL DEFAULT 0
) STRICT;
