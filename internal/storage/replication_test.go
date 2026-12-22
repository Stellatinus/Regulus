package storage

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func openTestSQLite(t *testing.T, name string) *sql.DB {
	t.Helper()
	db, err := Open(context.Background(), Config{
		DataDir: filepath.Join(t.TempDir(), name),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestEveryLiveTableIsClassified(t *testing.T) {
	ctx := context.Background()
	db := openTestSQLite(t, "schema")
	tables, err := listTables(ctx, db, false)
	if err != nil {
		t.Fatal(err)
	}
	live := make(map[string]bool, len(tables))
	for _, tbl := range tables {
		live[tbl.Name] = true
		if _, ok := ClassifyTable(tbl.Name); !ok {
			t.Errorf("live table %q is not classified in tableClasses (internal/storage/replication.go)", tbl.Name)
		}
	}
	for name := range AllTableClasses() {
		if !live[name] {
			t.Errorf("tableClasses entry %q does not exist in the live schema", name)
		}
	}
}

func TestReplicationLogUnpairedIsNoOp(t *testing.T) {
	ctx := context.Background()
	db := openTestSQLite(t, "unpaired")

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('site', 'home')`); err != nil {
		t.Fatal(err)
	}
	if err := RecordChange(ctx, tx, RecordOptions{Term: 1}, Change{
		Table:    "settings",
		Op:       ReplicationOpUpsert,
		RowKey:   map[string]any{"key": "site"},
		RowImage: map[string]any{"key": "site", "value": "home"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	entries, err := ReadReplicationLog(ctx, db, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("unpaired hub recorded %d entries, want 0", len(entries))
	}
}

func TestReplicationLogUnclassifiedTableRefused(t *testing.T) {
	ctx := context.Background()
	db := openTestSQLite(t, "unclassified")
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()

	err = RecordChange(ctx, tx, RecordOptions{Term: 1}, Change{
		Table:    "nonexistent_table",
		Op:       ReplicationOpUpsert,
		RowKey:   map[string]any{"id": 1},
		RowImage: map[string]any{"id": 1},
	})
	if !errors.Is(err, ErrUnclassifiedTable) {
		t.Fatalf("err = %v, want ErrUnclassifiedTable", err)
	}
}

func TestReplicationLogBoundedCapAndAckPrune(t *testing.T) {
	ctx := context.Background()
	db := openTestSQLite(t, "bounded")
	now := time.Unix(1700000000, 0).UTC()

	if err := PairReplicationPeer(ctx, db, "hub-standby-1", now); err != nil {
		t.Fatal(err)
	}
	if err := PairReplicationPeer(ctx, db, "hub-standby-2", now); err != nil {
		t.Fatal(err)
	}

	bounds := LogBounds{MaxRows: 2, MaxBytes: 1 << 20}
	writeSetting := func(k, v string) {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			t.Fatal(err)
		}
		if err := RecordChange(ctx, tx, RecordOptions{Term: 1, Now: now, Bounds: bounds}, Change{
			Table:    "settings",
			Op:       ReplicationOpUpsert,
			RowKey:   map[string]any{"key": k},
			RowImage: map[string]any{"key": k, "value": v},
		}); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}

	writeSetting("k1", "v1")
	writeSetting("k2", "v2")
	// Third write exceeds MaxRows=2: must succeed without blocking, set
	// resync_needed, and keep the 2 unacknowledged entries intact.
	writeSetting("k3", "v3")

	st, err := ReadReplicationStatus(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if !st.ResyncNeeded || st.PendingRows != 2 || st.PairedPeers != 2 {
		t.Fatalf("status = %+v, want ResyncNeeded=true, PendingRows=2, PairedPeers=2", st)
	}

	// Acking only one peer must not prune entries waiting for the second.
	entries, err := ReadReplicationLog(ctx, db, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if err := AckReplicationPeer(ctx, db, "hub-standby-1", entries[1].Seq, now); err != nil {
		t.Fatal(err)
	}
	st, _ = ReadReplicationStatus(ctx, db)
	if st.PendingRows != 2 {
		t.Fatalf("after 1 peer ack, PendingRows = %d, want 2", st.PendingRows)
	}

	// Acking the second peer up to entries[0].Seq prunes only entries[0].
	if err := AckReplicationPeer(ctx, db, "hub-standby-2", entries[0].Seq, now); err != nil {
		t.Fatal(err)
	}
	st, _ = ReadReplicationStatus(ctx, db)
	if st.PendingRows != 1 {
		t.Fatalf("after both peers ack seq 1, PendingRows = %d, want 1", st.PendingRows)
	}

	// Unpairing all peers clears the log and resync state.
	if err := UnpairReplicationPeer(ctx, db, "hub-standby-1"); err != nil {
		t.Fatal(err)
	}
	if err := UnpairReplicationPeer(ctx, db, "hub-standby-2"); err != nil {
		t.Fatal(err)
	}
	st, _ = ReadReplicationStatus(ctx, db)
	if st.PairedPeers != 0 || st.PendingRows != 0 || st.ResyncNeeded {
		t.Fatalf("after unpairing all peers: %+v", st)
	}
}

func TestReplicationLogReplicaMatchesSourceChecksums(t *testing.T) {
	ctx := context.Background()
	src := openTestSQLite(t, "source")
	dst := openTestSQLite(t, "replica")
	now := time.Unix(1700000000, 0).UTC()

	if err := PairReplicationPeer(ctx, src, "hub-standby", now); err != nil {
		t.Fatal(err)
	}

	tx, err := src.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	opts := RecordOptions{Term: 2, Now: now}

	// 1. Insert settings, update one, delete one.
	for _, kv := range [][2]string{{"a", "1"}, {"b", "2"}, {"c", "3"}} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)`, kv[0], kv[1]); err != nil {
			t.Fatal(err)
		}
		if err := RecordChange(ctx, tx, opts, Change{
			Table:    "settings",
			Op:       ReplicationOpUpsert,
			RowKey:   map[string]any{"key": kv[0]},
			RowImage: map[string]any{"key": kv[0], "value": kv[1]},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE settings SET value = '22' WHERE key = 'b'`); err != nil {
		t.Fatal(err)
	}
	if err := RecordChange(ctx, tx, opts, Change{
		Table:    "settings",
		Op:       ReplicationOpUpsert,
		RowKey:   map[string]any{"key": "b"},
		RowImage: map[string]any{"key": "b", "value": "22"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key = 'c'`); err != nil {
		t.Fatal(err)
	}
	if err := RecordChange(ctx, tx, opts, Change{
		Table:  "settings",
		Op:     ReplicationOpDelete,
		RowKey: map[string]any{"key": "c"},
	}); err != nil {
		t.Fatal(err)
	}

	// 2. Insert a role and permission (tests foreign-key-ordered tables in one batch).
	if _, err := tx.ExecContext(ctx, `INSERT INTO roles (name, description, created_at) VALUES ('ops', 'Operations', ?)`, now.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if err := RecordChange(ctx, tx, opts, Change{
		Table:    "roles",
		Op:       ReplicationOpUpsert,
		RowKey:   map[string]any{"name": "ops"},
		RowImage: map[string]any{"name": "ops", "description": "Operations", "created_at": now.Format(time.RFC3339)},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO role_permissions (role, permission) VALUES ('ops', 'servers.read')`); err != nil {
		t.Fatal(err)
	}
	if err := RecordChange(ctx, tx, opts, Change{
		Table:    "role_permissions",
		Op:       ReplicationOpUpsert,
		RowKey:   map[string]any{"role": "ops", "permission": "servers.read"},
		RowImage: map[string]any{"role": "ops", "permission": "servers.read"},
	}); err != nil {
		t.Fatal(err)
	}

	// 3. Non-replicated table write must be ignored by RecordChange.
	if _, err := tx.ExecContext(ctx, `INSERT INTO metric_buckets (agent_id, tier, start, samples, cpu, load1, mem_used, mem_total, swap_used, swap_total) VALUES ('a1', 1, 100, 1, 10, 0.5, 100, 200, 0, 0)`); err != nil {
		t.Fatal(err)
	}
	if err := RecordChange(ctx, tx, opts, Change{
		Table:  "metric_buckets",
		Op:     ReplicationOpUpsert,
		RowKey: map[string]any{"agent_id": "a1", "tier": 1, "start": 100},
	}); err != nil {
		t.Fatal(err)
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	entries, err := ReadReplicationLog(ctx, src, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 7 {
		t.Fatalf("got %d replication entries, want 7", len(entries))
	}

	if err := ApplyReplicationEntries(ctx, dst, entries); err != nil {
		t.Fatal(err)
	}
	// Applying the same entries a second time must be idempotent.
	if err := ApplyReplicationEntries(ctx, dst, entries); err != nil {
		t.Fatalf("idempotent re-apply: %v", err)
	}

	srcSums, err := ReplicatedTableSums(ctx, src, TypeSQLite)
	if err != nil {
		t.Fatal(err)
	}
	dstSums, err := ReplicatedTableSums(ctx, dst, TypeSQLite)
	if err != nil {
		t.Fatal(err)
	}
	if len(srcSums) != len(dstSums) {
		t.Fatalf("table count mismatch: src=%d dst=%d", len(srcSums), len(dstSums))
	}
	for i := range srcSums {
		if err := SameSum(srcSums[i], dstSums[i]); err != nil {
			t.Error(err)
		}
	}
}

// A row image is JSON: bytes and integers above 2^53 must reach the replica as
// they are in the source.
func TestReplicationKeepsBytesAndLargeIntegers(t *testing.T) {
	ctx := context.Background()
	src := openTestSQLite(t, "source")
	dst := openTestSQLite(t, "replica")
	now := time.Unix(1700000000, 0).UTC()
	stamp := now.Format(time.RFC3339)
	const userID = int64(1)<<53 + 1
	picture := []byte{0x89, 'P', 'N', 'G', 0x00, 0xff}

	if err := PairReplicationPeer(ctx, src, "hub-standby", now); err != nil {
		t.Fatal(err)
	}
	tx, err := src.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()

	record := func(table string, key, image map[string]any) {
		t.Helper()
		cols := slices.Sorted(maps.Keys(image))
		args := make([]any, len(cols))
		marks := make([]string, len(cols))
		for i, c := range cols {
			args[i], marks[i] = image[c], "?"
		}
		q := `INSERT INTO ` + table + ` (` + strings.Join(cols, ", ") + `) VALUES (` + strings.Join(marks, ", ") + `)`
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
		if err := RecordChange(ctx, tx, RecordOptions{Term: 1, Now: now}, Change{Table: table, Op: ReplicationOpUpsert, RowKey: key, RowImage: image}); err != nil {
			t.Fatal(err)
		}
	}
	record("users", map[string]any{"id": userID}, map[string]any{
		"id": userID, "username": "ada", "password_hash": "x", "role": "admin", "created_at": stamp,
	})
	record("user_profiles", map[string]any{"user_id": userID}, map[string]any{
		"user_id": userID, "picture": picture, "picture_type": "image/png", "updated_at": stamp,
	})
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	entries, err := ReadReplicationLog(ctx, src, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if err := ApplyReplicationEntries(ctx, dst, entries); err != nil {
		t.Fatal(err)
	}
	var gotID int64
	var got []byte
	if err := dst.QueryRowContext(ctx, `SELECT user_id, picture FROM user_profiles`).Scan(&gotID, &got); err != nil {
		t.Fatal(err)
	}
	if gotID != userID || !bytes.Equal(got, picture) {
		t.Fatalf("replica has user_id %d and picture %q, want %d and %q", gotID, got, userID, picture)
	}
}
