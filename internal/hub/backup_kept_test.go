package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/backup"
	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/storage"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

func startKeptHub(t *testing.T) *Hub {
	t.Helper()
	cfg := config.Default()
	cfg.BuiltinAgent = false
	cfg.AgentListen = "127.0.0.1:0"
	h := startHubWithConfig(t, cfg, withBackupTuning(10, time.Millisecond))
	waitFor(t, "the agent listener", func() bool { return h.AgentAddr() != "" })
	return h
}

func userNamed(t *testing.T, h *Hub, name string) (auth.User, bool) {
	t.Helper()
	users, err := h.auth.Users(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range users {
		if u.Username == name {
			return u, true
		}
	}
	return auth.User{}, false
}

func freeAddr(t *testing.T) string {
	t.Helper()
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(freePort(t)))
}

// operatorAPI signs in a new operator on the hub of the admin's api a.
func operatorAPI(t *testing.T, h *Hub, a *api) *api {
	t.Helper()
	ctx := context.Background()
	admin, _ := userNamed(t, h, "admin")
	if _, err := h.auth.CreateUser(ctx, admin, "op1", "correct horse battery", auth.RoleOperator); err != nil {
		t.Fatal(err)
	}
	_, session, _, err := h.auth.Login(ctx, "1.1.1.2", "op1", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	return &api{t: t, handler: a.handler, cookie: &http.Cookie{Name: auth.CookieName, Value: session}}
}

func keptAPI(t *testing.T, h *Hub) *api {
	t.Helper()
	a := backupAPI(t, h, auth.RoleAdmin)
	a.reauth()
	return a
}

func setPassphrase(t *testing.T, a *api, enabled bool) BackupStatus {
	t.Helper()
	rec := a.do("PUT", "/api/backup/schedule", map[string]any{"enabled": enabled, "time": "03:30", "keep": 2, "passphrase": backupPassphrase})
	if rec.Code != http.StatusOK {
		a.t.Fatalf("set the schedule: %d %s", rec.Code, rec.Body)
	}
	var st BackupStatus
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	return st
}

func auditWith(t *testing.T, h *Hub, event, actor string) bool {
	t.Helper()
	entries, err := h.auth.Audit(context.Background(), 200)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Event == event && (actor == "" || e.Actor == actor) {
			return true
		}
	}
	return false
}

// The schedule needs a passphrase, stores it sealed, and is audited (#651).
func TestBackupScheduleNeedsAStoredSealedPassphrase(t *testing.T) {
	t.Parallel()
	h := startKeptHub(t)
	a := keptAPI(t, h)

	rec := a.do("GET", "/api/backup/schedule", nil)
	var st BackupStatus
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &st) != nil || st.Schedule.Enabled || st.Schedule.Time != DefaultBackupTime || st.Schedule.Keep != DefaultBackupKeep || st.PassphraseSet {
		t.Fatalf("defaults: %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("PUT", "/api/backup/schedule", map[string]any{"enabled": true, "time": "03:30", "keep": 7}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), codeBackupNoPassphrase) {
		t.Errorf("on without a passphrase: %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("PUT", "/api/backup/schedule", map[string]any{"enabled": false, "time": "25:00", "keep": 7}); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), codeBackupScheduleBad) {
		t.Errorf("a bad time: %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("PUT", "/api/backup/schedule", map[string]any{"enabled": true, "time": "03:30", "keep": 7, "passphrase": "short"}); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), codePassphraseShort) {
		t.Errorf("a short passphrase: %d %s", rec.Code, rec.Body)
	}
	st = setPassphrase(t, a, true)
	if !st.Schedule.Enabled || !st.PassphraseSet || st.Next == nil {
		t.Errorf("after: %+v", st)
	}
	stored, _, _ := h.setting(context.Background(), settingBackupPassphrase)
	if stored == "" || strings.Contains(stored, backupPassphrase) {
		t.Errorf("the passphrase is stored as %q", stored)
	}
	if !auditWith(t, h, auth.EventBackupScheduleChanged, "admin") {
		t.Error("backup_schedule_changed was not recorded")
	}
	// An operator cannot see or change it.
	op := operatorAPI(t, h, a)
	if rec := op.do("GET", "/api/backup/schedule", nil); rec.Code != http.StatusForbidden {
		t.Errorf("operator: %d", rec.Code)
	}
}

// The schedule makes the day's backup once, as system, and retention deletes
// only after a new one succeeded, with backup_deleted (#651).
func TestScheduledBackupRunsOnceADayAndPrunes(t *testing.T) {
	t.Parallel()
	h := startKeptHub(t)
	a := keptAPI(t, h)
	setPassphrase(t, a, true) // keep 2
	ctx := context.Background()

	// Two older scheduled files, as if made on earlier days.
	dir := backup.Dir(h.cfg.DataDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, d := range []int{3, 2} {
		name := backup.FileName(backup.KindScheduled, time.Now().AddDate(0, 0, -d))
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Not due yet: the time of the day has not come.
	now := time.Now()
	sched, _ := h.backupSchedule(ctx)
	due := nextBackup(sched, nil, now)
	h.scheduledBackup(ctx, due.Add(-time.Minute))
	if files, _ := backup.List(h.cfg.DataDir); len(files) != 2 {
		t.Fatalf("a backup before its time: %v", files)
	}
	h.scheduledBackup(ctx, due.Add(time.Minute))
	files, _ := backup.List(h.cfg.DataDir)
	if len(files) != 2 || files[0].Size < 100 {
		t.Fatalf("after the scheduled backup: %v", files)
	}
	if !auditWith(t, h, auth.EventBackupCreated, auth.SystemActor) || !auditWith(t, h, auth.EventBackupDeleted, auth.SystemActor) {
		t.Error("backup_created or backup_deleted by system was not recorded")
	}
	// Once a day.
	h.scheduledBackup(ctx, due.Add(2*time.Minute))
	if again, _ := backup.List(h.cfg.DataDir); len(again) != 2 || again[0].Name != files[0].Name {
		t.Errorf("a second backup the same day: %v", again)
	}
	st, _ := h.BackupStatus(ctx)
	if st.Last == nil || !st.Last.OK || st.Last.File != files[0].Name {
		t.Errorf("last = %+v", st.Last)
	}

	// A failure deletes nothing and is recorded as backup_failed by system.
	if err := h.putSetting(ctx, settingBackupPassphrase, "not sealed"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.RunBackup(ctx); err == nil {
		t.Fatal("a backup without a usable passphrase succeeded")
	}
	if after, _ := backup.List(h.cfg.DataDir); len(after) != 2 {
		t.Errorf("a failed backup changed the files: %v", after)
	}
	if !auditWith(t, h, auth.EventBackupFailed, auth.SystemActor) {
		t.Error("backup_failed by system was not recorded")
	}
}

// Before an update the hub keeps a pre-update backup (the last 3); without a
// passphrase it skips it without stopping the update (#651).
func TestPreUpdateBackup(t *testing.T) {
	t.Parallel()
	h := startKeptHub(t)
	ctx := context.Background()
	if err := h.preUpdateBackup(ctx, "1.0.0"); err != nil {
		t.Fatalf("without a passphrase: %v", err)
	}
	if files, _ := backup.List(h.cfg.DataDir); len(files) != 0 {
		t.Fatalf("a backup without a passphrase: %v", files)
	}
	a := keptAPI(t, h)
	setPassphrase(t, a, false)
	dir := backup.Dir(h.cfg.DataDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for d := range 3 {
		name := backup.FileName(backup.KindPreUpdate, time.Now().AddDate(0, 0, -d-1))
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.preUpdateBackup(ctx, "1.0.0"); err != nil {
		t.Fatal(err)
	}
	files, _ := backup.List(h.cfg.DataDir)
	if len(files) != backup.PreUpdateKeep || files[0].Kind != backup.KindPreUpdate || files[0].Size < 100 {
		t.Errorf("pre-update files: %v", files)
	}
}

// A kept backup is downloaded with step-up, and a name that is not one is 404.
func TestKeptBackupDownload(t *testing.T) {
	t.Parallel()
	h := startKeptHub(t)
	a := keptAPI(t, h)
	setPassphrase(t, a, false)
	rec := a.do("POST", "/api/backup/run", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	var f backup.StoredFile
	_ = json.Unmarshal(rec.Body.Bytes(), &f)
	rec = a.do("GET", "/api/backups/"+f.Name, nil)
	if rec.Code != http.StatusOK || int64(rec.Body.Len()) != f.Size {
		t.Fatalf("download: %d, %d bytes of %d", rec.Code, rec.Body.Len(), f.Size)
	}
	if _, err := backup.Extract(rec.Body, backupPassphrase, t.TempDir()); err != nil {
		t.Errorf("the downloaded file does not open: %v", err)
	}
	for _, bad := range []string{"secret.key", "..%2Fsecret.key", "regulus-backup-scheduled-20200101T000000Z.rgb"} {
		if rec := a.do("GET", "/api/backups/"+bad, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
}

// A restore with the wrong passphrase, or of a file that is not whole, is
// refused while the hub keeps running; an operator may not ask (#651).
func TestRestoreRefusalsLeaveTheHubRunning(t *testing.T) {
	t.Parallel()
	h := startKeptHub(t)
	a := keptAPI(t, h)
	setPassphrase(t, a, false)
	f, err := h.RunBackup(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rec := a.do("POST", "/api/backups/"+f.Name+"/restore", map[string]string{"passphrase": "not the right one"})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), codeBackupWrongPass) {
		t.Errorf("wrong passphrase: %d %s", rec.Code, rec.Body)
	}
	// Cut the file.
	p := filepath.Join(backup.Dir(h.cfg.DataDir), f.Name)
	if err := os.Truncate(p, f.Size/2); err != nil {
		t.Fatal(err)
	}
	rec = a.do("POST", "/api/backups/"+f.Name+"/restore", map[string]string{})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), codeBackupInvalid) {
		t.Errorf("cut file: %d %s", rec.Code, rec.Body)
	}
	if backup.Pending(h.cfg.DataDir) {
		t.Error("a refused restore is pending")
	}
	op := operatorAPI(t, h, a)
	if rec := op.do("POST", "/api/backups/"+f.Name+"/restore", map[string]string{}); rec.Code != http.StatusForbidden {
		t.Errorf("operator: %d", rec.Code)
	}
	select {
	case <-h.restartReq:
		t.Error("a refused restore stopped the hub")
	default:
	}
}

// The whole restore from the dashboard: the hub stops, restores in the restore
// mode inside its own process, comes back on the backup's data, records it,
// and an agent enrolled before the backup connects with its old credentials
// (#651).
func TestRestoreFromTheDashboardRestartsTheHubOnTheBackup(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.BuiltinAgent = false
	cfg.AgentListen = freeAddr(t)
	cfg.DataDir = t.TempDir()
	cfg.Updates.Check = false
	useTestDatabase(t, &cfg)
	if storagetest.Postgres() {
		t.Cleanup(func() {
			ctx := context.Background()
			live, err := storage.PostgresSchema(ctx, cfg.Storage())
			if err != nil {
				return
			}
			_ = storage.DropSchema(ctx, cfg.Storage(), live+"_restore")
			entries, _ := os.ReadDir(cfg.DataDir)
			for _, e := range entries {
				if ts, ok := strings.CutPrefix(e.Name(), "restore-old-"); ok {
					_ = storage.DropSchema(ctx, cfg.Storage(), live+"_pre_restore_"+ts)
				}
			}
		})
	}
	listen := freeAddr(t)

	hubs := make(chan *Hub, 4)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- RunWithRestore(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), fstest.MapFS{},
			func() (net.Listener, error) { return net.Listen("tcp", listen) },
			func(h *Hub) { hubs <- h },
			WithVersion("9.9.9"), WithAgentIntervals(50*time.Millisecond, 50*time.Millisecond), withBackupTuning(10, 50*time.Millisecond))
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("the hub ended with %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("the hub did not stop")
		}
	})
	h1 := <-hubs
	waitFor(t, "the agent listener", func() bool { return h1.AgentAddr() != "" })
	a := keptAPI(t, h1)
	creds := enrollNew(t, h1, "db1")
	setPassphrase(t, a, false)
	f, err := h1.RunBackup(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// After the backup: a new user.
	admin, _ := userNamed(t, h1, "admin")
	if _, err := h1.auth.CreateUser(context.Background(), admin, "zed", "correct horse battery", auth.RoleViewer); err != nil {
		t.Fatal(err)
	}

	rec := a.do("POST", "/api/backups/"+f.Name+"/restore", map[string]string{})
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), "restarting") {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	var h2 *Hub
	select {
	case h2 = <-hubs:
	case <-time.After(30 * time.Second):
		t.Fatal("the hub did not come back")
	}
	if h2 == h1 {
		t.Fatal("the same hub")
	}
	waitFor(t, "the agent listener", func() bool { return h2.AgentAddr() != "" })
	bg := context.Background()
	if _, found := userNamed(t, h2, "zed"); found {
		t.Error("a user made after the backup is still there")
	}
	if _, _, _, err := h2.auth.Login(bg, "1.1.1.1", "admin", "correct horse battery"); err != nil {
		t.Errorf("the admin cannot sign in: %v", err)
	}
	if !auditWith(t, h2, auth.EventBackupRestored, "admin") {
		t.Error("backup_restored was not recorded with the admin as actor")
	}
	r, ok := backup.ReadResult(cfg.DataDir)
	if !ok || r.Outcome != backup.OutcomeRestored || !r.Recorded || r.PreviousData == "" {
		t.Errorf("result = %+v", r)
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, r.PreviousData, "secret.key")); err != nil {
		t.Errorf("the previous data is not kept: %v", err)
	}
	runAgentVersion(t, h2, creds, "9.9.9")
	waitFor(t, "the enrolled agent", func() bool {
		for _, ag := range h2.Agents() {
			if ag.ID == creds.AgentID {
				return true
			}
		}
		return false
	})
}

func doMultipartRestore(t *testing.T, handler http.Handler, cookie *http.Cookie, filename string, data []byte, passphrase string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if passphrase != "" {
		if err := mw.WriteField("passphrase", passphrase); err != nil {
			t.Fatal(err)
		}
	}
	if filename != "" || data != nil {
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/backups/restore", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// #937: an uploaded .rgb backup goes through the same stage, verify, audit and
// restart path; invalid files, wrong passphrases, oversized bodies and missing
// permission are refused without staging.
func TestUploadRestoreRefusalsAndStage(t *testing.T) {
	t.Parallel()
	h := startKeptHub(t)
	a := keptAPI(t, h)
	setPassphrase(t, a, false)
	f, err := h.RunBackup(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(backup.Dir(h.cfg.DataDir), f.Name))
	if err != nil {
		t.Fatal(err)
	}

	// Operator without backup.restore gets 403.
	op := operatorAPI(t, h, a)
	if rec := doMultipartRestore(t, op.handler, op.cookie, "offsite.rgb", raw, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("operator: %d %s", rec.Code, rec.Body)
	}

	// Wrong passphrase is refused.
	if rec := doMultipartRestore(t, a.handler, a.cookie, "offsite.rgb", raw, "wrong-passphrase-123"); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), codeBackupWrongPass) {
		t.Fatalf("wrong passphrase: %d %s", rec.Code, rec.Body)
	}

	// Truncated file is refused without staging.
	if rec := doMultipartRestore(t, a.handler, a.cookie, "offsite.rgb", raw[:len(raw)/2], ""); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), codeBackupInvalid) {
		t.Fatalf("truncated: %d %s", rec.Code, rec.Body)
	}
	if backup.Pending(h.cfg.DataDir) {
		t.Fatal("a refused upload left a pending restore")
	}

	// Valid upload on a hub stages, audits and requests restart.
	cfg2 := config.Default()
	cfg2.DataDir = t.TempDir()
	h2, err := New(context.Background(), cfg2, quiet(), fstest.MapFS{}, withBackupTuning(1<<10, 5*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h2.Close() }()
	a2 := keptAPI(t, h2)
	rec := doMultipartRestore(t, a2.handler, a2.cookie, "offsite.rgb", raw, backupPassphrase)
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), "restarting") {
		t.Fatalf("valid upload: %d %s", rec.Code, rec.Body)
	}
	if !backup.Pending(h2.cfg.DataDir) {
		t.Fatal("valid upload did not stage a pending restore")
	}
	if !auditWith(t, h2, auth.EventBackupRestoreRequested, "admin") {
		t.Error("backup_restore_requested was not audited")
	}
	select {
	case <-h2.restartReq:
	case <-time.After(2 * time.Second):
		t.Fatal("valid upload did not request hub restart")
	}
}

func TestUploadRestoreTooLarge(t *testing.T) {
	t.Parallel()
	h := startKeptHub(t)
	bk := &backupHandlers{backup: h, auth: h.auth, log: quiet()}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "big.rgb")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(bytes.Repeat([]byte("x"), 2048)); err != nil {
		t.Fatal(err)
	}
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/backups/restore", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	bk.restoreUploadWithLimit(rec, req, 512)
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), codeBackupTooLarge) {
		t.Fatalf("oversized upload: %d %s", rec.Code, rec.Body)
	}
}
