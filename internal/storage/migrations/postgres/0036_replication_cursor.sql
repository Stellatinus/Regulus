ALTER TABLE replication_state
    ADD COLUMN last_applied_seq BIGINT NOT NULL DEFAULT 0;
