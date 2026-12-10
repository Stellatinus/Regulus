-- regulus:reader-min 25
-- The S.M.A.R.T. health of the physical disks (#149, docs/disk-health.md).
--
-- smart_agents is what each server last said about reading its disks: the
-- state (ok, no_helper, not_granted, smartctl_missing, helper_failed, ...),
-- the version of the report and when the hub received it, so the page can
-- say why a server shows no health even while it is off.
--
-- smart_disks is the last reading of each disk, by the identity key of #148
-- (internal/diskid; a disk that cannot be identified has a per-server slot
-- key), with the server and device it was read on.
--
-- smart_samples is the history of each disk, one row per kept sample: at is
-- the hub's time in Unix seconds, values the JSON list of what the drive
-- reported ({metric, source, raw, normalized}, the source naming the
-- attribute). A sample older than 90 days is thinned to one a day (daily = 1
-- on the one kept); the rest older than disk_health_retention goes.
--
-- It only adds tables, so the previous release starts on a database that has
-- them (docs/updates.md).
CREATE TABLE smart_agents (
    agent_id      TEXT    PRIMARY KEY,
    state         TEXT    NOT NULL,
    smart_version INTEGER NOT NULL,
    message       TEXT    NOT NULL DEFAULT '',
    reported_at   INTEGER NOT NULL
) STRICT;

CREATE TABLE smart_disks (
    identity_key  TEXT    PRIMARY KEY,
    agent_id      TEXT    NOT NULL,
    device        TEXT    NOT NULL,
    vendor        TEXT    NOT NULL DEFAULT '',
    model         TEXT    NOT NULL DEFAULT '',
    transport     TEXT    NOT NULL DEFAULT '',
    size_bytes    INTEGER NOT NULL DEFAULT 0,
    status        TEXT    NOT NULL,
    protocol      TEXT    NOT NULL DEFAULT '',
    verdict       TEXT    NOT NULL DEFAULT '',
    message       TEXT    NOT NULL DEFAULT '',
    block_size    INTEGER NOT NULL DEFAULT 0,
    values_json   TEXT    NOT NULL DEFAULT '[]',
    read_at       INTEGER NOT NULL,
    last_sample   INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE INDEX smart_disks_by_agent ON smart_disks (agent_id);

CREATE TABLE smart_samples (
    identity_key TEXT    NOT NULL,
    at           INTEGER NOT NULL,
    agent_id     TEXT    NOT NULL,
    verdict      TEXT    NOT NULL DEFAULT '',
    block_size   INTEGER NOT NULL DEFAULT 0,
    values_json  TEXT    NOT NULL,
    daily        INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (identity_key, at)
) STRICT, WITHOUT ROWID;

-- Pruning and thinning go by age across all disks.
CREATE INDEX smart_samples_by_at ON smart_samples (at);
