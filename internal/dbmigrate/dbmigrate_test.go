package dbmigrate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CodexCircle/Regulus/internal/storage"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

func sqliteSource(t *testing.T) storage.Config {
	t.Helper()
	cfg := storage.Config{Type: storage.TypeSQLite, DataDir: t.TempDir()}
	db, err := storage.Open(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (username, password_hash, role, created_at) VALUES ('admin', 'h', 'admin', '2026-01-01T00:00:00Z')`,
		`INSERT INTO sessions (token_hash, user_id, created_at, expires_at) VALUES ('tok', 1, '2026-01-01T00:00:00Z', '2099-01-01T00:00:00Z')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	_ = db.Close()
	return cfg
}

func byID(checks []Check) map[string]Check {
	m := map[string]Check{}
	for _, c := range checks {
		m[c.ID] = c
	}
	return m
}

func TestPrecheckRefusesTheSameBackend(t *testing.T) {
	src := sqliteSource(t)
	checks := Precheck(context.Background(), Plan{Source: src, Target: src}, Env{})
	if c := Failed(checks); c == nil || c.ID != CheckBackends {
		t.Fatalf("checks = %+v", checks)
	}
}

func TestPrecheckReportsEveryProblem(t *testing.T) {
	src := sqliteSource(t)
	// A PostgreSQL that is not there, no disk space, an update running.
	tgt := Target{Type: storage.TypePostgres, Host: "127.0.0.1", Port: 1, Password: "hunter2", SSLMode: "disable"}.Config(src.DataDir)
	checks := Precheck(context.Background(), Plan{Source: src, Target: tgt}, Env{
		Busy:      func(context.Context) string { return "an update of the hub is running" },
		FreeSpace: func(string) (int64, error) { return 10, nil },
	})
	m := byID(checks)
	for id, want := range map[string]string{
		CheckBackends: StateOK, CheckSourceSchema: StateOK, CheckTarget: StateFail, CheckTargetEmpty: StateSkipped,
		CheckDiskSpace: StateFail, CheckBusy: StateFail, CheckRedundancy: StateOK,
	} {
		if m[id].State != want {
			t.Errorf("%s = %+v, want %s", id, m[id], want)
		}
	}
	for _, c := range checks {
		if strings.Contains(c.Detail, "hunter2") {
			t.Errorf("the password is in %s", c.ID)
		}
	}
	if _, err := Run(context.Background(), Plan{Source: src, Target: tgt}, Env{}, nil); !errors.Is(err, ErrChecksFailed) {
		t.Errorf("Run = %v, want ErrChecksFailed", err)
	}
}

func TestWriteEnvKeepsOtherLinesAndQuotesThePassword(t *testing.T) {
	dir := t.TempDir()
	env := filepath.Join(dir, "regulus.env")
	if err := os.WriteFile(env, []byte("REGULUS_LISTEN=127.0.0.1:8080\nREGULUS_DATABASE_SCHEMA=old\n# comment\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	tgt := Target{Type: storage.TypePostgres, Host: "db", Password: `a"b\c$d`}
	if err := WriteEnv(env, tgt, dir); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(env)
	got := string(b)
	for _, want := range []string{
		"REGULUS_LISTEN=127.0.0.1:8080\n", "# comment\n", "REGULUS_DATABASE_TYPE=postgres\n", "REGULUS_DATABASE_HOST=db\n",
		"REGULUS_DATABASE_PORT=5432\n", "REGULUS_DATABASE_SSLMODE=verify-full\n", `REGULUS_DATABASE_PASSWORD="a\"b\\c$d"` + "\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "SCHEMA") {
		t.Errorf("an empty setting was kept:\n%s", got)
	}
	if info, _ := os.Stat(env); info.Mode().Perm() != 0o640 {
		t.Errorf("mode = %v", info.Mode())
	}
	// To SQLite only the type changes: the way back keeps the rest.
	if err := WriteEnv(env, Target{Type: storage.TypeSQLite}, dir); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(env)
	if !strings.Contains(string(b), "REGULUS_DATABASE_TYPE=sqlite\n") || !strings.Contains(string(b), "REGULUS_DATABASE_HOST=db\n") {
		t.Errorf("after the switch to SQLite:\n%s", b)
	}
	if strings.Count(string(b), "REGULUS_DATABASE_TYPE=") != 1 {
		t.Errorf("the type is written twice:\n%s", b)
	}
}

func TestPendingRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadPending(dir); !errors.Is(err, ErrNoPending) {
		t.Fatalf("err = %v", err)
	}
	p := Pending{Target: Target{Type: storage.TypePostgres, Host: "db", Password: "pw"}, Schema: 25}
	if err := WritePending(dir, p); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, PendingFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("pending file: %v, %v", info, err)
	}
	got, err := ReadPending(dir)
	if err != nil || got.Target.Password != "pw" || got.Schema != 25 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if err := RemovePending(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyPending(context.Background(), dir, filepath.Join(dir, "env")); !errors.Is(err, ErrNoPending) {
		t.Errorf("ApplyPending without a prepared switch: %v", err)
	}
}

// The whole path on a real PostgreSQL: checks, copy, verification, the
// prepared switch, the switch, and the way back.
func TestRunAndSwitchBothWays(t *testing.T) {
	if !storagetest.Postgres() {
		t.Skip("set " + storagetest.EnvURL + " to run")
	}
	ctx := context.Background()
	src := sqliteSource(t)
	pg := storagetest.Config(t, src.DataDir)
	res, err := Run(ctx, Plan{Source: src, Target: pg}, Env{}, nil)
	if err != nil {
		t.Fatalf("%v (checks %+v)", err, res.Checks)
	}
	if res.Report.Rows() != 2 {
		t.Errorf("rows = %d", res.Report.Rows())
	}
	// A second run finds the target full.
	if _, err := Run(ctx, Plan{Source: src, Target: pg}, Env{}, nil); !errors.Is(err, ErrChecksFailed) {
		t.Errorf("second run: %v", err)
	}
	env := filepath.Join(t.TempDir(), "regulus.env")
	// As the hub and `regulus db migrate` prepare it: with the source of the run.
	if err := WritePending(src.DataDir, Pending{Target: TargetOf(pg), Source: res.Source, Schema: res.Report.Schema, Tables: res.Report.Tables}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyPending(ctx, src.DataDir, env); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(env)
	if !strings.Contains(string(b), "REGULUS_DATABASE_TYPE=postgres") || !strings.Contains(string(b), "REGULUS_DATABASE_PASSWORD=") {
		t.Errorf("env after the switch:\n%s", b)
	}
	if _, err := os.Stat(filepath.Join(src.DataDir, PendingFile)); !errors.Is(err, os.ErrNotExist) {
		t.Error("the prepared switch is still there")
	}
	if rec, ok := ReadMoveRecord(src.DataDir); !ok || rec.From != src.Describe() || rec.To != pg.Describe() || rec.Action != "switch" {
		t.Errorf("move record after the switch = %+v (%v)", rec, ok)
	}
	// The way back: the untouched SQLite file.
	if _, err := UseBackend(ctx, env, pg.Describe(), Target{Type: storage.TypeSQLite}, src.DataDir); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(env)
	if !strings.Contains(string(b), "REGULUS_DATABASE_TYPE=sqlite") {
		t.Errorf("env after the way back:\n%s", b)
	}
	if rec, ok := ReadMoveRecord(src.DataDir); !ok || rec.From != pg.Describe() || !strings.Contains(rec.To, "SQLite") {
		t.Errorf("move record after the way back = %+v (%v)", rec, ok)
	}
	if err := RemoveMoveRecord(src.DataDir); err != nil {
		t.Fatal(err)
	}
	if _, ok := ReadMoveRecord(src.DataDir); ok {
		t.Error("move record still there after removal")
	}

	// A prepared switch whose target changed afterwards is refused.
	if err := WritePending(src.DataDir, Pending{Target: TargetOf(pg), Schema: res.Report.Schema, Tables: res.Report.Tables}); err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(ctx, pg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM sessions`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if _, err := ApplyPending(ctx, src.DataDir, env); err == nil || !strings.Contains(err.Error(), "no longer holds") {
		t.Errorf("ApplyPending on a changed target: %v", err)
	}

	// PostgreSQL to SQLite, the data directory's file moved aside.
	res2, err := Run(ctx, Plan{Source: pg, Target: storage.Config{Type: storage.TypeSQLite, DataDir: src.DataDir}, MoveAside: true}, Env{}, nil)
	if err != nil {
		t.Fatalf("%v (checks %+v)", err, res2.Checks)
	}
	if res2.Report.MovedAside == "" {
		t.Error("the old file was not moved aside")
	}
}
