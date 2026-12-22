ALTER TABLE replication_state
    ADD COLUMN last_applied_seq INTEGER NOT NULL DEFAULT 0;
