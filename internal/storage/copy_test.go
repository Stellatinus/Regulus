package storage_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

// seedRows are rows in tables with identities, foreign keys, the tables a
// backup leaves out (sessions, pending logins, metrics) and every value kind.
var seedRows = []string{
	`INSERT INTO users (username, password_hash, role, created_at) VALUES ('admin', 'hash-a', 'admin', '2026-01-01T00:00:00Z')`,
	`INSERT INTO users (username, password_hash, role, created_at) VALUES ('Gina', 'hash-g', 'viewer', '2026-01-02T00:00:00Z')`,
	`INSERT INTO sessions (token_hash, user_id, created_at, expires_at) VALUES ('tok', 1, '2026-01-01T00:00:00Z', '2099-01-01T00:00:00Z')`,
	`INSERT INTO pending_logins (token_hash, user_id, created_at, expires_at) VALUES ('pend', 2, '2026-01-01T00:00:00Z', '2099-01-01T00:00:00Z')`,
	`INSERT INTO audit_log (at, actor, event, detail) VALUES ('2026-01-01T00:00:00Z', 'admin', 'login', 'it''s "quoted" ?')`,
	`INSERT INTO audit_log (at, actor, event) VALUES ('2026-01-02T00:00:00Z', 'gina', 'logout')`,
	`INSERT INTO metric_buckets (agent_id, tier, start, samples, load1, mem_used, mem_total, swap_used, swap_total) VALUES ('a', 1, 60, 2, 0.25, 1, 2, 3, 4)`,
	`INSERT INTO metric_buckets (agent_id, tier, start, samples, load1, mem_used, mem_total, swap_used, swap_total) VALUES ('a', 1, 120, 2, 2.0, 1, 2, 3, 4)`,
}

func seed(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, q := range seedRows {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

func sqliteCfg(dir string) storage.Config {
	return storage.Config{Type: storage.TypeSQLite, DataDir: dir}
}

// postgresPair gives a migrated, seeded SQLite source and an empty PostgreSQL
// target (a schema of its own), or skips without a PostgreSQL to test on.
func needPostgres(t *testing.T) {
	t.Helper()
	if !storagetest.Postgres() {
		t.Skip("set " + storagetest.EnvURL + " to run the copy tests that need PostgreSQL")
	}
}

func sums(t *testing.T, cfg storage.Config) (int, []storage.TableSum) {
	t.Helper()
	v, s, err := storage.Checksums(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return v, s
}

func equalSums(t *testing.T, a, b []storage.TableSum) {
	t.Helper()
	if len(a) != len(b) {
		t.Fatalf("%d tables against %d", len(a), len(b))
	}
	byName := map[string]storage.TableSum{}
	for _, s := range b {
		byName[s.Name] = s
	}
	for _, s := range a {
		if err := storage.SameSum(s, byName[s.Name]); err != nil {
			t.Error(err)
		}
	}
}

func TestCopyBothWays(t *testing.T) {
	needPostgres(t)
	ctx := context.Background()
	srcDir := t.TempDir()
	src := sqliteCfg(srcDir)
	db, err := storage.Open(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	seed(t, db)
	_ = db.Close()
	_, before := sums(t, src)
	info, _ := os.Stat(storage.SQLitePath(srcDir))

	pg := storagetest.Config(t, t.TempDir())
	var progress []storage.CopyProgress
	rep, err := storage.Copy(ctx, src, pg, storage.CopyOptions{Progress: func(p storage.CopyProgress) { progress = append(progress, p) }})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Rows() != int64(len(seedRows)) {
		t.Errorf("copied %d rows, want %d", rep.Rows(), len(seedRows))
	}
	if len(progress) == 0 || progress[len(progress)-1].Tables != len(rep.Tables) {
		t.Errorf("progress = %+v", progress)
	}
	_, onPG := sums(t, pg)
	equalSums(t, before, onPG)
	_, after := sums(t, src)
	equalSums(t, before, after)
	if info2, _ := os.Stat(storage.SQLitePath(srcDir)); !info2.ModTime().Equal(info.ModTime()) || info2.Size() != info.Size() {
		t.Error("the source file changed")
	}

	// The hub opens the copy, and new rows get new ids (sequences reset).
	pdb, err := storage.Open(ctx, pg)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := pdb.QueryRow(`INSERT INTO users (username, password_hash, role, created_at) VALUES ('new', 'h', 'viewer', '2026-02-01T00:00:00Z') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if id != 3 {
		t.Errorf("new id = %d, want 3", id)
	}
	var n int
	if err := pdb.QueryRow(`SELECT COUNT(*) FROM users WHERE username = 'gina'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("case-insensitive name lookup on the copy: %d, %v", n, err)
	}
	_ = pdb.Close()

	// And back: PostgreSQL into a new SQLite data directory.
	backDir := t.TempDir()
	rep2, err := storage.Copy(ctx, pg, sqliteCfg(backDir), storage.CopyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if rep2.Rows() != int64(len(seedRows))+1 {
		t.Errorf("copied back %d rows", rep2.Rows())
	}
	_, onPG2 := sums(t, pg)
	_, back := sums(t, sqliteCfg(backDir))
	equalSums(t, onPG2, back)
	if _, err := os.Stat(storage.SQLitePath(backDir) + ".migrating"); !errors.Is(err, os.ErrNotExist) {
		t.Error("the temporary file is left behind")
	}
	if _, err := storage.Open(ctx, sqliteCfg(backDir)); err != nil {
		t.Fatalf("the hub cannot open the copied file: %v", err)
	}
}

func TestCopyRefusesANonEmptyTarget(t *testing.T) {
	needPostgres(t)
	ctx := context.Background()
	src := sqliteCfg(t.TempDir())
	db, err := storage.Open(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	seed(t, db)
	_ = db.Close()
	dir := t.TempDir()
	pg := storagetest.Config(t, dir)
	pdb, err := storage.Open(ctx, pg) // migrated: has the hub's tables
	if err != nil {
		t.Fatal(err)
	}
	_ = pdb.Close()
	if _, err := storage.Copy(ctx, src, pg, storage.CopyOptions{}); !errors.Is(err, storage.ErrNotEmpty) {
		t.Fatalf("err = %v, want ErrNotEmpty", err)
	}
	st, err := storage.InspectTarget(ctx, pg)
	if err != nil || st.Empty {
		t.Errorf("InspectTarget = %+v, %v", st, err)
	}

	// A SQLite target with a file is refused, or moved aside on request.
	sdir := t.TempDir()
	sdb, err := storage.Open(ctx, sqliteCfg(sdir))
	if err != nil {
		t.Fatal(err)
	}
	_ = sdb.Close()
	if _, err := storage.Copy(ctx, pg, sqliteCfg(sdir), storage.CopyOptions{}); !errors.Is(err, storage.ErrNotEmpty) {
		t.Fatalf("err = %v, want ErrNotEmpty", err)
	}
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	rep, err := storage.Copy(ctx, pg, sqliteCfg(sdir), storage.CopyOptions{MoveAside: true, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(sdir, "regulus.db.before-migration-20261210T080000Z")
	if rep.MovedAside != want {
		t.Errorf("moved aside to %q, want %q", rep.MovedAside, want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Error(err)
	}
}

// A copy that fails half way leaves the source as it was and the target empty.
func TestCopyFailureLeavesBothAsTheyWere(t *testing.T) {
	needPostgres(t)
	src := sqliteCfg(t.TempDir())
	db, err := storage.Open(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	seed(t, db)
	_ = db.Close()
	_, before := sums(t, src)
	pg := storagetest.Config(t, t.TempDir())

	for _, dst := range []struct {
		name     string
		from, to storage.Config
	}{{"to postgres", src, pg}, {"to sqlite", pg, sqliteCfg(t.TempDir())}} {
		t.Run(dst.name, func(t *testing.T) {
			if dst.from.IsPostgres() {
				// a source to copy from: fill pg first
				if _, err := storage.Copy(context.Background(), src, pg, storage.CopyOptions{}); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			_, err := storage.Copy(ctx, dst.from, dst.to, storage.CopyOptions{Progress: func(p storage.CopyProgress) {
				if p.Index == 3 {
					cancel()
				}
			}})
			if err == nil {
				t.Fatal("the copy did not fail")
			}
			st, err := storage.InspectTarget(context.Background(), dst.to)
			if err != nil || !st.Empty {
				t.Errorf("target after a failed copy: %+v, %v", st, err)
			}
			if !dst.to.IsPostgres() {
				if _, err := os.Stat(storage.SQLitePath(dst.to.DataDir) + ".migrating"); !errors.Is(err, os.ErrNotExist) {
					t.Error("the temporary file is left behind")
				}
			}
			_, after := sums(t, src)
			equalSums(t, before, after)
		})
	}
}

func TestCopySameBackendIsRefused(t *testing.T) {
	_, err := storage.Copy(context.Background(), sqliteCfg(t.TempDir()), sqliteCfg(t.TempDir()), storage.CopyOptions{})
	if !errors.Is(err, storage.ErrSameBackend) {
		t.Fatalf("err = %v", err)
	}
}

// Checksums of the same rows agree whatever the order of the rows, and
// differ when one value changes.
func TestChecksumsSQLite(t *testing.T) {
	ctx := context.Background()
	a, b := sqliteCfg(t.TempDir()), sqliteCfg(t.TempDir())
	for i, cfg := range []storage.Config{a, b} {
		db, err := storage.Open(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		rows := seedRows[4:6]
		if i == 1 {
			rows = []string{seedRows[5], seedRows[4]}
		}
		for _, q := range rows {
			if _, err := db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		if i == 1 { // the ids follow the insertion order: put them back
			if _, err := db.Exec(`UPDATE audit_log SET id = id + 10`); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`UPDATE audit_log SET id = CASE actor WHEN 'admin' THEN 1 ELSE 2 END`); err != nil {
				t.Fatal(err)
			}
		}
		_ = db.Close()
	}
	_, sa := sums(t, a)
	_, sb := sums(t, b)
	equalSums(t, sa, sb)

	db, err := storage.Open(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE audit_log SET detail = 'changed' WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	_, sb = sums(t, b)
	differ := false
	for i := range sa {
		if storage.SameSum(sa[i], sb[i]) != nil {
			differ = true
		}
	}
	if !differ {
		t.Error("a changed value gives the same checksum")
	}
}
