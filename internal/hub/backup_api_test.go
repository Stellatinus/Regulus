package hub

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/backup"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

const backupPassphrase = "a long enough passphrase"

// backupAPI is the admin's view of a hub with the backup endpoint on.
func backupAPI(t *testing.T, h *Hub, role auth.Role) *api {
	t.Helper()
	a := newAPI(t, h, role)
	a.handler = NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth, Fleet: h, Updates: h.updates, Rollout: h, Plugins: h, Disks: h, Version: h.version, Certificates: h, Backup: h})
	return a
}

func (a *api) reauth() {
	a.t.Helper()
	if rec := a.do("POST", "/api/account/reauth", map[string]string{"password": "correct horse battery"}); rec.Code != http.StatusOK {
		a.t.Fatalf("reauth: %d %s", rec.Code, rec.Body)
	}
}

func auditEvents(t *testing.T, h *Hub) []string {
	t.Helper()
	entries, err := h.auth.Audit(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	var events []string
	for _, e := range entries {
		events = append(events, e.Event)
	}
	return events
}

// An admin downloads a backup from the dashboard's endpoint that `regulus
// restore` accepts, and the audit log says so (#418).
func TestBackupDownloadIsRestorable(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t, withBackupTuning(10, 0))
	admin := backupAPI(t, h, auth.RoleAdmin)
	admin.reauth()

	rec := admin.do("POST", "/api/backup", map[string]string{"passphrase": backupPassphrase})
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(got, `attachment; filename="regulus-backup-`) || !strings.HasSuffix(got, `.rgb"`) {
		t.Errorf("Content-Disposition = %q", got)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("a backup must not be cached")
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("secret")) || bytes.Contains(rec.Body.Bytes(), []byte("admin")) {
		t.Error("the file is not encrypted")
	}
	if !strings.HasPrefix(rec.Body.String(), "age-encryption.org") {
		t.Error("the file is not an age file")
	}

	events := auditEvents(t, h)
	for _, want := range []string{auth.EventBackupCreated, auth.EventBackupDownloaded} {
		found := false
		for _, e := range events {
			found = found || e == want
		}
		if !found {
			t.Errorf("no %s in the audit log: %v", want, events)
		}
	}
	// No copy stays on the hub, and the passphrase is not in the log of events.
	leftovers, _ := filepath.Glob(filepath.Join(h.cfg.DataDir, ".backup-download-*"))
	if len(leftovers) > 0 {
		t.Errorf("temporary files left: %v", leftovers)
	}
	entries, _ := h.auth.Audit(context.Background(), 100)
	for _, e := range entries {
		if strings.Contains(e.Detail+e.Target, backupPassphrase) {
			t.Fatal("the passphrase is in the audit log")
		}
	}

	if storagetest.Postgres() {
		return // the restore here is into a SQLite data directory
	}
	cfg := h.cfg
	cfg.DataDir = t.TempDir()
	if _, err := backup.Restore(context.Background(), bytes.NewReader(rec.Body.Bytes()), backup.RestoreOptions{Storage: cfg.Storage(), Passphrase: backupPassphrase}); err != nil {
		t.Fatalf("regulus restore does not accept the download: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, "pki", "ca.key")); err != nil {
		t.Errorf("the CA did not come back: %v", err)
	}
	other := h.cfg
	other.DataDir = t.TempDir()
	if _, err := backup.Restore(context.Background(), bytes.NewReader(rec.Body.Bytes()), backup.RestoreOptions{Storage: other.Storage(), Passphrase: "wrong passphrase!!"}); !errors.Is(err, backup.ErrWrongPassphrase) {
		t.Errorf("a wrong passphrase: %v", err)
	}
}

func TestBackupNeedsThePermissionAndTheProof(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	operator := backupAPI(t, h, auth.RoleOperator)
	operator.reauth()
	if rec := operator.do("POST", "/api/backup", map[string]string{"passphrase": backupPassphrase}); rec.Code != http.StatusForbidden {
		t.Errorf("an operator: %d %s", rec.Code, rec.Body)
	}
	if events := auditEvents(t, h); contains(events, auth.EventBackupCreated) {
		t.Error("a refused request made a backup")
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestBackupRefusesAShortPassphrase(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := backupAPI(t, h, auth.RoleAdmin)
	admin.reauth()
	for _, p := range []string{"", "short", strings.Repeat("x", 11), strings.Repeat("x", maxBackupPassphrase+1)} {
		rec := admin.do("POST", "/api/backup", map[string]string{"passphrase": p})
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), codePassphraseShort) {
			t.Errorf("%d characters: %d %s", len(p), rec.Code, rec.Body)
		}
	}
}

// fakeBackup lets a test hold a backup open or make it fail.
type fakeBackup struct {
	dir     string
	started chan struct{}
	release chan struct{}
	err     error
	once    sync.Once
}

func (f *fakeBackup) BackupDir() string { return f.dir }
func (f *fakeBackup) CreateBackup(ctx context.Context, _ string, w io.Writer) (backup.Manifest, error) {
	if f.started != nil {
		f.once.Do(func() { close(f.started) })
		<-f.release
	}
	if f.err != nil {
		return backup.Manifest{}, f.err
	}
	_, _ = io.WriteString(w, "encrypted")
	return backup.Manifest{Tables: []string{"users"}}, nil
}

func post(h http.Handler) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/api/backup", strings.NewReader(`{"passphrase":"`+backupPassphrase+`"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestOnlyOneBackupIsMadeAtATime(t *testing.T) {
	t.Parallel()
	fb := &fakeBackup{dir: t.TempDir(), started: make(chan struct{}), release: make(chan struct{})}
	b := &backupHandlers{backup: fb, log: quiet()}
	var wg sync.WaitGroup
	wg.Add(1)
	var first *httptest.ResponseRecorder
	go func() { defer wg.Done(); first = post(http.HandlerFunc(b.create)) }()
	<-fb.started
	second := post(http.HandlerFunc(b.create))
	if second.Code != http.StatusConflict || !strings.Contains(second.Body.String(), codeBackupBusy) || second.Header().Get("Retry-After") == "" {
		t.Errorf("second: %d %s", second.Code, second.Body)
	}
	close(fb.release)
	wg.Wait()
	if first.Code != http.StatusOK || first.Body.String() != "encrypted" {
		t.Errorf("first: %d %q", first.Code, first.Body)
	}
}

func TestAFailedBackupSaysSoWithoutTheReason(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	_ = newAPI(t, h, auth.RoleAdmin)
	secretReason := errors.New("open /var/lib/regulus/secret.key: permission denied")
	b := &backupHandlers{backup: &fakeBackup{dir: t.TempDir(), err: secretReason}, auth: h.auth, log: quiet()}
	rec := post(http.HandlerFunc(b.create))
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), codeBackupFailed) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "secret.key") {
		t.Error("the reason reached the client")
	}
	if !contains(auditEvents(t, h), auth.EventBackupFailed) {
		t.Error("backup_failed was not recorded")
	}
	if left, _ := filepath.Glob(filepath.Join(b.backup.BackupDir(), ".backup-download-*")); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
}
