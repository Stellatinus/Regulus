-- regulus:reader-min 33
-- Disk usage by service, per-disk kernel I/O counters, per-service cgroup v2
-- I/O accounting and approximate service directory space (#151,
-- docs/disk-usage.md). Expand-only: adds new tables so the previous release
-- starts cleanly.

CREATE TABLE disk_usage_agents (
    agent_id                 TEXT    PRIMARY KEY,
    usage_version            INTEGER NOT NULL,
    boot_id                  TEXT    NOT NULL DEFAULT '',
    cgroup_io_state          TEXT    NOT NULL DEFAULT '',
    services_io_truncated    INTEGER NOT NULL DEFAULT 0,
    services_space_truncated INTEGER NOT NULL DEFAULT 0,
    space_collected_at       BIGINT  NOT NULL DEFAULT 0,
    reported_at              BIGINT  NOT NULL
);

CREATE TABLE disk_io_totals (
    identity_key         TEXT   PRIMARY KEY,
    agent_id             TEXT   NOT NULL,
    device               TEXT   NOT NULL,
    last_boot_id         TEXT   NOT NULL DEFAULT '',
    last_raw_read        BIGINT NOT NULL DEFAULT 0,
    last_raw_write       BIGINT NOT NULL DEFAULT 0,
    last_raw_read_ios    BIGINT NOT NULL DEFAULT 0,
    last_raw_write_ios   BIGINT NOT NULL DEFAULT 0,
    cumulative_read      BIGINT NOT NULL DEFAULT 0,
    cumulative_write     BIGINT NOT NULL DEFAULT 0,
    cumulative_read_ios  BIGINT NOT NULL DEFAULT 0,
    cumulative_write_ios BIGINT NOT NULL DEFAULT 0,
    updated_at           BIGINT NOT NULL,
    last_sample          BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX disk_io_totals_by_agent ON disk_io_totals (agent_id);

CREATE TABLE disk_io_samples (
    identity_key TEXT    NOT NULL,
    at           BIGINT  NOT NULL,
    agent_id     TEXT    NOT NULL,
    read_bytes   BIGINT  NOT NULL,
    write_bytes  BIGINT  NOT NULL,
    read_ios     BIGINT  NOT NULL DEFAULT 0,
    write_ios    BIGINT  NOT NULL DEFAULT 0,
    daily        INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (identity_key, at)
);

CREATE INDEX disk_io_samples_by_at ON disk_io_samples (at);

CREATE TABLE service_io_totals (
    agent_id         TEXT   NOT NULL,
    unit             TEXT   NOT NULL,
    disk_key         TEXT   NOT NULL,
    device           TEXT   NOT NULL DEFAULT '',
    last_boot_id     TEXT   NOT NULL DEFAULT '',
    last_raw_read    BIGINT NOT NULL DEFAULT 0,
    last_raw_write   BIGINT NOT NULL DEFAULT 0,
    cumulative_read  BIGINT NOT NULL DEFAULT 0,
    cumulative_write BIGINT NOT NULL DEFAULT 0,
    updated_at       BIGINT NOT NULL,
    last_sample      BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (agent_id, unit, disk_key)
);

CREATE TABLE service_io_samples (
    agent_id    TEXT   NOT NULL,
    unit        TEXT   NOT NULL,
    disk_key    TEXT   NOT NULL,
    at          BIGINT NOT NULL,
    read_bytes  BIGINT NOT NULL,
    write_bytes BIGINT NOT NULL,
    PRIMARY KEY (agent_id, unit, disk_key, at)
);

CREATE INDEX service_io_samples_by_at ON service_io_samples (at);

CREATE TABLE service_disk_space (
    agent_id     TEXT   NOT NULL,
    unit         TEXT   NOT NULL,
    path         TEXT   NOT NULL,
    kind         TEXT   NOT NULL,
    mount_point  TEXT   NOT NULL DEFAULT '',
    fs_type      TEXT   NOT NULL DEFAULT '',
    device       TEXT   NOT NULL DEFAULT '',
    disk_key     TEXT   NOT NULL DEFAULT '',
    bytes        BIGINT NOT NULL DEFAULT 0,
    status       TEXT   NOT NULL,
    collected_at BIGINT NOT NULL,
    PRIMARY KEY (agent_id, unit, path)
);

CREATE INDEX service_disk_space_by_agent ON service_disk_space (agent_id);
