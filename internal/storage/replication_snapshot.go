package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
)

// DefaultSnapshotChunkRows is the default number of rows per SnapshotChunk.
const DefaultSnapshotChunkRows = 256

// SnapshotBatch is one chunk of a consistent point-in-time snapshot of the
// replicated tables at sequence Seq.
type SnapshotBatch struct {
	Seq           int64
	SchemaVersion int
	Table         string
	Rows          []map[string]any
	Checksums     []TableSum
	Done          bool
}

// ExportReplicatedSnapshot reads a consistent snapshot of all replicated tables
// at sequence N (REPEATABLE READ on PostgreSQL, single read transaction on
// SQLite) and streams bounded row batches to emit. The final batch has Done=true
// and carries Checksums for verification before replacing any target copy.
func ExportReplicatedSnapshot(ctx context.Context, db *sql.DB, typ string, chunkRows int, emit func(SnapshotBatch) error) (int64, []TableSum, error) {
	if chunkRows <= 0 {
		chunkRows = DefaultSnapshotChunkRows
	}
	txOpts := &sql.TxOptions{ReadOnly: true}
	if typ == TypePostgres {
		txOpts.Isolation = sql.LevelRepeatableRead
	}
	tx, err := db.BeginTx(ctx, txOpts)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	seq, err := readHeadSeqTx(ctx, tx)
	if err != nil {
		return 0, nil, fmt.Errorf("read snapshot seq: %w", err)
	}
	var schemaVer int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&schemaVer); err != nil {
		return 0, nil, fmt.Errorf("read schema version: %w", err)
	}

	tables, err := listTables(ctx, tx, typ == TypePostgres)
	if err != nil {
		return 0, nil, err
	}

	var sums []TableSum
	for _, t := range tables {
		class, ok := ClassifyTable(t.Name)
		if !ok {
			return 0, nil, fmt.Errorf("%w: %s", ErrUnclassifiedTable, t.Name)
		}
		if !class.ShouldReplicate() {
			continue
		}

		rows, err := tx.QueryContext(ctx, `SELECT `+quoteList(t.Columns)+` FROM `+quoteIdent(t.Name))
		if err != nil {
			return 0, nil, fmt.Errorf("read %s: %w", t.Name, err)
		}

		batch := make([]map[string]any, 0, chunkRows)
		var emitErr error
		sum, sumErr := sumRows(t, rows, func(vals []any) error {
			m := make(map[string]any, len(t.Columns))
			for i, col := range t.Columns {
				if b, ok := vals[i].([]byte); ok {
					cp := make([]byte, len(b))
					copy(cp, b)
					m[col] = cp
				} else {
					m[col] = vals[i]
				}
			}
			batch = append(batch, m)
			if len(batch) >= chunkRows {
				if err := emit(SnapshotBatch{
					Seq:           seq,
					SchemaVersion: schemaVer,
					Table:         t.Name,
					Rows:          batch,
				}); err != nil {
					emitErr = err
					return err
				}
				batch = make([]map[string]any, 0, chunkRows)
			}
			return nil
		})
		_ = rows.Close()
		if emitErr != nil {
			return 0, nil, emitErr
		}
		if sumErr != nil {
			return 0, nil, sumErr
		}
		if len(batch) > 0 {
			if err := emit(SnapshotBatch{
				Seq:           seq,
				SchemaVersion: schemaVer,
				Table:         t.Name,
				Rows:          batch,
			}); err != nil {
				return 0, nil, err
			}
		}
		sums = append(sums, sum)
	}

	if err := emit(SnapshotBatch{
		Seq:           seq,
		SchemaVersion: schemaVer,
		Checksums:     sums,
		Done:          true,
	}); err != nil {
		return 0, nil, err
	}
	return seq, sums, nil
}

// ReadReplicatedChecksums reads a consistent view of the replication_log head
// sequence and the per-table row counts and checksums of all replicated tables.
func ReadReplicatedChecksums(ctx context.Context, db *sql.DB, typ string) (int64, []TableSum, error) {
	txOpts := &sql.TxOptions{ReadOnly: true}
	if typ == TypePostgres {
		txOpts.Isolation = sql.LevelRepeatableRead
	}
	tx, err := db.BeginTx(ctx, txOpts)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	seq, err := readHeadSeqTx(ctx, tx)
	if err != nil {
		return 0, nil, fmt.Errorf("read checksum seq: %w", err)
	}
	tables, err := listTables(ctx, tx, typ == TypePostgres)
	if err != nil {
		return 0, nil, err
	}
	var sums []TableSum
	for _, t := range tables {
		class, ok := ClassifyTable(t.Name)
		if !ok {
			return 0, nil, fmt.Errorf("%w: %s", ErrUnclassifiedTable, t.Name)
		}
		if !class.ShouldReplicate() {
			continue
		}
		rows, err := tx.QueryContext(ctx, `SELECT `+quoteList(t.Columns)+` FROM `+quoteIdent(t.Name))
		if err != nil {
			return 0, nil, fmt.Errorf("read %s: %w", t.Name, err)
		}
		sum, sumErr := sumRows(t, rows, nil)
		_ = rows.Close()
		if sumErr != nil {
			return 0, nil, sumErr
		}
		sums = append(sums, sum)
	}
	return seq, sums, nil
}

func readHeadSeqTx(ctx context.Context, tx *sql.Tx) (int64, error) {
	var logSeq, ackedSeq int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM replication_log`).Scan(&logSeq); err != nil {
		return 0, err
	}
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(ack_seq), 0) FROM replication_peers`).Scan(&ackedSeq); err != nil {
		return 0, err
	}
	if ackedSeq > logSeq {
		return ackedSeq, nil
	}
	return logSeq, nil
}

// ReadReplicationCursor returns the standby's persisted last_applied_seq.
func ReadReplicationCursor(ctx context.Context, db *sql.DB) (int64, error) {
	var seq int64
	err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(last_applied_seq), 0) FROM replication_state WHERE id = 1`).Scan(&seq)
	if err != nil {
		return 0, err
	}
	return seq, nil
}

// DetectLogGap reports whether afterSeq is behind the earliest retained entry
// in replication_log (or ahead of the log head), requiring a snapshot resync.
func DetectLogGap(ctx context.Context, db *sql.DB, afterSeq int64) (bool, string, error) {
	if afterSeq <= 0 {
		return false, "", nil
	}
	var minSeq, maxSeq int64
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(MIN(seq), 0), COALESCE(MAX(seq), 0) FROM replication_log`).Scan(&minSeq, &maxSeq); err != nil {
		return false, "", err
	}
	if maxSeq == 0 {
		var ackedSeq int64
		if err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(ack_seq), 0) FROM replication_peers`).Scan(&ackedSeq); err != nil {
			return false, "", err
		}
		if afterSeq <= ackedSeq {
			return false, "", nil
		}
		return true, fmt.Sprintf("replication log is empty while standby is at seq %d (acked %d)", afterSeq, ackedSeq), nil
	}
	if minSeq > afterSeq+1 {
		return true, fmt.Sprintf("replication log gap: standby at %d, earliest retained seq %d", afterSeq, minSeq), nil
	}
	if afterSeq > maxSeq {
		return true, fmt.Sprintf("standby seq %d is ahead of active log head %d", afterSeq, maxSeq), nil
	}
	return false, "", nil
}

// ChecksumsMatch compares two sets of per-table checksums and returns (false, reason)
// if any replicated table's row count or checksum differs.
func ChecksumsMatch(a, b []TableSum) (bool, string) {
	ma := make(map[string]TableSum, len(a))
	for _, s := range a {
		ma[s.Name] = s
	}
	mb := make(map[string]TableSum, len(b))
	for _, s := range b {
		mb[s.Name] = s
	}
	for name, sa := range ma {
		sb, ok := mb[name]
		if !ok {
			return false, fmt.Sprintf("table %s missing from peer checksums", name)
		}
		if sa.Rows != sb.Rows || sa.Checksum != sb.Checksum {
			return false, fmt.Sprintf("table %s mismatch: local(%d, %s) != remote(%d, %s)", name, sa.Rows, sa.Checksum, sb.Rows, sb.Checksum)
		}
	}
	for name := range mb {
		if _, ok := ma[name]; !ok {
			return false, fmt.Sprintf("table %s missing from local checksums", name)
		}
	}
	return true, ""
}

// ApplyReplicatedSnapshot stages the incoming snapshot into a temporary
// database, verifies its per-table checksums against expectedSums BEFORE
// touching any live data in db (ENG-5), and only then replaces the replicated
// tables in db in a single atomic transaction and records last_applied_seq=seq.
func ApplyReplicatedSnapshot(ctx context.Context, db *sql.DB, typ string, batches []SnapshotBatch, expectedSums []TableSum, seq int64) error {
	tmpDir, err := os.MkdirTemp("", "regulus-snapshot-*")
	if err != nil {
		return fmt.Errorf("create snapshot stage dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	stageDB, err := Open(ctx, Config{Type: TypeSQLite, DataDir: tmpDir})
	if err != nil {
		return fmt.Errorf("open snapshot stage db: %w", err)
	}
	defer func() { _ = stageDB.Close() }()

	if _, err := stageDB.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}

	// Load batches into the temporary stage database.
	stx, err := stageDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	for _, b := range batches {
		if b.Done || len(b.Rows) == 0 || b.Table == "" {
			continue
		}
		class, ok := ClassifyTable(b.Table)
		if !ok || !class.ShouldReplicate() {
			_ = stx.Rollback()
			return fmt.Errorf("cannot stage non-replicated table %q", b.Table)
		}
		for _, row := range b.Rows {
			if err := insertRowTx(ctx, stx, b.Table, row); err != nil {
				_ = stx.Rollback()
				return fmt.Errorf("stage %s: %w", b.Table, err)
			}
		}
	}
	if err := stx.Commit(); err != nil {
		return err
	}

	// Verify the staged copy BEFORE touching the live database.
	stagedSums, err := ReplicatedTableSums(ctx, stageDB, TypeSQLite)
	if err != nil {
		return fmt.Errorf("checksum staged snapshot: %w", err)
	}
	if ok, reason := ChecksumsMatch(stagedSums, expectedSums); !ok {
		return fmt.Errorf("%w: %s", ErrCopyMismatch, reason)
	}

	// Replace live replicated tables atomically.
	if typ == TypeSQLite {
		if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
			return err
		}
		defer func() { _, _ = db.ExecContext(context.Background(), `PRAGMA foreign_keys = ON`) }()
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	tables, err := listTables(ctx, tx, typ == TypePostgres)
	if err != nil {
		return err
	}
	for _, t := range tables {
		class, ok := ClassifyTable(t.Name)
		if !ok || !class.ShouldReplicate() {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+quoteIdent(t.Name)); err != nil {
			return fmt.Errorf("clear %s: %w", t.Name, err)
		}
	}
	for _, b := range batches {
		if b.Done || len(b.Rows) == 0 || b.Table == "" {
			continue
		}
		for _, row := range b.Rows {
			if err := insertRowTx(ctx, tx, b.Table, row); err != nil {
				return fmt.Errorf("apply %s: %w", b.Table, err)
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO replication_state (id, resync_needed, reason, last_applied_seq) VALUES (1, 0, '', ?) ON CONFLICT (id) DO UPDATE SET resync_needed = 0, reason = '', last_applied_seq = excluded.last_applied_seq`, seq); err != nil {
		return fmt.Errorf("update replication_state: %w", err)
	}

	// Verify live tables inside the transaction before commit.
	var liveSums []TableSum
	for _, t := range tables {
		class, ok := ClassifyTable(t.Name)
		if !ok || !class.ShouldReplicate() {
			continue
		}
		rows, err := tx.QueryContext(ctx, `SELECT `+quoteList(t.Columns)+` FROM `+quoteIdent(t.Name))
		if err != nil {
			return fmt.Errorf("verify %s: %w", t.Name, err)
		}
		sum, sumErr := sumRows(t, rows, nil)
		_ = rows.Close()
		if sumErr != nil {
			return sumErr
		}
		liveSums = append(liveSums, sum)
	}
	if ok, reason := ChecksumsMatch(liveSums, expectedSums); !ok {
		return fmt.Errorf("%w: %s", ErrCopyMismatch, reason)
	}

	return tx.Commit()
}

func insertRowTx(ctx context.Context, tx *sql.Tx, table string, row map[string]any) error {
	cols := slices.Sorted(maps.Keys(row))
	if len(cols) == 0 {
		return nil
	}
	placeholders := make([]string, len(cols))
	args := make([]any, len(cols))
	for i, c := range cols {
		placeholders[i] = "?"
		args[i] = row[c]
	}
	q := `INSERT INTO ` + quoteIdent(table) + ` (` + quoteList(cols) + `) VALUES (` + strings.Join(placeholders, ", ") + `)`
	_, err := tx.ExecContext(ctx, q, args...)
	return err
}

// MarshalSnapshotRow encodes a row map to JSON for SnapshotChunk.rows_json.
func MarshalSnapshotRow(row map[string]any) ([]byte, error) {
	return marshalRow(row)
}

// UnmarshalSnapshotRow decodes a SnapshotChunk.rows_json entry.
func UnmarshalSnapshotRow(b []byte) (map[string]any, error) {
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	return unmarshalRow(string(b))
}
