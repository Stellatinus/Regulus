package hub

import (
	"os"
	"testing"

	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/storage"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

// useTestDatabase points the hub of a test at PostgreSQL when
// REGULUS_TEST_DATABASE_URL is set, so the whole hub runs on both backends.
func useTestDatabase(t *testing.T, cfg *config.Config) {
	t.Helper()
	if cfg.Database.Host == keepSQLite {
		cfg.Database.Host = ""
		return
	}
	// A configuration that already has a schema keeps it: the schema is dropped
	// when the test that first asked for it ends, so a hub restarted in a
	// subtest finds the rows of the one before it (#691).
	if !storagetest.Postgres() || cfg.Database.Schema != "" {
		return
	}
	s := storagetest.Config(t, cfg.DataDir)
	cfg.Database = config.Database{
		Type: s.Type, Host: s.Host, Port: s.Port, Name: s.Name, User: s.User,
		Password: s.Password, SSLMode: s.SSLMode, Schema: s.Schema,
	}
}

// keepSQLite, as database.host of a test's configuration, keeps that hub on
// SQLite even when the tests run on PostgreSQL (a move from SQLite, #124).
const keepSQLite = "keep-sqlite"

// EnvOneConnection makes every hub of the tests use one SQLite connection for
// reads and writes, as before the read pool existed (#219). Code that queries
// the database while a transaction or a result set of its own holds that
// connection then hangs, and the test times out: `make test-one-connection`
// and CI run the hub tests this way.
const EnvOneConnection = "REGULUS_TEST_ONE_CONNECTION"

func init() {
	if os.Getenv(EnvOneConnection) != "" {
		tuneStorage = func(c *storage.Config) { c.ReadConns = -1 }
	}
}
