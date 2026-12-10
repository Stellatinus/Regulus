package hub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/backup"
)

// The backup made from the dashboard (#418, docs/backup.md, step 3 of #253):
// POST /api/backup with a passphrase answers with the encrypted file. It needs
// backup.create and a recent proof of the password, because the file holds the
// CA key and the key that opens the two-factor secrets.

// BackupControl makes the backup. The hub implements it; a test can fake it.
type BackupControl interface {
	// CreateBackup writes an encrypted backup of the hub to w.
	CreateBackup(ctx context.Context, passphrase string, w io.Writer) (backup.Manifest, error)
	// BackupDir is a private directory to build the file in.
	BackupDir() string
}

// MinBackupPassphrase is the shortest passphrase the dashboard accepts. The file
// is the whole authority of the hub and is meant to be copied off the machine,
// so an offline guess must be expensive. (The console takes any passphrase.)
const MinBackupPassphrase = 12

// maxBackupPassphrase bounds the request; scrypt hashes the whole string.
const maxBackupPassphrase = 1024

const (
	codeBackupBusy        = "backup_busy"
	codeBackupFailed      = "backup_failed"
	codePassphraseShort   = "passphrase_short"
	codeBackupUnavailable = "backup_unavailable"
)

type backupHandlers struct {
	backup BackupControl
	auth   *auth.Service
	log    *slog.Logger
	// running is set while a backup is being made: one at a time, because a
	// backup reads the whole database and holds the memory of the encryption.
	running atomic.Bool
}

// create is POST /api/backup.
func (b *backupHandlers) create(w http.ResponseWriter, r *http.Request) {
	if b.backup == nil {
		writeJSONErrorCode(w, http.StatusNotFound, "backups are not available", codeBackupUnavailable)
		return
	}
	var req struct {
		Passphrase string `json:"passphrase"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if len([]rune(req.Passphrase)) < MinBackupPassphrase {
		writeJSONErrorCode(w, http.StatusBadRequest, "the passphrase must have at least "+strconv.Itoa(MinBackupPassphrase)+" characters", codePassphraseShort)
		return
	}
	if len(req.Passphrase) > maxBackupPassphrase {
		writeJSONErrorCode(w, http.StatusBadRequest, "the passphrase is too long", codePassphraseShort)
		return
	}
	if !b.running.CompareAndSwap(false, true) {
		w.Header().Set("Retry-After", "30")
		writeJSONErrorCode(w, http.StatusConflict, "a backup is being made: try again in a moment", codeBackupBusy)
		return
	}
	defer b.running.Store(false)

	actor := "unknown"
	if u, ok := auth.UserFrom(r.Context()); ok {
		actor = u.Username
	}
	f, err := os.CreateTemp(b.backup.BackupDir(), ".backup-download-")
	if err != nil {
		b.failed(w, r, actor, err)
		return
	}
	defer func() { _ = os.Remove(f.Name()) }() // the encrypted copy lives only for the download
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		b.failed(w, r, actor, err)
		return
	}
	// The request context ends when the browser leaves, which stops the export.
	m, err := b.backup.CreateBackup(r.Context(), req.Passphrase, f)
	if err == nil {
		err = f.Sync()
	}
	size := int64(0)
	if err == nil {
		if st, serr := f.Stat(); serr == nil {
			size = st.Size()
		} else {
			err = serr
		}
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		b.failed(w, r, actor, err)
		return
	}
	sizeText := humanSize(size)
	b.record(r, actor, auth.EventBackupCreated, fmt.Sprintf("%d tables, %s", len(m.Tables), sizeText), auth.CodeBackupCreated,
		"tables", strconv.Itoa(len(m.Tables)), "size", sizeText)

	out, err := os.Open(f.Name())
	if err != nil {
		b.failed(w, r, actor, err)
		return
	}
	defer func() { _ = out.Close() }()
	name := "regulus-backup-" + m.CreatedAt.UTC().Format("20060102T150405Z") + ".rgb"
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", `attachment; filename="`+name+`"`)
	h.Set("Content-Length", strconv.FormatInt(size, 10))
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if n, err := io.Copy(w, out); err != nil || n != size {
		b.log.Warn("the backup download did not finish", "sent", n, "size", size, "err", err)
		return
	}
	b.record(r, actor, auth.EventBackupDownloaded, sizeText, auth.CodeBackupDownloaded, "size", sizeText)
}

// failed records and answers a backup that could not be made. The reason goes to
// the log, never to the client or the audit log: it can name paths.
func (b *backupHandlers) failed(w http.ResponseWriter, r *http.Request, actor string, err error) {
	if errors.Is(err, context.Canceled) {
		b.log.Info("the backup was abandoned by the browser")
		return
	}
	if errors.Is(err, ErrBackupBusy) {
		w.Header().Set("Retry-After", "30")
		writeJSONErrorCode(w, http.StatusConflict, "a backup is being made: try again in a moment", codeBackupBusy)
		return
	}
	b.log.Error("making a backup", "err", err)
	b.record(r, actor, auth.EventBackupFailed, "", auth.CodeBackupFailed)
	writeJSONErrorCode(w, http.StatusInternalServerError, "the backup could not be made: see the hub's log", codeBackupFailed)
}

func (b *backupHandlers) record(r *http.Request, actor, event, detail, code string, kv ...string) {
	if b.auth == nil {
		return
	}
	// The remote address is on the request context, as for every audit entry.
	b.auth.RecordCode(r.Context(), actor, event, "hub", detail, code, kv...)
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return strconv.FormatInt(n, 10) + " B"
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGT"[exp])
}

// CreateBackup implements BackupControl.
// It shares the one-at-a-time lock of the kept backups and the restore (#651).
func (h *Hub) CreateBackup(ctx context.Context, passphrase string, w io.Writer) (backup.Manifest, error) {
	unlock, err := h.lockBackup(ctx, false)
	if err != nil {
		return backup.Manifest{}, err
	}
	defer unlock()
	return backup.Create(ctx, backup.CreateOptions{
		Storage: h.cfg.Storage(), HubVersion: h.version, Passphrase: passphrase, Now: time.Now(),
	}, w)
}

// BackupDir implements BackupControl: the data directory, which is private.
func (h *Hub) BackupDir() string { return h.cfg.DataDir }
