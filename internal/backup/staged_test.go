package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
)

var restoreNow = time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)

func keep(t *testing.T, cfg storage.Config, kind string, at time.Time) StoredFile {
	t.Helper()
	f, _, err := Keep(context.Background(), kind, CreateOptions{Storage: cfg, HubVersion: "0.9.0", Passphrase: pass, WorkFactor: 10, Now: at})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// Kept backups are whole files with mode 0600 in a 0700 directory, listed
// newest first, and retention deletes only the oldest of one kind (#651).
func TestKeptBackupsAreListedAndPrunedByKind(t *testing.T) {
	cfg, dir := hubDir(t)
	if err := os.MkdirAll(Dir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	// A temporary file left by a crash goes at the next backup.
	if err := os.WriteFile(filepath.Join(Dir(dir), partialName+"x"), []byte("cut"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 3, 1, 3, 30, 0, 0, time.UTC)
	for i := range 3 {
		keep(t, cfg, KindScheduled, base.Add(time.Duration(i)*24*time.Hour))
	}
	pre := keep(t, cfg, KindPreUpdate, base.Add(-time.Hour))

	st, err := os.Stat(Dir(dir))
	if err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("the directory has mode %v (%v), want 0700", st.Mode().Perm(), err)
	}
	if _, err := os.Stat(filepath.Join(Dir(dir), partialName+"x")); !os.IsNotExist(err) {
		t.Error("the temporary file of an earlier backup was not removed")
	}
	files, err := List(dir)
	if err != nil || len(files) != 4 {
		t.Fatalf("list = %v, %v", files, err)
	}
	if !sort.SliceIsSorted(files, func(i, j int) bool { return files[i].CreatedAt.After(files[j].CreatedAt) }) {
		t.Errorf("not newest first: %v", files)
	}
	for _, f := range files {
		info, err := os.Stat(filepath.Join(Dir(dir), f.Name))
		if err != nil || info.Mode().Perm() != 0o600 || info.Size() != f.Size || f.Size == 0 {
			t.Errorf("%s: %v %v", f.Name, info, err)
		}
		// Each opens with the passphrase.
		in, _ := os.Open(filepath.Join(Dir(dir), f.Name))
		if _, err := Extract(in, pass, t.TempDir()); err != nil {
			t.Errorf("%s does not open: %v", f.Name, err)
		}
		_ = in.Close()
	}

	deleted, err := Prune(dir, KindScheduled, 2)
	if err != nil || len(deleted) != 1 || deleted[0] != FileName(KindScheduled, base) {
		t.Fatalf("prune deleted %v (%v), want the oldest scheduled one", deleted, err)
	}
	if _, err := Path(dir, pre.Name); err != nil {
		t.Error("retention of the scheduled backups deleted a pre-update one")
	}
	for _, bad := range []string{"../secret.key", "regulus-backup-scheduled-x.rgb", "secret.key", FileName(KindScheduled, base)} {
		if _, err := Path(dir, bad); !errors.Is(err, ErrNoSuchBackup) {
			t.Errorf("Path(%q) = %v, want ErrNoSuchBackup", bad, err)
		}
	}
}

func users(t *testing.T, cfg storage.Config) []string {
	t.Helper()
	db, err := storage.OpenExisting(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.Query(`SELECT username FROM users ORDER BY username`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var u string
		_ = rows.Scan(&u)
		out = append(out, u)
	}
	return out
}

// changeLive makes the live data differ from the backup: gina goes, zed comes,
// and secret.key changes.
func changeLive(t *testing.T, cfg storage.Config, dir string) {
	t.Helper()
	db, err := storage.OpenExisting(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`DELETE FROM users WHERE username = 'gina'`,
		`INSERT INTO users (username, password_hash, role, created_at) VALUES ('zed', 'hash-z', 'viewer', '2026-01-03T00:00:00Z')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	_ = db.Close()
	if err := os.WriteFile(filepath.Join(dir, "secret.key"), []byte("NEWSECRETNEWSECRETNEWSECRETNEWSE"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func dropRestoreSchemas(t *testing.T, cfg storage.Config) {
	t.Helper()
	if !cfg.IsPostgres() {
		return
	}
	t.Cleanup(func() {
		ctx := context.Background()
		live, err := storage.PostgresSchema(ctx, cfg)
		if err != nil {
			return
		}
		_ = storage.DropSchema(ctx, cfg, live+"_restore")
		_ = storage.DropSchema(ctx, cfg, live+"_pre_restore_"+restoreNow.Format(timeLayout))
	})
}

func stage(t *testing.T, cfg storage.Config, file []byte) {
	t.Helper()
	if _, err := Stage(bytes.NewReader(file), StageOptions{Storage: cfg, Passphrase: pass, File: "f.rgb", RequestedBy: "admin", Now: restoreNow}); err != nil {
		t.Fatal(err)
	}
	if !Pending(cfg.DataDir) {
		t.Fatal("nothing pending after Stage")
	}
}

func secretOf(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The restore of the dashboard replaces the database and the keys with the
// backup's, keeps the data it replaced, and leaves a result (#651).
func TestAStagedRestoreReplacesTheDataAndKeepsThePrevious(t *testing.T) {
	cfg, dir := hubDir(t)
	dropRestoreSchemas(t, cfg)
	file, _ := create(t, cfg, false)
	changeLive(t, cfg, dir)
	stage(t, cfg, file)

	res, err := ApplyPending(context.Background(), cfg, restoreNow)
	if err != nil || res == nil || res.Outcome != OutcomeRestored {
		t.Fatalf("result %+v, %v", res, err)
	}
	if got := users(t, cfg); len(got) != 2 || got[0] != "admin" || got[1] != "gina" {
		t.Errorf("users after the restore = %v, want admin and gina", got)
	}
	if secretOf(t, dir) != "0123456789abcdef0123456789abcdef" {
		t.Error("secret.key is not the backup's")
	}
	if Pending(dir) {
		t.Error("the restore is still pending")
	}
	if _, err := os.Stat(filepath.Join(dir, PendingDir)); !os.IsNotExist(err) {
		t.Error("the pending directory is left")
	}
	// The previous data is kept.
	if res.PreviousData == "" {
		t.Fatal("the result does not say where the previous data is")
	}
	if b, err := os.ReadFile(filepath.Join(dir, res.PreviousData, "secret.key")); err != nil || string(b) != "NEWSECRETNEWSECRETNEWSECRETNEWSE" {
		t.Errorf("the previous secret.key is not kept: %q %v", b, err)
	}
	if cfg.IsPostgres() {
		if res.PreviousSchema == "" {
			t.Error("the result does not name the schema of the previous tables")
		} else if ok, _ := storage.SchemaExists(context.Background(), cfg, res.PreviousSchema); !ok {
			t.Error("the schema of the previous tables does not exist")
		}
	} else {
		old := cfg
		old.DataDir = filepath.Join(dir, res.PreviousData)
		if got := users(t, old); len(got) != 2 || got[1] != "zed" {
			t.Errorf("the previous database = %v, want admin and zed", got)
		}
	}
	got, ok := ReadResult(dir)
	if !ok || got.Outcome != OutcomeRestored || got.RequestedBy != "admin" || got.BackupVersion != "0.9.0" || got.Recorded {
		t.Errorf("result file = %+v", got)
	}
	if err := MarkRecorded(dir); err != nil {
		t.Fatal(err)
	}
	if got, _ := ReadResult(dir); !got.Recorded {
		t.Error("MarkRecorded did not stick")
	}
	// Nothing more to do at the next start.
	if res, err := ApplyPending(context.Background(), cfg, restoreNow); res != nil || err != nil {
		t.Errorf("a second ApplyPending did %+v, %v", res, err)
	}
}

// A wrong passphrase, or a file that is not whole, is refused while the hub
// runs, before anything is staged.
func TestStageRefusesAFileItCannotOpen(t *testing.T) {
	cfg, dir := hubDir(t)
	file, _ := create(t, cfg, false)
	if _, err := Stage(bytes.NewReader(file), StageOptions{Storage: cfg, Passphrase: "wrong one", Now: restoreNow}); !errors.Is(err, ErrWrongPassphrase) {
		t.Errorf("wrong passphrase: %v", err)
	}
	if _, err := Stage(bytes.NewReader(file[:len(file)/2]), StageOptions{Storage: cfg, Passphrase: pass, Now: restoreNow}); err == nil {
		t.Error("a cut file was staged")
	}
	if Pending(dir) {
		t.Error("a refused file left a pending restore")
	}
	if _, err := os.Stat(filepath.Join(dir, PendingDir)); !os.IsNotExist(err) {
		t.Error("a refused file left the pending directory")
	}
	// Two at once are refused.
	stage(t, cfg, file)
	if _, err := Stage(bytes.NewReader(file), StageOptions{Storage: cfg, Passphrase: pass}); !errors.Is(err, ErrRestoreBusy) {
		t.Errorf("a second stage: %v", err)
	}
	if err := CancelPending(dir); err != nil || Pending(dir) {
		t.Errorf("cancel: %v", err)
	}
}

// An import that fails leaves the live data as it was (#651).
func TestAFailedImportLeavesTheLiveData(t *testing.T) {
	cfg, dir := hubDir(t)
	dropRestoreSchemas(t, cfg)
	file, _ := create(t, cfg, false)
	changeLive(t, cfg, dir)
	stage(t, cfg, file)
	// A row the schema refuses (the staged parts were checked; this one is
	// changed after, as a migration that fails would).
	usersFile := filepath.Join(dir, PendingDir, stagedParts, "db", "users.jsonl")
	if err := os.WriteFile(usersFile, []byte(`{"table":"users","columns":["no_such_column"]}`+"\n[1]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := ApplyPending(context.Background(), cfg, restoreNow)
	if err == nil || res == nil || res.Outcome != OutcomeFailed || res.Reason != ReasonImport {
		t.Fatalf("result %+v, %v", res, err)
	}
	assertLiveUnchanged(t, cfg, dir)
}

func assertLiveUnchanged(t *testing.T, cfg storage.Config, dir string) {
	t.Helper()
	if got := users(t, cfg); len(got) != 2 || got[1] != "zed" {
		t.Errorf("live users = %v, want admin and zed", got)
	}
	if secretOf(t, dir) != "NEWSECRETNEWSECRETNEWSECRETNEWSE" {
		t.Error("the live secret.key changed")
	}
	if Pending(dir) {
		t.Error("the failed restore is still pending: it would run again")
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if len(e.Name()) > len(restoreOld) && e.Name()[:len(restoreOld)] == restoreOld {
			t.Errorf("%s is left after a restore that changed nothing", e.Name())
		}
	}
	if cfg.IsPostgres() {
		live, _ := storage.PostgresSchema(context.Background(), cfg)
		if ok, _ := storage.SchemaExists(context.Background(), cfg, live+"_restore"); ok {
			t.Error("the staging schema is left")
		}
	}
	if r, ok := ReadResult(dir); !ok || r.Outcome != OutcomeFailed {
		t.Errorf("result = %+v", r)
	}
}

// A swap that fails half way puts the live data back (#651).
func TestAFailedSwapPutsTheLiveDataBack(t *testing.T) {
	cfg, dir := hubDir(t)
	dropRestoreSchemas(t, cfg)
	file, _ := create(t, cfg, false)
	changeLive(t, cfg, dir)
	stage(t, cfg, file)
	// The directory the previous data goes to cannot be made: a file has its name.
	if err := os.WriteFile(filepath.Join(dir, restoreOld+restoreNow.Format(timeLayout)), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := ApplyPending(context.Background(), cfg, restoreNow)
	if err == nil || res == nil || res.Outcome != OutcomeFailed || res.Reason != ReasonSwap {
		t.Fatalf("result %+v, %v", res, err)
	}
	_ = os.Remove(filepath.Join(dir, restoreOld+restoreNow.Format(timeLayout)))
	assertLiveUnchanged(t, cfg, dir)
}

// A process that ended in the middle of the swap is settled at the next
// start: what was moved goes back, and the restore is not tried again (#651).
func TestAnInterruptedRestoreIsUndoneAtTheNextStart(t *testing.T) {
	cfg, dir := hubDir(t)
	dropRestoreSchemas(t, cfg)
	file, _ := create(t, cfg, false)
	changeLive(t, cfg, dir)
	stage(t, cfg, file)

	// What a process that died after moving secret.key aside and the staged
	// one in, before pki/, would leave.
	pd := filepath.Join(dir, PendingDir)
	a := applier{cfg: cfg, dir: pd, now: restoreNow}
	raw, _ := os.ReadFile(filepath.Join(pd, requestFile))
	if err := json.Unmarshal(raw, &a.req); err != nil {
		t.Fatal(err)
	}
	a.req.State = stateApplied
	a.req.MovedTo = restoreOld + restoreNow.Format(timeLayout)
	a.req.Moved = existing(cfg)
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, a.req.MovedTo), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "secret.key"), filepath.Join(dir, a.req.MovedTo, "secret.key")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secret.key"), []byte("STAGEDSTAGEDSTAGEDSTAGEDSTAGEDST"), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := ApplyPending(context.Background(), cfg, restoreNow.Add(time.Minute))
	if err == nil || res == nil || res.Outcome != OutcomeFailed || res.Reason != ReasonInterrupted {
		t.Fatalf("result %+v, %v", res, err)
	}
	assertLiveUnchanged(t, cfg, dir)
	if _, err := os.Stat(filepath.Join(dir, "pki", "ca.key")); err != nil {
		t.Error("pki/, which was never moved, is gone")
	}
}
