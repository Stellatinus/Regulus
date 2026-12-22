package storage

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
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
