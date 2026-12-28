-- regulus:reader-min 35
-- Node type stored in the hub registry (#1014, NODE-3, NODE-6).
ALTER TABLE cluster_nodes ADD COLUMN node_type TEXT NOT NULL DEFAULT '';
