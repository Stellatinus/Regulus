package storage_test

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

func testDBType() string {
	if storagetest.Postgres() {
		return storage.TypePostgres
	}
	return storage.TypeSQLite
}

func TestReplicationLogUnpairedIsNoOp(t *testing.T) {
	ctx := context.Background()
	db := storagetest.Open(t, filepath.Join(t.TempDir(), "unpaired"))

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('site', 'home')`); err != nil {
		t.Fatal(err)
	}
	if err := storage.RecordChange(ctx, tx, storage.RecordOptions{Term: 1}, storage.Change{
		Table:    "settings",
		Op:       storage.ReplicationOpUpsert,
		RowKey:   map[string]any{"key": "site"},
		RowImage: map[string]any{"key": "site", "value": "home"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	entries, err := storage.ReadReplicationLog(ctx, db, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("unpaired hub recorded %d entries, want 0", len(entries))
	}
}

func TestReplicationLogUnclassifiedTableRefused(t *testing.T) {
	ctx := context.Background()
	db := storagetest.Open(t, filepath.Join(t.TempDir(), "unclassified"))
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()

	err = storage.RecordChange(ctx, tx, storage.RecordOptions{Term: 1}, storage.Change{
		Table:    "nonexistent_table",
		Op:       storage.ReplicationOpUpsert,
		RowKey:   map[string]any{"id": 1},
		RowImage: map[string]any{"id": 1},
	})
	if !errors.Is(err, storage.ErrUnclassifiedTable) {
		t.Fatalf("err = %v, want ErrUnclassifiedTable", err)
	}
}

func TestReplicationLogBoundedCapAndAckPrune(t *testing.T) {
	ctx := context.Background()
	db := storagetest.Open(t, filepath.Join(t.TempDir(), "bounded"))
	now := time.Unix(1700000000, 0).UTC()

	if err := storage.PairReplicationPeer(ctx, db, "hub-standby-1", now); err != nil {
		t.Fatal(err)
	}
	if err := storage.PairReplicationPeer(ctx, db, "hub-standby-2", now); err != nil {
		t.Fatal(err)
	}

	bounds := storage.LogBounds{MaxRows: 2, MaxBytes: 1 << 20}
	writeSetting := func(k, v string) {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			t.Fatal(err)
		}
		if err := storage.RecordChange(ctx, tx, storage.RecordOptions{Term: 1, Now: now, Bounds: bounds}, storage.Change{
			Table:    "settings",
			Op:       storage.ReplicationOpUpsert,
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

	st, err := storage.ReadReplicationStatus(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if !st.ResyncNeeded || st.PendingRows != 2 || st.PairedPeers != 2 {
		t.Fatalf("status = %+v, want ResyncNeeded=true, PendingRows=2, PairedPeers=2", st)
	}

	// Acking only one peer must not prune entries waiting for the second.
	entries, err := storage.ReadReplicationLog(ctx, db, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AckReplicationPeer(ctx, db, "hub-standby-1", entries[1].Seq, now); err != nil {
		t.Fatal(err)
	}
	st, _ = storage.ReadReplicationStatus(ctx, db)
	if st.PendingRows != 2 {
		t.Fatalf("after 1 peer ack, PendingRows = %d, want 2", st.PendingRows)
	}

	// Acking the second peer up to entries[0].Seq prunes only entries[0].
	if err := storage.AckReplicationPeer(ctx, db, "hub-standby-2", entries[0].Seq, now); err != nil {
		t.Fatal(err)
	}
	st, _ = storage.ReadReplicationStatus(ctx, db)
	if st.PendingRows != 1 {
		t.Fatalf("after both peers ack seq 1, PendingRows = %d, want 1", st.PendingRows)
	}

	// Unpairing all peers clears the log and resync state.
	if err := storage.UnpairReplicationPeer(ctx, db, "hub-standby-1"); err != nil {
		t.Fatal(err)
	}
	if err := storage.UnpairReplicationPeer(ctx, db, "hub-standby-2"); err != nil {
		t.Fatal(err)
	}
	st, _ = storage.ReadReplicationStatus(ctx, db)
	if st.PairedPeers != 0 || st.PendingRows != 0 || st.ResyncNeeded {
		t.Fatalf("after unpairing all peers: %+v", st)
	}
}

func TestReplicationLogReplicaMatchesSourceChecksums(t *testing.T) {
	ctx := context.Background()
	src := storagetest.Open(t, filepath.Join(t.TempDir(), "source"))
	dst := storagetest.Open(t, filepath.Join(t.TempDir(), "replica"))
	now := time.Unix(1700000000, 0).UTC()

	if err := storage.PairReplicationPeer(ctx, src, "hub-standby", now); err != nil {
		t.Fatal(err)
	}

	tx, err := src.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	opts := storage.RecordOptions{Term: 2, Now: now}

	// 1. Insert settings, update one, delete one.
	for _, kv := range [][2]string{{"a", "1"}, {"b", "2"}, {"c", "3"}} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)`, kv[0], kv[1]); err != nil {
			t.Fatal(err)
		}
		if err := storage.RecordChange(ctx, tx, opts, storage.Change{
			Table:    "settings",
			Op:       storage.ReplicationOpUpsert,
			RowKey:   map[string]any{"key": kv[0]},
			RowImage: map[string]any{"key": kv[0], "value": kv[1]},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE settings SET value = '22' WHERE key = 'b'`); err != nil {
		t.Fatal(err)
	}
	if err := storage.RecordChange(ctx, tx, opts, storage.Change{
		Table:    "settings",
		Op:       storage.ReplicationOpUpsert,
		RowKey:   map[string]any{"key": "b"},
		RowImage: map[string]any{"key": "b", "value": "22"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key = 'c'`); err != nil {
		t.Fatal(err)
	}
	if err := storage.RecordChange(ctx, tx, opts, storage.Change{
		Table:  "settings",
		Op:     storage.ReplicationOpDelete,
		RowKey: map[string]any{"key": "c"},
	}); err != nil {
		t.Fatal(err)
	}

	// 2. Insert a role and permission (tests foreign-key-ordered tables in one batch).
	if _, err := tx.ExecContext(ctx, `INSERT INTO roles (name, description, created_at) VALUES ('ops', 'Operations', ?)`, now.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if err := storage.RecordChange(ctx, tx, opts, storage.Change{
		Table:    "roles",
		Op:       storage.ReplicationOpUpsert,
		RowKey:   map[string]any{"name": "ops"},
		RowImage: map[string]any{"name": "ops", "description": "Operations", "created_at": now.Format(time.RFC3339)},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO role_permissions (role, permission) VALUES ('ops', 'servers.read')`); err != nil {
		t.Fatal(err)
	}
	if err := storage.RecordChange(ctx, tx, opts, storage.Change{
		Table:    "role_permissions",
		Op:       storage.ReplicationOpUpsert,
		RowKey:   map[string]any{"role": "ops", "permission": "servers.read"},
		RowImage: map[string]any{"role": "ops", "permission": "servers.read"},
	}); err != nil {
		t.Fatal(err)
	}

	// 3. Non-replicated table write must be ignored by RecordChange.
	if _, err := tx.ExecContext(ctx, `INSERT INTO metric_buckets (agent_id, tier, start, samples, cpu, load1, mem_used, mem_total, swap_used, swap_total) VALUES ('a1', 1, 100, 1, 10, 0.5, 100, 200, 0, 0)`); err != nil {
		t.Fatal(err)
	}
	if err := storage.RecordChange(ctx, tx, opts, storage.Change{
		Table:  "metric_buckets",
		Op:     storage.ReplicationOpUpsert,
		RowKey: map[string]any{"agent_id": "a1", "tier": 1, "start": 100},
	}); err != nil {
		t.Fatal(err)
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	entries, err := storage.ReadReplicationLog(ctx, src, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 7 {
		t.Fatalf("got %d replication entries, want 7", len(entries))
	}

	if err := storage.ApplyReplicationEntries(ctx, dst, entries); err != nil {
		t.Fatal(err)
	}
	// Applying the same entries a second time must be idempotent.
	if err := storage.ApplyReplicationEntries(ctx, dst, entries); err != nil {
		t.Fatalf("idempotent re-apply: %v", err)
	}

	typ := testDBType()
	srcSums, err := storage.ReplicatedTableSums(ctx, src, typ)
	if err != nil {
		t.Fatal(err)
	}
	dstSums, err := storage.ReplicatedTableSums(ctx, dst, typ)
	if err != nil {
		t.Fatal(err)
	}
	if len(srcSums) != len(dstSums) {
		t.Fatalf("table count mismatch: src=%d dst=%d", len(srcSums), len(dstSums))
	}
	for i := range srcSums {
		if err := storage.SameSum(srcSums[i], dstSums[i]); err != nil {
			t.Error(err)
		}
	}
}

// A row image is JSON: bytes and integers above 2^53 must reach the replica as
// they are in the source.
func TestReplicationKeepsBytesAndLargeIntegers(t *testing.T) {
	ctx := context.Background()
	src := storagetest.Open(t, filepath.Join(t.TempDir(), "source"))
	dst := storagetest.Open(t, filepath.Join(t.TempDir(), "replica"))
	now := time.Unix(1700000000, 0).UTC()
	stamp := now.Format(time.RFC3339)
	const userID = int64(1)<<53 + 1
	picture := []byte{0x89, 'P', 'N', 'G', 0x00, 0xff}

	if err := storage.PairReplicationPeer(ctx, src, "hub-standby", now); err != nil {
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
		if err := storage.RecordChange(ctx, tx, storage.RecordOptions{Term: 1, Now: now}, storage.Change{Table: table, Op: storage.ReplicationOpUpsert, RowKey: key, RowImage: image}); err != nil {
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

	entries, err := storage.ReadReplicationLog(ctx, src, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.ApplyReplicationEntries(ctx, dst, entries); err != nil {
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

// An entry that waits longer than 24 hours for an acknowledgement sets
// resync_needed, on a write and when nothing is written (0106 section 7).
func TestReplicationLogAgeBound(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1700000000, 0).UTC()
	for _, byWrite := range []bool{true, false} {
		db := storagetest.Open(t, filepath.Join(t.TempDir(), "aged"))
		if err := storage.PairReplicationPeer(ctx, db, "hub-standby", now); err != nil {
			t.Fatal(err)
		}
		write := func(at time.Time, key string) {
			t.Helper()
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := storage.RecordChange(ctx, tx, storage.RecordOptions{Term: 1, Now: at}, storage.Change{
				Table:  "settings",
				Op:     storage.ReplicationOpDelete,
				RowKey: map[string]any{"key": key},
			}); err != nil {
				t.Fatal(err)
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
		}
		status := func() storage.ReplicationStatus {
			t.Helper()
			st, err := storage.ReadReplicationStatus(ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			return st
		}
		check := func(at time.Time) {
			t.Helper()
			if byWrite {
				write(at, "later")
				return
			}
			if err := storage.EnforceLogAge(ctx, db, storage.LogBounds{}, at); err != nil {
				t.Fatal(err)
			}
		}

		write(now, "first")
		check(now.Add(24 * time.Hour))
		if st := status(); st.ResyncNeeded {
			t.Fatalf("at 24 hours (write=%v): %+v", byWrite, st)
		}
		before := status().PendingRows
		check(now.Add(24*time.Hour + time.Second))
		if st := status(); !st.ResyncNeeded || st.PendingRows != before {
			t.Fatalf("past 24 hours (write=%v): %+v, want resync_needed and nothing evicted or added", byWrite, st)
		}
	}
}
