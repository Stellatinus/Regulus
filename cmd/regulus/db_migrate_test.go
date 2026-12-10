package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/CodexCircle/Regulus/internal/dbmigrate"
	"github.com/CodexCircle/Regulus/internal/hub"
	"github.com/CodexCircle/Regulus/internal/storage"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

func noPassword(*os.File, string, io.Writer) (string, error) {
	return "", errors.New("no terminal in tests")
}

func sqliteHubDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	db, err := storage.OpenSQLite(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users (username, password_hash, role, created_at) VALUES ('admin', 'h', 'admin', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	return dir
}

func TestDBMigrateUsage(t *testing.T) {
	var o, e bytes.Buffer
	env := map[string]string{"REGULUS_DATA_DIR": t.TempDir()}
	if code := dbMigrate([]string{"--to", "mysql"}, func(k string) string { return env[k] }, nil, &o, &e, noPassword); code != 2 {
		t.Errorf("bad --to: %d", code)
	}
	if code := dbMigrate([]string{"--to", "postgres"}, func(k string) string { return env[k] }, nil, &o, &e, noPassword); code != 2 || !strings.Contains(e.String(), "--db-host") {
		t.Errorf("no host: %d %s", code, e.String())
	}
}

// The command refuses to run beside a hub, and checks the target before it
// copies anything.
func TestDBMigrateNeedsTheHubStopped(t *testing.T) {
	dir := sqliteHubDir(t)
	env := map[string]string{"REGULUS_DATA_DIR": dir}
	release, err := hub.LockDataDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var o, e bytes.Buffer
	code := dbMigrate([]string{"--to", "sqlite", "--env-file", filepath.Join(dir, "none.env")}, func(k string) string { return env[k] }, nil, &o, &e, noPassword)
	release()
	if code != 1 || !strings.Contains(e.String(), "stop the hub first") {
		t.Errorf("beside a hub: %d %s", code, e.String())
	}
	// Same backend: the check fails, nothing happens.
	o.Reset()
	code = dbMigrate([]string{"--to", "sqlite", "--check", "--json", "--env-file", filepath.Join(dir, "none.env")}, func(k string) string { return env[k] }, nil, &o, &e, noPassword)
	var out migrateOutput
	if err := json.Unmarshal(o.Bytes(), &out); err != nil {
		t.Fatalf("%v: %s", err, o.String())
	}
	if code != 1 || dbmigrate.Failed(out.Checks) == nil || dbmigrate.Failed(out.Checks).ID != dbmigrate.CheckBackends {
		t.Errorf("same backend: %d %+v", code, out.Checks)
	}
}

// SQLite to PostgreSQL with --switch, then the way back with db switch.
func TestDBMigrateToPostgresAndBack(t *testing.T) {
	if !storagetest.Postgres() {
		t.Skip("set " + storagetest.EnvURL + " to run")
	}
	dir := sqliteHubDir(t)
	pg := storagetest.Config(t, t.TempDir())
	pass := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(pass, []byte(pg.Password+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	envFile := filepath.Join(t.TempDir(), "regulus.env")
	env := map[string]string{"REGULUS_DATA_DIR": dir}
	get := func(k string) string { return env[k] }
	var o, e bytes.Buffer
	code := dbMigrate([]string{"--to", "postgres", "--db-host", pg.Host, "--db-port", strconv.Itoa(pg.Port), "--db-name", pg.Name, "--db-user", pg.User,
		"--db-sslmode", pg.SSLMode, "--db-schema", pg.Schema, "--password-file", pass, "--switch", "--env-file", envFile}, get, nil, &o, &e, noPassword)
	if code != 0 {
		t.Fatalf("migrate: %d\n%s%s", code, o.String(), e.String())
	}
	if !strings.Contains(o.String(), "Copied and verified 1 rows") || !strings.Contains(o.String(), "secret.key") {
		t.Errorf("report:\n%s", o.String())
	}
	if strings.Contains(o.String()+e.String(), pg.Password) && pg.Password != "" {
		t.Error("the password was printed")
	}
	b, _ := os.ReadFile(envFile)
	if !strings.Contains(string(b), "REGULUS_DATABASE_TYPE=postgres") {
		t.Fatalf("env file:\n%s", b)
	}
	if !storage.HasSQLite(dir) {
		t.Error("the source file is gone")
	}

	// The way back reads the settings from the environment file.
	envVals := readEnvFile(envFile)
	for k, v := range envVals {
		env[k] = v
	}
	o.Reset()
	e.Reset()
	if code := dbSwitch([]string{"--to", "sqlite", "--no-restart", "--env-file", envFile}, get, &o, &e, nil); code != 0 {
		t.Fatalf("switch back: %d %s", code, e.String())
	}
	b, _ = os.ReadFile(envFile)
	if !strings.Contains(string(b), "REGULUS_DATABASE_TYPE=sqlite") || !strings.Contains(o.String(), "systemctl restart regulus") {
		t.Errorf("after the way back:\n%s\n%s", b, o.String())
	}
}
