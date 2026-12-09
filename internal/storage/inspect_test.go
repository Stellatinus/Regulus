package storage_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/CodexCircle/Regulus/internal/storage"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

func byID(t *testing.T, in storage.Inspection) map[string]storage.CheckResult {
	t.Helper()
	out := map[string]storage.CheckResult{}
	var ids []string
	for _, c := range in.Checks {
		out[c.ID] = c
		ids = append(ids, c.ID)
	}
	if strings.Join(ids, ",") != "engine,reachable,version,privileges,migrations,tls" {
		t.Fatalf("checks = %v", ids)
	}
	return out
}

func TestInspectSQLite(t *testing.T) {
	dir := t.TempDir()
	cfg := storage.Config{Type: "sqlite", DataDir: dir}

	// No file yet: it answers, it is created at the first start.
	in := storage.Inspect(context.Background(), cfg)
	c := byID(t, in)
	if !in.OK || in.Engine != "sqlite" || c["engine"].Value != "SQLite" || c["reachable"].Status != "ok" || c["migrations"].Status != "skipped" {
		t.Errorf("no file: %+v", in)
	}

	db, err := storage.OpenSQLite(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	in = storage.Inspect(context.Background(), cfg)
	c = byID(t, in)
	if !in.OK || c["version"].Status != "ok" || c["version"].Value == "" || c["privileges"].Status != "not_applicable" || c["tls"].Status != "not_applicable" {
		t.Errorf("migrated: %+v", in)
	}
	if m := c["migrations"]; m.Status != "ok" || m.Args["applied"] != m.Args["known"] || m.Args["known"] == "" {
		t.Errorf("migrations = %+v", m)
	}
}

func TestInspectSQLiteNewerSchema(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.OpenSQLite(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations (version, name) VALUES (9999, 'future')`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	in := storage.Inspect(context.Background(), storage.Config{Type: "sqlite", DataDir: dir})
	c := byID(t, in)
	if in.OK || c["reachable"].Status != "ok" || c["migrations"].Status != "failed" || c["migrations"].Code != storage.ProblemSchemaNewer || c["migrations"].Args["applied"] != "9999" {
		t.Errorf("newer schema: %+v", in)
	}
}

// What is wrong is a code and numbers; the sentence of the database, the
// address, the user and the password are not in the answer.
func TestInspectNeverLeaksTheConnection(t *testing.T) {
	cfg := storage.Config{Type: "postgres", DataDir: t.TempDir(), Host: "127.0.0.1", Port: 1, Name: "secretdb", User: "secretuser", SSLMode: "disable", Password: "hunter2"}
	in := storage.Inspect(context.Background(), cfg)
	c := byID(t, in)
	if in.OK || c["reachable"].Status != "failed" || c["reachable"].Code != storage.ProblemUnreachable {
		t.Errorf("closed port: %+v", in)
	}
	for _, id := range []string{"version", "privileges", "migrations"} {
		if c[id].Status != "skipped" {
			t.Errorf("%s after a failure to connect: %+v", id, c[id])
		}
	}
	body, _ := json.Marshal(in)
	for _, secret := range []string{"hunter2", "secretdb", "secretuser", "127.0.0.1", "refused", "postgres://"} {
		if strings.Contains(string(body), secret) {
			t.Errorf("the answer contains %q: %s", secret, body)
		}
	}

	bad := cfg
	bad.Host = ""
	in = storage.Inspect(context.Background(), bad)
	if c := byID(t, in); in.OK || c["reachable"].Code != storage.ProblemSettings {
		t.Errorf("invalid settings: %+v", in)
	}
}

func TestInspectPostgres(t *testing.T) {
	requirePostgres(t)
	cfg := storagetest.Config(t, t.TempDir())
	ctx := context.Background()

	// Not migrated yet: reachable, version fine, migrations at level 0.
	in := storage.Inspect(ctx, cfg)
	c := byID(t, in)
	if !in.OK || in.Engine != "postgres" || c["engine"].Value != "PostgreSQL" || c["version"].Status != "ok" || c["version"].Args["min"] != "14" ||
		c["privileges"].Status != "ok" || c["migrations"].Args["applied"] != "0" || c["tls"].Value != cfg.SSLMode {
		t.Errorf("empty database: %+v", in)
	}

	db, err := storage.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	in = storage.Inspect(ctx, cfg)
	c = byID(t, in)
	if m := c["migrations"]; !in.OK || m.Status != "ok" || m.Args["applied"] != m.Args["known"] {
		t.Errorf("migrated: %+v", in)
	}
	if enc, ok := c["tls"].Args["encrypted"]; ok && enc != "true" && enc != "false" {
		t.Errorf("tls = %+v", c["tls"])
	}

	// A wrong password is a code, not the server's sentence.
	wrong := cfg
	wrong.Password = "not-the-password"
	in = storage.Inspect(ctx, wrong)
	c = byID(t, in)
	if in.OK || c["reachable"].Status != "failed" || c["reachable"].Code != storage.ProblemAuth {
		t.Errorf("wrong password: %+v", in)
	}
	body, _ := json.Marshal(in)
	if strings.Contains(string(body), "not-the-password") || (cfg.Password != "" && strings.Contains(string(body), cfg.Password)) {
		t.Errorf("the password is in the answer: %s", body)
	}

	// A database that does not exist.
	missing := cfg
	missing.Name = "does_not_exist_regulus"
	if c := byID(t, storage.Inspect(ctx, missing)); c["reachable"].Code != storage.ProblemDatabase {
		t.Errorf("missing database: %+v", c["reachable"])
	}

	// A schema that does not exist is a failed privileges check (the hub could
	// not put its tables there), after the database answered.
	noSchema := cfg
	noSchema.Schema = "no_such_schema"
	c = byID(t, storage.Inspect(ctx, noSchema))
	if c["reachable"].Status != "ok" || c["privileges"].Status != "failed" || c["privileges"].Code != storage.ProblemSchemaMissing || c["migrations"].Status != "skipped" {
		t.Errorf("missing schema: %+v", c)
	}

	// A database written by a newer Regulus.
	if _, err := db.Exec(`INSERT INTO schema_migrations (version, name) VALUES (9999, 'future')`); err != nil {
		t.Fatal(err)
	}
	in = storage.Inspect(ctx, cfg)
	if c := byID(t, in); in.OK || c["migrations"].Code != storage.ProblemSchemaNewer {
		t.Errorf("newer schema: %+v", in)
	}
}
