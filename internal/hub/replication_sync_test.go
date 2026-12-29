package hub

import (
	"context"
	"errors"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

func TestReplicationInitialSnapshotIncrementalResyncChecksumsAndRestarts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	active := startRemoteHub(t)
	standbyDB := storagetest.Open(t, t.TempDir())
	standbyCreds := enrollNew(t, active, "standby-hub")

	// Seed active hub with data before pairing (enrolled agent + settings).
	if _, err := active.db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('site_name', 'regulus-primary')`); err != nil {
		t.Fatalf("insert setting: %v", err)
	}
	tx, err := active.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Term: 1, SchemaVersion: 36, Now: time.Now()}, "settings", map[string]any{"key": "site_name"}); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	// Pair standby with active hub.
	mat, err := NewPromotionMaterial(standbyCreds.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	if err := active.RegisterPromotionToken(ctx, "admin", standbyCreds.AgentID, mat.Token, mat.KeyFingerprint); err != nil {
		t.Fatal(err)
	}
	client, err := PairWithActiveHub(ctx, standbyCreds, active.AgentAddr(), mat, ReplicationClientOptions{
		PollInterval:     50 * time.Millisecond,
		ChecksumInterval: 200 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("PairWithActiveHub: %v", err)
	}
	defer func() { _ = client.Close() }()

	// 1. Verify staging check refuses tampered checksums without touching standbyDB.
	var emptyBatches []storage.SnapshotBatch
	err = storage.ApplyReplicatedSnapshot(ctx, standbyDB, storage.TypeSQLite, emptyBatches, []storage.TableSum{{Name: "settings", Rows: 99, Checksum: "deadbeef"}}, 1)
	if !errors.Is(err, storage.ErrCopyMismatch) {
		t.Fatalf("tampered snapshot: got %v, want ErrCopyMismatch", err)
	}

	// 2. Initial snapshot sync.
	seq, err := client.ResyncSnapshot(ctx, standbyDB)
	if err != nil {
		t.Fatalf("ResyncSnapshot: %v", err)
	}
	if seq <= 0 {
		t.Fatalf("expected positive snapshot seq, got %d", seq)
	}
	ok, reason, err := client.VerifyChecksums(ctx, standbyDB)
	if err != nil || !ok {
		t.Fatalf("post-snapshot VerifyChecksums = %v, %q, %v", ok, reason, err)
	}

	// 3. Steady-state incremental writes + apply.
	for i, k := range []string{"k1", "k2", "k3"} {
		tx, err := active.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)`, k, "v"); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
		if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Term: 1, SchemaVersion: 36, Now: time.Now()}, "settings", map[string]any{"key": k}); err != nil {
			_ = tx.Rollback()
			t.Fatalf("record %d: %v", i, err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	newSeq, applied, err := client.PullAndApply(ctx, standbyDB, seq)
	if err != nil || applied != 3 || newSeq <= seq {
		t.Fatalf("PullAndApply = (%d, %d, %v), want applied=3", newSeq, applied, err)
	}
	seq = newSeq
	ok, reason, err = client.VerifyChecksums(ctx, standbyDB)
	if err != nil || !ok {
		t.Fatalf("post-incremental VerifyChecksums = %v, %q, %v", ok, reason, err)
	}

	// 4. Standby restart: persisted cursor is read back from standbyDB.
	_ = client.Close()
	if err := client.Connect(); err != nil {
		t.Fatalf("standby reconnect: %v", err)
	}
	persistedSeq, err := storage.ReadReplicationCursor(ctx, standbyDB)
	if err != nil || persistedSeq != seq {
		t.Fatalf("persisted cursor = %d (err=%v), want %d", persistedSeq, err, seq)
	}

	// 5. Log gap on active hub triggers ErrResyncNeeded and full resync.
	for _, k := range []string{"gap-missed", "after-gap"} {
		if _, err := active.db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, 'v2')`, k); err != nil {
			t.Fatal(err)
		}
		tx2, err := active.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := storage.RecordRowUpsert(ctx, tx2, storage.RecordOptions{Term: 1, SchemaVersion: 36, Now: time.Now()}, "settings", map[string]any{"key": k}); err != nil {
			_ = tx2.Rollback()
			t.Fatal(err)
		}
		if err := tx2.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	// Prune the log past seq+1 so minSeq > seq+1 (standby missed seq+1).
	if _, err := active.db.ExecContext(ctx, `DELETE FROM replication_log WHERE seq <= ?`, seq+1); err != nil {
		t.Fatal(err)
	}
	_, _, err = client.PullAndApply(ctx, standbyDB, seq)
	if !errors.Is(err, ErrResyncNeeded) {
		t.Fatalf("expected ErrResyncNeeded on log gap, got %v", err)
	}
	_, err = client.ResyncSnapshot(ctx, standbyDB)
	if err != nil {
		t.Fatalf("gap ResyncSnapshot: %v", err)
	}
	ok, reason, err = client.VerifyChecksums(ctx, standbyDB)
	if err != nil || !ok {
		t.Fatalf("post-gap VerifyChecksums = %v, %q, %v", ok, reason, err)
	}

	// 6. Corrupted row on standby is caught by VerifyChecksums and healed by resync.
	if _, err := standbyDB.ExecContext(ctx, `UPDATE settings SET value = 'corrupted' WHERE key = 'k1'`); err != nil {
		t.Fatal(err)
	}
	ok, reason, err = client.VerifyChecksums(ctx, standbyDB)
	if err != nil || ok {
		t.Fatalf("expected checksum mismatch on corrupted row, got ok=%v reason=%q err=%v", ok, reason, err)
	}
	seq, err = client.ResyncSnapshot(ctx, standbyDB)
	if err != nil {
		t.Fatalf("heal ResyncSnapshot: %v", err)
	}

	// 7. Active hub listener restart + final checksum verification.
	_, portStr, _ := net.SplitHostPort(active.AgentAddr())
	port, _ := strconv.Atoi(portStr)
	active.cfg.AgentListen = ""
	if _, err := active.DisableAgents(ctx, "test"); err != nil {
		t.Fatalf("DisableAgents: %v", err)
	}
	if _, err := active.EnableAgents(ctx, "test", port); err != nil {
		t.Fatalf("EnableAgents: %v", err)
	}
	_ = client.Close()
	if err := client.Connect(); err != nil {
		t.Fatalf("reconnect after active restart: %v", err)
	}
	ok, reason, err = client.VerifyChecksums(ctx, standbyDB)
	if err != nil || !ok {
		t.Fatalf("final VerifyChecksums = %v, %q, %v (seq=%d)", ok, reason, err, seq)
	}
}
