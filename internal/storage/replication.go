package storage

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// TableClass describes how a database table participates in hub replication
// (#106, #1082). Every table in the live schema must have an entry in
// tableClasses; a test walks the migrated schema and fails for any unclassified
// table (ARCH-7).
type TableClass string

const (
	// ClassReplicated is replicated to paired redundant hubs as-is.
	ClassReplicated TableClass = "replicated"
	// ClassReplicatedReseal is replicated, with sealed columns unsealed on the
	// active hub and re-sealed under the receiving hub's own secret.key.
	ClassReplicatedReseal TableClass = "replicated_reseal"
	// ClassNotReplicated holds high-volume history or per-node usage counters
	// rebuilt from new heartbeats; the redundant hub starts with a gap.
	ClassNotReplicated TableClass = "not_replicated"
	// ClassTargetOwned is created and maintained independently by each hub.
	ClassTargetOwned TableClass = "target_owned"
)

// Replication operation names stored in replication_log.op.
const (
	ReplicationOpUpsert = "upsert"
	ReplicationOpDelete = "delete"
)

// Default bounds for replication_log (ENG-6; 0106 section 7).
const (
	DefaultMaxLogBytes int64 = 64 << 20 // 64 MiB
	DefaultMaxLogRows  int64 = 500_000
	DefaultMaxLogAge         = 24 * time.Hour
)

// tableClasses is the single authoritative classification of every table in
// the Regulus schema (ARCH-7).
var tableClasses = map[string]TableClass{
	// Replicated configuration, registry, identity, alerts, audit, inventory.
	"settings":                  ClassReplicated,
	"users":                     ClassReplicated,
	"user_profiles":             ClassReplicated,
	"roles":                     ClassReplicated,
	"role_permissions":          ClassReplicated,
	"user_passkeys":             ClassReplicated,
	"recovery_codes":            ClassReplicated,
	"api_tokens":                ClassReplicated,
	"agents":                    ClassReplicated,
	"agent_inventory":           ClassReplicated,
	"app_tokens":                ClassReplicated,
	"automations":               ClassReplicated,
	"automation_runs":           ClassReplicated,
	"automation_schedule_state": ClassReplicated,
	"automation_keep_state":     ClassReplicated,
	"protection_states":         ClassReplicated,
	"node_confirmed_backends":   ClassReplicated,
	"app_install_answers":       ClassReplicated,
	"apps_auto_update":          ClassReplicated,
	"cluster_state":             ClassReplicated,
	"cluster_nodes":             ClassReplicated,
	"promotion_requests":        ClassReplicated,
	"oob_links":                 ClassReplicated,
	"node_power":                ClassReplicated,
	"enrollment_tokens":         ClassReplicated,
	"password_resets":           ClassReplicated,
	"alert_rules":               ClassReplicated,
	"alerts":                    ClassReplicated,
	"alert_dismissals":          ClassReplicated,
	"audit_log":                 ClassReplicated,
	"dashboard_layouts":         ClassReplicated,
	"account_preferences":       ClassReplicated,
	"plugin_api_counters":       ClassReplicated,
	"plugin_effects":            ClassReplicated,
	"terminal_quick_commands":   ClassReplicated,
	"disks":                     ClassReplicated,
	"disk_metadata":             ClassReplicated,
	"disk_moves":                ClassReplicated,
	"disk_events":               ClassReplicated,
	"smart_agents":              ClassReplicated,
	"smart_disks":               ClassReplicated,

	// Sessions and authentication ceremonies (NODE-6).
	"sessions":           ClassReplicated,
	"pending_logins":     ClassReplicated,
	"passkey_ceremonies": ClassReplicated,

	// Tables with columns sealed under secret.key (re-sealed on arrival).
	"user_totp":       ClassReplicatedReseal,
	"notify_channels": ClassReplicatedReseal,
	"node_ssh":        ClassReplicatedReseal,

	// Not replicated: metrics and usage history rebuilt from heartbeats.
	"metric_buckets":     ClassNotReplicated,
	"smart_samples":      ClassNotReplicated,
	"disk_usage_agents":  ClassNotReplicated,
	"disk_io_totals":     ClassNotReplicated,
	"disk_io_samples":    ClassNotReplicated,
	"service_io_totals":  ClassNotReplicated,
	"service_io_samples": ClassNotReplicated,
	"service_disk_space": ClassNotReplicated,

	// Made and owned by each hub.
	"schema_migrations": ClassTargetOwned,
	"replication_log":   ClassTargetOwned,
	"replication_peers": ClassTargetOwned,
	"replication_state": ClassTargetOwned,
}

// ClassifyTable returns the replication class of tableName, or false if the
// table is not in the authoritative classification.
func ClassifyTable(tableName string) (TableClass, bool) {
	c, ok := tableClasses[tableName]
	return c, ok
}

// AllTableClasses returns a copy of the table classification map.
func AllTableClasses() map[string]TableClass {
	return maps.Clone(tableClasses)
}

// ShouldReplicate reports whether class participates in replication.
func (c TableClass) ShouldReplicate() bool {
	return c == ClassReplicated || c == ClassReplicatedReseal
}

// LogBounds sets the maximum number of rows and total bytes kept in
// replication_log before recording stops and resync_needed is set (ENG-6).
// Zero values fall back to DefaultMaxLogRows, DefaultMaxLogBytes and
// DefaultMaxLogAge.
type LogBounds struct {
	MaxRows  int64
	MaxBytes int64
	// MaxAge bounds how long an entry may wait for an acknowledgement.
	MaxAge time.Duration
}

func (b LogBounds) effective() (rows, bytes int64) {
	rows = b.MaxRows
	if rows <= 0 {
		rows = DefaultMaxLogRows
	}
	bytes = b.MaxBytes
	if bytes <= 0 {
		bytes = DefaultMaxLogBytes
	}
	return rows, bytes
}

// Change describes a single row-level mutation to record in replication_log
// inside the same transaction as the write itself.
type Change struct {
	Table    string
	Op       string
	RowKey   map[string]any
	RowImage map[string]any
}

// RecordOptions configures a RecordChange call.
type RecordOptions struct {
	Term          int64
	SchemaVersion int
	Now           time.Time
	Bounds        LogBounds
}

// ReplicationEntry is one row of replication_log.
type ReplicationEntry struct {
	Seq           int64
	Table         string
	Op            string
	RowKey        string
	RowImage      string
	Term          int64
	SchemaVersion int
	ByteSize      int64
	CreatedAt     string
}

// ReplicationStatus reports the current state of the replication log.
type ReplicationStatus struct {
	PairedPeers  int
	PendingRows  int64
	PendingBytes int64
	ResyncNeeded bool
	ResyncReason string
}

// ErrUnclassifiedTable is returned when RecordChange is called for a table
// missing from tableClasses.
var ErrUnclassifiedTable = errors.New("unclassified table in replication log")

// RecordChange appends an idempotent entry for change to replication_log inside
// tx. If the table is not replicated, or no redundant hub is paired, or
// resync_needed is already set, it returns nil without writing to the log.
// When adding the entry would exceed Bounds, it sets resync_needed instead of
// evicting unacknowledged entries or blocking the caller's write (ENG-6).
func RecordChange(ctx context.Context, tx *sql.Tx, opts RecordOptions, change Change) error {
	class, ok := ClassifyTable(change.Table)
	if !ok {
		return fmt.Errorf("%w: %s", ErrUnclassifiedTable, change.Table)
	}
	if !class.ShouldReplicate() {
		return nil
	}
	if change.Op != ReplicationOpUpsert && change.Op != ReplicationOpDelete {
		return fmt.Errorf("invalid replication op %q", change.Op)
	}
	if len(change.RowKey) == 0 {
		return fmt.Errorf("replication change for %s requires RowKey", change.Table)
	}
	if change.Op == ReplicationOpUpsert && len(change.RowImage) == 0 {
		return fmt.Errorf("replication upsert for %s requires RowImage", change.Table)
	}

	var peers int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM replication_peers`).Scan(&peers); err != nil {
		return fmt.Errorf("count replication peers: %w", err)
	}
	if peers == 0 {
		return nil
	}

	var resync int
	err := tx.QueryRowContext(ctx, `SELECT resync_needed FROM replication_state WHERE id = 1`).Scan(&resync)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read replication state: %w", err)
	}
	if resync != 0 {
		return nil
	}

	keyBytes, err := marshalRow(change.RowKey)
	if err != nil {
		return fmt.Errorf("marshal row key: %w", err)
	}
	var imageStr string
	if change.Op == ReplicationOpUpsert {
		imgBytes, err := marshalRow(change.RowImage)
		if err != nil {
			return fmt.Errorf("marshal row image: %w", err)
		}
		imageStr = string(imgBytes)
	}
	entryBytes := int64(len(change.Table) + len(change.Op) + len(keyBytes) + len(imageStr))

	maxRows, maxBytes := opts.Bounds.effective()
	var curRows, curBytes int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(byte_size), 0) FROM replication_log`).Scan(&curRows, &curBytes); err != nil {
		return fmt.Errorf("measure replication log: %w", err)
	}
	if curRows+1 > maxRows || curBytes+entryBytes > maxBytes {
		return setResyncNeeded(ctx, tx, "replication log cap reached")
	}

	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	if old, err := logTooOld(ctx, tx, opts.Bounds, now); err != nil {
		return err
	} else if old {
		return setResyncNeeded(ctx, tx, logAgeReason)
	}
	schemaVer := opts.SchemaVersion
	if schemaVer <= 0 {
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&schemaVer); err != nil {
			return fmt.Errorf("read schema version: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO replication_log (table_name, op, row_key, row_image, term, schema_version, byte_size, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		change.Table, change.Op, string(keyBytes), imageStr, opts.Term, schemaVer, entryBytes, now.UTC().Format(time.RFC3339),
	); err != nil {
		return fmt.Errorf("insert replication log: %w", err)
	}
	return nil
}

const logAgeReason = "replication log entry older than the age bound"

// execQuerier is what a transaction and a database both do.
type execQuerier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func setResyncNeeded(ctx context.Context, q execQuerier, reason string) error {
	if _, err := q.ExecContext(ctx, `
		INSERT INTO replication_state (id, resync_needed, reason)
		VALUES (1, 1, ?)
		ON CONFLICT (id) DO UPDATE SET resync_needed = 1, reason = excluded.reason`,
		reason,
	); err != nil {
		return fmt.Errorf("set resync_needed: %w", err)
	}
	return nil
}

// logTooOld reports whether the oldest entry of replication_log, which some
// peer has not acknowledged (an acknowledged one is pruned), has waited longer
// than the age bound.
func logTooOld(ctx context.Context, q execQuerier, bounds LogBounds, now time.Time) (bool, error) {
	maxAge := bounds.MaxAge
	if maxAge <= 0 {
		maxAge = DefaultMaxLogAge
	}
	var created string
	err := q.QueryRowContext(ctx, `SELECT created_at FROM replication_log ORDER BY seq LIMIT 1`).Scan(&created)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read oldest replication entry: %w", err)
	}
	at, err := time.Parse(time.RFC3339, created)
	if err != nil {
		return false, fmt.Errorf("read oldest replication entry: %w", err)
	}
	return now.Sub(at) > maxAge, nil
}

// EnforceLogAge sets resync_needed when the oldest unacknowledged entry is
// older than the age bound. RecordChange does the same on a write; this is for
// a peer that comes back to a hub that has written nothing since.
func EnforceLogAge(ctx context.Context, db *sql.DB, bounds LogBounds, now time.Time) error {
	old, err := logTooOld(ctx, db, bounds, now)
	if err != nil || !old {
		return err
	}
	return setResyncNeeded(ctx, db, logAgeReason)
}

// ShouldRecordReplication reports whether tx should record changes to
// replication_log (at least one paired peer exists and resync_needed is 0).
func ShouldRecordReplication(ctx context.Context, tx *sql.Tx) (bool, error) {
	var peers int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM replication_peers`).Scan(&peers); err != nil {
		return false, fmt.Errorf("count replication peers: %w", err)
	}
	if peers == 0 {
		return false, nil
	}
	var resync int
	err := tx.QueryRowContext(ctx, `SELECT resync_needed FROM replication_state WHERE id = 1`).Scan(&resync)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("read replication state: %w", err)
	}
	return resync == 0, nil
}

// RecordRowUpsert reads the current row for pk from table inside tx and
// appends an upsert entry to replication_log. If no paired peer exists, or
// resync_needed is set, or the row does not exist, it returns nil.
func RecordRowUpsert(ctx context.Context, tx *sql.Tx, opts RecordOptions, table string, pk map[string]any) error {
	class, ok := ClassifyTable(table)
	if !ok {
		return fmt.Errorf("%w: %s", ErrUnclassifiedTable, table)
	}
	if !class.ShouldReplicate() {
		return nil
	}
	if len(pk) == 0 {
		return fmt.Errorf("replication upsert for %s requires RowKey", table)
	}
	active, err := ShouldRecordReplication(ctx, tx)
	if err != nil || !active {
		return err
	}

	pkCols := slices.Sorted(maps.Keys(pk))
	where := make([]string, len(pkCols))
	args := make([]any, len(pkCols))
	for i, col := range pkCols {
		where[i] = quoteIdent(col) + " = ?"
		args[i] = pk[col]
	}
	q := `SELECT * FROM ` + quoteIdent(table) + ` WHERE ` + strings.Join(where, " AND ")
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("read row for replication (%s): %w", table, err)
	}
	cols, err := rows.Columns()
	if err != nil {
		_ = rows.Close()
		return fmt.Errorf("columns for replication (%s): %w", table, err)
	}
	if !rows.Next() {
		err := rows.Err()
		_ = rows.Close()
		return err
	}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		_ = rows.Close()
		return fmt.Errorf("scan row for replication (%s): %w", table, err)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	image := make(map[string]any, len(cols))
	for i, col := range cols {
		image[col] = vals[i]
	}
	return RecordChange(ctx, tx, opts, Change{
		Table:    table,
		Op:       ReplicationOpUpsert,
		RowKey:   pk,
		RowImage: image,
	})
}

// RecordRowDelete appends a delete entry for pk on table inside tx.
func RecordRowDelete(ctx context.Context, tx *sql.Tx, opts RecordOptions, table string, pk map[string]any) error {
	return RecordChange(ctx, tx, opts, Change{
		Table:  table,
		Op:     ReplicationOpDelete,
		RowKey: pk,
	})
}

// RecordWhereUpserts records an upsert entry for every row in table matching
// whereSQL (or all rows if whereSQL is empty).
func RecordWhereUpserts(ctx context.Context, tx *sql.Tx, opts RecordOptions, table string, pkCols []string, whereSQL string, args ...any) error {
	pks, err := selectPKsForReplication(ctx, tx, table, pkCols, whereSQL, args...)
	if err != nil || len(pks) == 0 {
		return err
	}
	for _, pk := range pks {
		if err := RecordRowUpsert(ctx, tx, opts, table, pk); err != nil {
			return err
		}
	}
	return nil
}

// RecordWhereDeletes records a delete entry for every row in table matching
// whereSQL (or all rows if whereSQL is empty). Must be called before DELETE.
func RecordWhereDeletes(ctx context.Context, tx *sql.Tx, opts RecordOptions, table string, pkCols []string, whereSQL string, args ...any) error {
	pks, err := selectPKsForReplication(ctx, tx, table, pkCols, whereSQL, args...)
	if err != nil || len(pks) == 0 {
		return err
	}
	for _, pk := range pks {
		if err := RecordRowDelete(ctx, tx, opts, table, pk); err != nil {
			return err
		}
	}
	return nil
}

func selectPKsForReplication(ctx context.Context, tx *sql.Tx, table string, pkCols []string, whereSQL string, args ...any) ([]map[string]any, error) {
	class, ok := ClassifyTable(table)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnclassifiedTable, table)
	}
	if !class.ShouldReplicate() {
		return nil, nil
	}
	if len(pkCols) == 0 {
		return nil, fmt.Errorf("replication select for %s requires pkCols", table)
	}
	active, err := ShouldRecordReplication(ctx, tx)
	if err != nil || !active {
		return nil, err
	}
	q := `SELECT ` + quoteList(pkCols) + ` FROM ` + quoteIdent(table)
	if whereSQL != "" {
		q += ` WHERE ` + whereSQL
	}
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("select pks for replication (%s): %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	var out []map[string]any
	for rows.Next() {
		vals := make([]any, len(pkCols))
		ptrs := make([]any, len(pkCols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, fmt.Errorf("scan pks for replication (%s): %w", table, err)
		}
		pk := make(map[string]any, len(pkCols))
		for i, col := range pkCols {
			pk[col] = vals[i]
		}
		out = append(out, pk)
	}
	return out, rows.Err()
}

// PairReplicationPeer registers a paired redundant hub so changes begin being
// recorded in replication_log.
func PairReplicationPeer(ctx context.Context, db *sql.DB, hubID string, now time.Time) error {
	if hubID == "" {
		return errors.New("hubID is required")
	}
	if now.IsZero() {
		now = time.Now()
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO replication_peers (hub_id, ack_seq, updated_at)
		VALUES (?, 0, ?)
		ON CONFLICT (hub_id) DO UPDATE SET updated_at = excluded.updated_at`,
		hubID, now.UTC().Format(time.RFC3339),
	)
	return err
}

// UnpairReplicationPeer removes a paired redundant hub. When no paired peers
// remain, the log and resync state are cleared.
func UnpairReplicationPeer(ctx context.Context, db *sql.DB, hubID string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM replication_peers WHERE hub_id = ?`, hubID); err != nil {
		return err
	}
	var remaining int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM replication_peers`).Scan(&remaining); err != nil {
		return err
	}
	if remaining == 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM replication_log`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM replication_state`); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// AckReplicationPeer records the highest sequence applied by hubID and prunes
// entries acknowledged by every paired peer.
func AckReplicationPeer(ctx context.Context, db *sql.DB, hubID string, seq int64, now time.Time) error {
	if now.IsZero() {
		now = time.Now()
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE replication_peers
		SET ack_seq = CASE WHEN ack_seq < ? THEN ? ELSE ack_seq END, updated_at = ?
		WHERE hub_id = ?`,
		seq, seq, now.UTC().Format(time.RFC3339), hubID,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("replication peer %q is not paired", hubID)
	}

	var minAck sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MIN(ack_seq) FROM replication_peers`).Scan(&minAck); err != nil {
		return err
	}
	if minAck.Valid && minAck.Int64 > 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM replication_log WHERE seq <= ?`, minAck.Int64); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ReadReplicationStatus returns the current peer count, pending log size, and
// whether resync_needed is set.
func ReadReplicationStatus(ctx context.Context, db *sql.DB) (ReplicationStatus, error) {
	var st ReplicationStatus
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM replication_peers`).Scan(&st.PairedPeers); err != nil {
		return st, err
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(byte_size), 0) FROM replication_log`).Scan(&st.PendingRows, &st.PendingBytes); err != nil {
		return st, err
	}
	var resync int
	var reason string
	err := db.QueryRowContext(ctx, `SELECT resync_needed, reason FROM replication_state WHERE id = 1`).Scan(&resync, &reason)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return st, err
	}
	st.ResyncNeeded = resync != 0
	st.ResyncReason = reason
	return st, nil
}

// ReadReplicationLog returns up to limit entries after afterSeq, ordered by seq.
func ReadReplicationLog(ctx context.Context, db *sql.DB, afterSeq int64, limit int) ([]ReplicationEntry, error) {
	if limit <= 0 {
		limit = 1000
	}
	rows, err := db.QueryContext(ctx, `
		SELECT seq, table_name, op, row_key, row_image, term, schema_version, byte_size, created_at
		FROM replication_log
		WHERE seq > ?
		ORDER BY seq ASC
		LIMIT ?`, afterSeq, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []ReplicationEntry
	for rows.Next() {
		var e ReplicationEntry
		if err := rows.Scan(&e.Seq, &e.Table, &e.Op, &e.RowKey, &e.RowImage, &e.Term, &e.SchemaVersion, &e.ByteSize, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ApplyReplicationEntries applies a batch of entries to a replica database in
// sequence order inside a single transaction. Entries are idempotent: upsert by
// primary key, delete by primary key.
func ApplyReplicationEntries(ctx context.Context, db *sql.DB, entries []ReplicationEntry) error {
	if len(entries) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, e := range entries {
		class, ok := ClassifyTable(e.Table)
		if !ok || !class.ShouldReplicate() {
			return fmt.Errorf("cannot apply entry for non-replicated table %q", e.Table)
		}
		pk, err := unmarshalRow(e.RowKey)
		if err != nil {
			return fmt.Errorf("unmarshal row key for %s seq %d: %w", e.Table, e.Seq, err)
		}
		pkCols := slices.Sorted(maps.Keys(pk))
		if len(pkCols) == 0 {
			return fmt.Errorf("empty row key for %s seq %d", e.Table, e.Seq)
		}

		switch e.Op {
		case ReplicationOpDelete:
			where := make([]string, len(pkCols))
			args := make([]any, len(pkCols))
			for i, col := range pkCols {
				where[i] = quoteIdent(col) + " = ?"
				args[i] = pk[col]
			}
			q := `DELETE FROM ` + quoteIdent(e.Table) + ` WHERE ` + strings.Join(where, " AND ")
			if _, err := tx.ExecContext(ctx, q, args...); err != nil {
				return fmt.Errorf("apply delete on %s seq %d: %w", e.Table, e.Seq, err)
			}
		case ReplicationOpUpsert:
			img, err := unmarshalRow(e.RowImage)
			if err != nil {
				return fmt.Errorf("unmarshal row image for %s seq %d: %w", e.Table, e.Seq, err)
			}
			cols := slices.Sorted(maps.Keys(img))
			if len(cols) == 0 {
				return fmt.Errorf("empty row image for %s seq %d", e.Table, e.Seq)
			}
			placeholders := make([]string, len(cols))
			args := make([]any, len(cols))
			var updates []string
			for i, col := range cols {
				placeholders[i] = "?"
				args[i] = img[col]
				if _, isPK := pk[col]; !isPK {
					updates = append(updates, quoteIdent(col)+" = excluded."+quoteIdent(col))
				}
			}
			conflict := quoteList(pkCols)
			var onConflict string
			if len(updates) == 0 {
				onConflict = ` ON CONFLICT (` + conflict + `) DO NOTHING`
			} else {
				onConflict = ` ON CONFLICT (` + conflict + `) DO UPDATE SET ` + strings.Join(updates, ", ")
			}
			q := `INSERT INTO ` + quoteIdent(e.Table) + ` (` + quoteList(cols) + `) VALUES (` + strings.Join(placeholders, ", ") + `)` + onConflict
			if _, err := tx.ExecContext(ctx, q, args...); err != nil {
				return fmt.Errorf("apply upsert on %s seq %d: %w", e.Table, e.Seq, err)
			}
		default:
			return fmt.Errorf("unknown replication op %q at seq %d", e.Op, e.Seq)
		}
	}
	highest := entries[len(entries)-1].Seq
	if _, err := tx.ExecContext(ctx, `INSERT INTO replication_state (id, resync_needed, reason, last_applied_seq) VALUES (1, 0, '', ?) ON CONFLICT (id) DO UPDATE SET last_applied_seq = excluded.last_applied_seq`, highest); err != nil {
		return fmt.Errorf("update replication cursor: %w", err)
	}
	return tx.Commit()
}

// bytesKey marks a []byte value in a row key or image. JSON has no bytes type,
// and a column value is never an object, so the mark cannot be mistaken.
const bytesKey = "$bytes"

// marshalRow encodes the columns of a row for replication_log.
func marshalRow(row map[string]any) ([]byte, error) {
	out := make(map[string]any, len(row))
	for col, v := range row {
		if b, ok := v.([]byte); ok {
			v = nil // a nil slice is NULL
			if b != nil {
				v = map[string][]byte{bytesKey: b}
			}
		}
		out[col] = v
	}
	return json.Marshal(out)
}

// unmarshalRow is the inverse of marshalRow. Integers keep all their digits.
func unmarshalRow(s string) (map[string]any, error) {
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	var row map[string]any
	if err := d.Decode(&row); err != nil {
		return nil, err
	}
	for col, v := range row {
		switch x := v.(type) {
		case json.Number:
			if n, err := x.Int64(); err == nil {
				row[col] = n
				continue
			}
			f, err := x.Float64()
			if err != nil {
				return nil, fmt.Errorf("column %s: %w", col, err)
			}
			row[col] = f
		case map[string]any:
			enc, ok := x[bytesKey].(string)
			if !ok {
				return nil, fmt.Errorf("column %s: unexpected object", col)
			}
			b, err := base64.StdEncoding.DecodeString(enc)
			if err != nil {
				return nil, fmt.Errorf("column %s: %w", col, err)
			}
			row[col] = b
		}
	}
	return row, nil
}

// ReplicatedTableSums computes the order-independent row count and checksum
// (#124) for every replicated table in db.
func ReplicatedTableSums(ctx context.Context, db *sql.DB, typ string) ([]TableSum, error) {
	tables, err := listTables(ctx, db, typ == TypePostgres)
	if err != nil {
		return nil, err
	}
	var out []TableSum
	for _, t := range tables {
		class, ok := ClassifyTable(t.Name)
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrUnclassifiedTable, t.Name)
		}
		if !class.ShouldReplicate() {
			continue
		}
		rows, err := db.QueryContext(ctx, `SELECT `+quoteList(t.Columns)+` FROM `+quoteIdent(t.Name))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", t.Name, err)
		}
		sum, sumErr := sumRows(t, rows, nil)
		_ = rows.Close()
		if sumErr != nil {
			return nil, sumErr
		}
		out = append(out, sum)
	}
	return out, nil
}
