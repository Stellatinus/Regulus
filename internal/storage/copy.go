package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Copy moves the whole database from one backend to the other (#124,
// docs/database.md, "Moving to the other database"). The hub's migration
// (internal/dbmigrate) is built on it. Rules:
//
//   - The source is only read: a consistent view of it (the VACUUM INTO copy
//     that Export makes for SQLite, one REPEATABLE READ transaction on
//     PostgreSQL). It is never changed or deleted.
//   - Every table is copied, sessions and pending logins included, so nobody
//     notices the move; only schema_migrations is made by the target's own
//     migrations.
//   - The rows go into the target in one transaction: on PostgreSQL the schema
//     too (its DDL is transactional), on SQLite the new file is built under a
//     temporary name and renamed into place only when everything is checked.
//     A failure at any point leaves the target as it was.
//   - Before the transaction commits, every table of the target is read back
//     and its row count and checksum compared with what was read from the
//     source; foreign keys are checked; on PostgreSQL the identity sequences
//     are moved past the copied ids.

// ErrSameBackend is the answer to a copy whose source and target use the same
// kind of database.
var ErrSameBackend = errors.New("the source and the target use the same kind of database")

// ErrCopyMismatch is returned when the target does not hold what was read from
// the source; nothing was committed.
var ErrCopyMismatch = errors.New("the copy does not match the source")

// TableSum is the row count and checksum of one table. The checksum does not
// depend on the order of the rows or on the backend: it is the sum, modulo
// 2^64, of a hash of each row's values in a form both backends give alike.
type TableSum struct {
	Name     string `json:"name"`
	Rows     int64  `json:"rows"`
	Checksum string `json:"checksum"`
}

// CopyProgress is told while Copy runs.
type CopyProgress struct {
	// Table is the table being copied, Index its position from 1, of Tables.
	Table  string
	Index  int
	Tables int
	// Rows is how many rows of all tables have been copied so far.
	Rows int64
}

// CopyOptions are the choices of a copy.
type CopyOptions struct {
	// MoveAside applies to a SQLite target that already has a database file:
	// that file is renamed (regulus.db.before-migration-TIME) instead of the
	// copy being refused. It is never deleted. A PostgreSQL target that is not
	// empty is always refused: a database cannot be moved aside.
	MoveAside bool
	// Progress, when set, is told when a table starts and every few thousand
	// rows. It must not block.
	Progress func(CopyProgress)
	// Now is the clock for the name of a moved-aside file.
	Now func() time.Time
}

// CopyReport is what Copy did.
type CopyReport struct {
	// Schema is the schema version of the copy.
	Schema int `json:"schema"`
	// Tables are the tables copied, in the order they were copied, with the
	// count and checksum the source and the target both have.
	Tables []TableSum `json:"tables"`
	// MovedAside is the path an existing SQLite target was renamed to.
	MovedAside string `json:"moved_aside,omitempty"`
}

// Rows is the total number of rows copied.
func (r CopyReport) Rows() int64 {
	var n int64
	for _, t := range r.Tables {
		n += t.Rows
	}
	return n
}

// TargetState says whether cfg names a database that a copy may go into.
type TargetState struct {
	// Empty: no hub tables (and, for SQLite, no database file).
	Empty bool
	// Schema is the schema version found, 0 when Empty.
	Schema int
}

// InspectTarget looks at the database cfg names, without creating or
// changing anything, and reports whether it is empty.
func InspectTarget(ctx context.Context, cfg Config) (TargetState, error) {
	if err := cfg.Validate(); err != nil {
		return TargetState{}, err
	}
	if !cfg.IsPostgres() {
		if !HasSQLite(cfg.DataDir) {
			return TargetState{Empty: true}, nil
		}
		v, err := SQLiteSchemaVersion(ctx, cfg.DataDir)
		if err != nil {
			return TargetState{}, err
		}
		// A file with no schema is still a file a copy would replace.
		return TargetState{Empty: false, Schema: v}, nil
	}
	db, err := openPostgres(cfg)
	if err != nil {
		return TargetState{}, err
	}
	defer func() { _ = db.Close() }()
	if err := db.PingContext(ctx); err != nil {
		return TargetState{}, fmt.Errorf("connect to database: %s", Explain(err))
	}
	if _, err := verifySchema(ctx, db, cfg); err != nil {
		return TargetState{}, err
	}
	exists, err := hasMigrationsTable(ctx, db, dialects[TypePostgres])
	if err != nil || !exists {
		return TargetState{Empty: !exists}, err
	}
	v, err := highestMigration(ctx, db)
	return TargetState{Schema: v}, err
}

// Size estimates how many bytes the hub's data takes in the database cfg
// names: the file and its write-ahead log for SQLite, the tables with their
// indexes in the hub's schema for PostgreSQL.
func Size(ctx context.Context, cfg Config) (int64, error) {
	if err := cfg.Validate(); err != nil {
		return 0, err
	}
	if !cfg.IsPostgres() {
		var n int64
		for _, suffix := range []string{"", "-wal"} {
			if info, err := os.Stat(SQLitePath(cfg.DataDir) + suffix); err == nil {
				n += info.Size()
			}
		}
		return n, nil
	}
	db, err := openPostgres(cfg)
	if err != nil {
		return 0, err
	}
	defer func() { _ = db.Close() }()
	var n sql.NullInt64
	err = db.QueryRowContext(ctx, `SELECT SUM(pg_total_relation_size(c.oid)) FROM pg_class c
		WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'`).Scan(&n)
	if err != nil {
		return 0, errors.New(Explain(err))
	}
	return n.Int64, nil
}

// Checksums reads a consistent view of the database cfg names (the hub may be
// running) and returns the schema version and the count and checksum of every
// table a copy carries, in copy order.
func Checksums(ctx context.Context, cfg Config) (int, []TableSum, error) {
	var sums []TableSum
	schema, err := exportWith(ctx, cfg, copied, func(t Table, rows Rows) error {
		s, err := sumRows(t, rows, nil)
		sums = append(sums, s)
		return err
	})
	return schema, sums, err
}

// copied is the choice of tables of a copy: all but schema_migrations.
func copied(name string) bool { return name != "schema_migrations" }

// Copy copies the database src names into the empty database dst names. See
// the comment at the top of this file.
func Copy(ctx context.Context, src, dst Config, opts CopyOptions) (CopyReport, error) {
	if err := src.Validate(); err != nil {
		return CopyReport{}, fmt.Errorf("source: %w", err)
	}
	if err := dst.Validate(); err != nil {
		return CopyReport{}, fmt.Errorf("target: %w", err)
	}
	if src.IsPostgres() == dst.IsPostgres() {
		return CopyReport{}, ErrSameBackend
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	latest, err := LatestSchema(dst)
	if err != nil {
		return CopyReport{}, err
	}
	if dst.IsPostgres() {
		return copyToPostgres(ctx, src, dst, latest, opts)
	}
	return copyToSQLite(ctx, src, dst, latest, opts)
}

// copyToPostgres makes the schema and copies the rows in one transaction.
func copyToPostgres(ctx context.Context, src, dst Config, latest int, opts CopyOptions) (CopyReport, error) {
	db, err := openPostgres(dst)
	if err != nil {
		return CopyReport{}, err
	}
	defer func() { _ = db.Close() }()
	if err := db.PingContext(ctx); err != nil {
		return CopyReport{}, fmt.Errorf("connect to the target: %s", Explain(err))
	}
	if _, err := verifySchema(ctx, db, dst); err != nil {
		return CopyReport{}, err
	}
	d := dialects[TypePostgres]
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return CopyReport{}, errors.New(Explain(err))
	}
	defer tx.Rollback() //nolint:errcheck // no-op after a successful commit
	// The lock the migration runner takes, for this transaction only: a hub
	// starting on this database meanwhile waits, then finds the schema made.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('regulus-migrate'))`); err != nil {
		return CopyReport{}, errors.New(Explain(err))
	}
	var present bool
	if err := tx.QueryRowContext(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&present); err != nil {
		return CopyReport{}, errors.New(Explain(err))
	}
	if present {
		return CopyReport{}, fmt.Errorf("%s: %w", dst.Describe(), ErrNotEmpty)
	}
	if err := applyInTx(ctx, tx, d); err != nil {
		return CopyReport{}, err
	}
	rep, err := copyRows(ctx, src, tx, true, latest, opts)
	if err != nil {
		return CopyReport{}, err
	}
	if err := tx.Commit(); err != nil {
		return CopyReport{}, fmt.Errorf("commit the copy: %s", Explain(err))
	}
	return rep, nil
}

// applyInTx makes the whole schema inside tx (PostgreSQL only: SQLite runs a
// migration with foreign keys off, which a transaction cannot switch).
func applyInTx(ctx context.Context, tx *sql.Tx, d dialect) error {
	migrations, err := loadMigrations(migrationFiles, d.dir)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, d.createMigrations); err != nil {
		return fmt.Errorf("create schema_migrations: %s", Explain(err))
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE schema_migrations ADD COLUMN IF NOT EXISTS reader_min BIGINT NOT NULL DEFAULT 0`); err != nil {
		return fmt.Errorf("add schema_migrations.reader_min: %s", Explain(err))
	}
	for _, m := range migrations {
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			return fmt.Errorf("migration %04d_%s: %s", m.version, m.name, Explain(err))
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, name, reader_min) VALUES (?, ?, ?)`, m.version, m.name, m.readerMin); err != nil {
			return fmt.Errorf("migration %04d_%s: %s", m.version, m.name, Explain(err))
		}
	}
	return nil
}

// copyToSQLite builds the new file under a temporary name and puts it in
// place only when the copy is committed and checked.
func copyToSQLite(ctx context.Context, src, dst Config, latest int, opts CopyOptions) (rep CopyReport, err error) {
	if err := os.MkdirAll(dst.DataDir, 0o750); err != nil {
		return rep, fmt.Errorf("create data directory: %w", err)
	}
	final := SQLitePath(dst.DataDir)
	if HasSQLite(dst.DataDir) && !opts.MoveAside {
		return rep, fmt.Errorf("%s: %w (choose to move it aside, or move it yourself)", final, ErrNotEmpty)
	}
	tmp := filepath.Join(dst.DataDir, FileName+".migrating")
	removeSQLite(tmp)
	defer func() {
		if err != nil {
			removeSQLite(tmp)
		}
	}()

	db, err := sql.Open("sqlite", dsn(tmp))
	if err != nil {
		return rep, fmt.Errorf("create %s: %w", tmp, err)
	}
	db.SetMaxOpenConns(1)
	closed := false
	defer func() {
		if !closed {
			_ = db.Close()
		}
	}()
	if err := Migrate(ctx, db, TypeSQLite); err != nil {
		return rep, err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return rep, err
	}
	// Foreign keys are checked once at the end, for the whole copy.
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		_ = conn.Close()
		return rep, err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		_ = conn.Close()
		return rep, err
	}
	rep, err = copyRows(ctx, src, tx, false, latest, opts)
	if err == nil {
		err = tx.Commit()
	} else {
		_ = tx.Rollback()
	}
	_ = conn.Close()
	if err != nil {
		return CopyReport{}, err
	}
	var check string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&check); err != nil || check != "ok" {
		return CopyReport{}, fmt.Errorf("the new database file is damaged (%s, %v)", check, err)
	}
	closed = true
	if err := db.Close(); err != nil {
		return CopyReport{}, err
	}
	if info, serr := os.Stat(dst.DataDir); serr == nil {
		chownLike(tmp, info) // a root process must leave a file the hub can open
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return CopyReport{}, err
	}
	if HasSQLite(dst.DataDir) {
		aside := final + ".before-migration-" + opts.Now().UTC().Format("20060102T150405Z")
		for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
			if err := os.Rename(final+suffix, aside+suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
				return CopyReport{}, fmt.Errorf("move the existing database aside: %w", err)
			}
		}
		rep.MovedAside = aside
	}
	if err := os.Rename(tmp, final); err != nil {
		return CopyReport{}, err
	}
	if d, err := os.Open(dst.DataDir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return rep, nil
}

func removeSQLite(path string) {
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		_ = os.Remove(path + suffix)
	}
}

// copyRows reads the source and writes every row into tx, then checks the
// target against what was read. It does not commit.
func copyRows(ctx context.Context, src Config, tx *sql.Tx, postgres bool, latest int, opts CopyOptions) (CopyReport, error) {
	have, err := listTables(ctx, tx, postgres)
	if err != nil {
		return CopyReport{}, err
	}
	known := map[string]Table{}
	for _, t := range have {
		known[t.Name] = t
	}
	var rep CopyReport
	var total int64
	index := 0
	tables := 0
	for _, t := range have {
		if copied(t.Name) {
			tables++
		}
	}
	schema, err := exportWith(ctx, src, copied, func(t Table, rows Rows) error {
		index++
		kt, ok := known[t.Name]
		if !ok {
			return fmt.Errorf("the source has a table %q that the target's schema does not have", t.Name)
		}
		for _, c := range t.Columns {
			if !contains(kt.Columns, c) {
				return fmt.Errorf("the source has a column %s.%s that the target's schema does not have", t.Name, c)
			}
		}
		if opts.Progress != nil {
			opts.Progress(CopyProgress{Table: t.Name, Index: index, Tables: tables, Rows: total})
		}
		marks := strings.TrimSuffix(strings.Repeat("?, ", len(t.Columns)), ", ")
		stmt, err := tx.PrepareContext(ctx, `INSERT INTO `+quoteIdent(t.Name)+` (`+quoteList(t.Columns)+`) VALUES (`+marks+`)`)
		if err != nil {
			return fmt.Errorf("insert into %s: %s", t.Name, Explain(err))
		}
		defer func() { _ = stmt.Close() }()
		sum, err := sumRows(t, rows, func(vals []any) error {
			if _, err := stmt.ExecContext(ctx, vals...); err != nil {
				return fmt.Errorf("insert into %s: %s", t.Name, Explain(err))
			}
			total++
			if opts.Progress != nil && total%5000 == 0 {
				opts.Progress(CopyProgress{Table: t.Name, Index: index, Tables: tables, Rows: total})
			}
			return nil
		})
		rep.Tables = append(rep.Tables, sum)
		return err
	})
	if err != nil {
		return CopyReport{}, err
	}
	if schema != latest {
		return CopyReport{}, fmt.Errorf("the source is at schema version %d and this Regulus is at %d: start the hub of this version on it first (it applies the migrations), then move it", schema, latest)
	}
	rep.Schema = schema

	if postgres {
		if err := resetIdentities(ctx, tx); err != nil {
			return CopyReport{}, err
		}
	} else {
		var table sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT "table" FROM pragma_foreign_key_check LIMIT 1`).Scan(&table)
		if err == nil {
			return CopyReport{}, fmt.Errorf("%w: rows of %s refer to rows that are not there", ErrCopyMismatch, table.String)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return CopyReport{}, err
		}
	}

	// Read the target back, in the same transaction, and compare.
	for _, want := range rep.Tables {
		t := known[want.Name]
		cols := t.Columns
		rows, err := tx.QueryContext(ctx, `SELECT `+quoteList(cols)+` FROM `+quoteIdent(t.Name))
		if err != nil {
			return CopyReport{}, fmt.Errorf("read back %s: %s", t.Name, Explain(err))
		}
		// sumRows hashes the columns by name, so the target's column order
		// does not matter.
		got, err := sumRows(Table{Name: t.Name, Columns: cols}, rows, nil)
		_ = rows.Close()
		if err != nil {
			return CopyReport{}, err
		}
		if err := SameSum(want, got); err != nil {
			return CopyReport{}, err
		}
	}
	return rep, nil
}

// SameSum reports, as an ErrCopyMismatch, a table whose count or checksum
// differs.
func SameSum(want, got TableSum) error {
	if want.Rows != got.Rows || want.Checksum != got.Checksum {
		return fmt.Errorf("%w: table %s has %d rows (checksum %s) in the source and %d (checksum %s) in the target",
			ErrCopyMismatch, want.Name, want.Rows, want.Checksum, got.Rows, got.Checksum)
	}
	return nil
}

// sumRows reads rows to the end, gives each row's values to each (when set)
// and returns the count and checksum. The values are hashed in the order of
// the column names sorted, so two reads of one table with the columns in a
// different order give the same checksum.
func sumRows(t Table, rows Rows, each func([]any) error) (TableSum, error) {
	order := sortedIndex(t.Columns)
	vals := make([]any, len(t.Columns))
	ptrs := make([]any, len(t.Columns))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	var n int64
	var sum uint64
	h := sha256.New()
	var buf []byte
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return TableSum{}, fmt.Errorf("read %s: %s", t.Name, Explain(err))
		}
		buf = buf[:0]
		for _, i := range order {
			buf = appendCanonical(buf, t.Columns[i], vals[i])
		}
		h.Reset()
		h.Write(buf)
		sum += binary.BigEndian.Uint64(h.Sum(nil)[:8])
		n++
		if each != nil {
			if err := each(vals); err != nil {
				return TableSum{}, err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return TableSum{}, fmt.Errorf("read %s: %s", t.Name, Explain(err))
	}
	return TableSum{Name: t.Name, Rows: n, Checksum: fmt.Sprintf("%016x", sum)}, nil
}

func sortedIndex(cols []string) []int {
	idx := make([]int, len(cols))
	for i := range idx {
		idx[i] = i
	}
	// insertion sort: tables have a handful of columns
	for i := 1; i < len(idx); i++ {
		for j := i; j > 0 && cols[idx[j]] < cols[idx[j-1]]; j-- {
			idx[j], idx[j-1] = idx[j-1], idx[j]
		}
	}
	return idx
}

// appendCanonical writes one value in a form that is the same whichever
// backend gave it: integers of any width as decimal, floats in their shortest
// form, text and bytes alike (SQLite may give either for TEXT), time in
// RFC 3339 UTC, NULL as its own mark.
func appendCanonical(buf []byte, col string, v any) []byte {
	buf = append(buf, col...)
	buf = append(buf, '=')
	switch x := v.(type) {
	case nil:
		return append(buf, 'N', 0)
	case int64:
		buf = append(buf, 'I')
		buf = strconv.AppendInt(buf, x, 10)
	case int32:
		buf = append(buf, 'I')
		buf = strconv.AppendInt(buf, int64(x), 10)
	case int16:
		buf = append(buf, 'I')
		buf = strconv.AppendInt(buf, int64(x), 10)
	case int:
		buf = append(buf, 'I')
		buf = strconv.AppendInt(buf, int64(x), 10)
	case bool:
		buf = append(buf, 'I')
		if x {
			buf = append(buf, '1')
		} else {
			buf = append(buf, '0')
		}
	case float64:
		buf = appendFloat(buf, x)
	case float32:
		buf = appendFloat(buf, float64(x))
	case string:
		buf = append(buf, 'S')
		buf = strconv.AppendInt(buf, int64(len(x)), 10)
		buf = append(buf, ':')
		buf = append(buf, x...)
	case []byte:
		buf = append(buf, 'S')
		buf = strconv.AppendInt(buf, int64(len(x)), 10)
		buf = append(buf, ':')
		buf = append(buf, x...)
	case time.Time:
		buf = append(buf, 'T')
		buf = x.UTC().AppendFormat(buf, time.RFC3339Nano)
	default:
		buf = append(buf, 'X')
		buf = fmt.Appendf(buf, "%v", x)
	}
	return append(buf, 0)
}

func appendFloat(buf []byte, f float64) []byte {
	if f == math.Trunc(f) && math.Abs(f) < 1<<53 {
		// 2.0 from one backend and 2 from the other are the same value.
		buf = append(buf, 'I')
		return strconv.AppendInt(buf, int64(f), 10)
	}
	buf = append(buf, 'F')
	return strconv.AppendFloat(buf, f, 'g', -1, 64)
}
