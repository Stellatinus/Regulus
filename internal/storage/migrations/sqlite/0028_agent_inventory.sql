-- regulus:reader-min 25
-- The latest inventory of each server (#62, docs/inventory.md): what its
-- agent read about the machine, kept so that the page opens while the server
-- is offline. One row per server, replaced by each full snapshot.
-- snapshot_json is the InventorySnapshot in the protobuf JSON form;
-- fingerprint lets the hub tell, from the header an agent sends after it
-- connects, whether it needs a new one. It only adds a table, so the previous
-- release starts on a database that has it (docs/updates.md).
CREATE TABLE agent_inventory (
    agent_id          TEXT    NOT NULL PRIMARY KEY,
    inventory_version INTEGER NOT NULL,
    fingerprint       TEXT    NOT NULL DEFAULT '',
    trigger_kind      TEXT    NOT NULL DEFAULT '',
    collected_at      TEXT    NOT NULL,
    received_at       TEXT    NOT NULL,
    size_bytes        INTEGER NOT NULL DEFAULT 0,
    snapshot_json     TEXT    NOT NULL
) STRICT;
