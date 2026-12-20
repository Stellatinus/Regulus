package hub

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/backup"
)

// The routes of the hub's own backups (#651, docs/backup.md): the schedule,
// "make one now", the download of a kept file and the restore from the
// dashboard. The hub implements KeptBackups; the routes answer 404
// backup_unavailable when the backup control does not.

// KeptBackups is the part of the backup control that keeps backups on the hub.
type KeptBackups interface {
	BackupStatus(ctx context.Context) (BackupStatus, error)
	SetBackupSchedule(ctx context.Context, by string, s BackupSchedule, passphrase *string) (BackupStatus, error)
	RunBackup(ctx context.Context) (backup.StoredFile, error)
	OpenKeptBackup(name string) (*os.File, error)
	RequestRestore(ctx context.Context, by, name, passphrase string) (backup.Manifest, error)
	RequestRestoreUpload(ctx context.Context, by, name, passphrase string, in io.Reader) (backup.Manifest, error)
}

const maxBackupUploadBytes = 512 << 20

const (
	codeBackupNotFound      = "backup_not_found"
	codeBackupNoPassphrase  = "backup_no_passphrase"
	codeBackupScheduleBad   = "backup_schedule_invalid"
	codeBackupWrongPass     = "backup_wrong_passphrase"
	codeBackupSchemaNewer   = "backup_schema_newer"
	codeBackupInvalid       = "backup_invalid"
	codeBackupTooLarge      = "backup_too_large"
	codeRestorePending      = "restore_pending"
	codeRestoreNotNow       = "restore_not_now"
	codeRestoreNotActiveHub = "restore_standby"
)

func backupKeptCodes() []string {
	return []string{codeBackupNotFound, codeBackupNoPassphrase, codeBackupScheduleBad, codeBackupWrongPass, codeBackupSchemaNewer,
		codeBackupInvalid, codeBackupTooLarge, codeRestorePending, codeRestoreNotNow, codeRestoreNotActiveHub}
}

func (b *backupHandlers) keptOr404(w http.ResponseWriter) (KeptBackups, bool) {
	k, ok := b.backup.(KeptBackups)
	if !ok || b.backup == nil {
		writeJSONErrorCode(w, http.StatusNotFound, "backups are not available", codeBackupUnavailable)
		return nil, false
	}
	return k, true
}

// keptError answers an error of the kept backups.
func (b *backupHandlers) keptError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrBackupBusy):
		w.Header().Set("Retry-After", "30")
		writeJSONErrorCode(w, http.StatusConflict, err.Error(), codeBackupBusy)
	case errors.Is(err, backup.ErrNoSuchBackup):
		writeJSONErrorCode(w, http.StatusNotFound, err.Error(), codeBackupNotFound)
	case errors.Is(err, errNoPassphrase):
		writeJSONErrorCode(w, http.StatusConflict, err.Error(), codeBackupNoPassphrase)
	case errors.Is(err, errBadSchedule):
		writeJSONErrorCode(w, http.StatusBadRequest, err.Error(), codeBackupScheduleBad)
	case errors.Is(err, backup.ErrWrongPassphrase):
		writeJSONErrorCode(w, http.StatusBadRequest, "the passphrase does not open this backup", codeBackupWrongPass)
	case errors.Is(err, backup.ErrFormatNewer), isSchemaNewer(err):
		writeJSONErrorCode(w, http.StatusBadRequest, "the backup was made by a newer version of Regulus", codeBackupSchemaNewer)
	case errors.Is(err, errBackupInvalid):
		writeJSONErrorCode(w, http.StatusBadRequest, err.Error(), codeBackupInvalid)
	case errors.Is(err, backup.ErrRestoreBusy):
		writeJSONErrorCode(w, http.StatusConflict, err.Error(), codeRestorePending)
	case errors.Is(err, errRestoreUpdating):
		writeJSONErrorCode(w, http.StatusConflict, err.Error(), codeRestoreNotNow)
	case errors.Is(err, errRestoreStandby):
		writeJSONErrorCode(w, http.StatusConflict, err.Error(), codeRestoreNotActiveHub)
	default:
		b.log.Error("kept backups", "err", err)
		writeJSONErrorCode(w, http.StatusInternalServerError, "the backup could not be made: see the hub's log", codeBackupFailed)
	}
}

func isSchemaNewer(err error) bool {
	return isRestoreInputError(err) && !errors.Is(err, backup.ErrWrongPassphrase)
}

// schedule is GET /api/backup/schedule.
func (b *backupHandlers) schedule(w http.ResponseWriter, r *http.Request) {
	k, ok := b.keptOr404(w)
	if !ok {
		return
	}
	st, err := k.BackupStatus(r.Context())
	if err != nil {
		b.keptError(w, err)
		return
	}
	writeJSONBody(w, http.StatusOK, st)
}

// setSchedule is PUT /api/backup/schedule.
func (b *backupHandlers) setSchedule(w http.ResponseWriter, r *http.Request) {
	k, ok := b.keptOr404(w)
	if !ok {
		return
	}
	var req struct {
		Enabled    bool    `json:"enabled"`
		Time       string  `json:"time"`
		Keep       int     `json:"keep"`
		Passphrase *string `json:"passphrase"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if p := req.Passphrase; p != nil && *p != "" {
		if len([]rune(*p)) < MinBackupPassphrase {
			writeJSONErrorCode(w, http.StatusBadRequest, "the passphrase must have at least "+strconv.Itoa(MinBackupPassphrase)+" characters", codePassphraseShort)
			return
		}
		if len(*p) > maxBackupPassphrase {
			writeJSONErrorCode(w, http.StatusBadRequest, "the passphrase is too long", codePassphraseShort)
			return
		}
	}
	st, err := k.SetBackupSchedule(r.Context(), storeActor(r), BackupSchedule{Enabled: req.Enabled, Time: req.Time, Keep: req.Keep}, req.Passphrase)
	if err != nil {
		b.keptError(w, err)
		return
	}
	writeJSONBody(w, http.StatusOK, st)
}

// run is POST /api/backup/run: a scheduled backup now.
func (b *backupHandlers) run(w http.ResponseWriter, r *http.Request) {
	k, ok := b.keptOr404(w)
	if !ok {
		return
	}
	f, err := k.RunBackup(r.Context())
	if err != nil {
		b.keptError(w, err)
		return
	}
	writeJSONBody(w, http.StatusOK, f)
}

// download is GET /api/backups/{name}.
func (b *backupHandlers) download(w http.ResponseWriter, r *http.Request) {
	k, ok := b.keptOr404(w)
	if !ok {
		return
	}
	name := r.PathValue("name")
	f, err := k.OpenKeptBackup(name)
	if err != nil {
		b.keptError(w, err)
		return
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		b.keptError(w, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", `attachment; filename="`+name+`"`)
	h.Set("Content-Length", strconv.FormatInt(st.Size(), 10))
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if n, err := io.Copy(w, f); err != nil || n != st.Size() {
		b.log.Warn("the download of a kept backup did not finish", "file", name, "sent", n, "err", err)
		return
	}
	actor := storeActor(r)
	size := humanSize(st.Size())
	b.record(r, actor, auth.EventBackupDownloaded, size, auth.CodeBackupDownloaded, "size", size)
}

// restore is POST /api/backups/{name}/restore.
func (b *backupHandlers) restore(w http.ResponseWriter, r *http.Request) {
	k, ok := b.keptOr404(w)
	if !ok {
		return
	}
	var req struct {
		Passphrase string `json:"passphrase"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if len(req.Passphrase) > maxBackupPassphrase {
		writeJSONErrorCode(w, http.StatusBadRequest, "the passphrase is too long", codePassphraseShort)
		return
	}
	m, err := k.RequestRestore(r.Context(), storeActor(r), r.PathValue("name"), req.Passphrase)
	if err != nil {
		if !isRestoreInputError(err) {
			b.log.Warn("a restore was refused", "err", err)
		}
		b.keptError(w, err)
		return
	}
	writeJSONBody(w, http.StatusAccepted, map[string]any{
		"state": "restarting", "backup_created_at": m.CreatedAt, "backup_version": m.HubVersion,
	})
}

// restoreUpload is POST /api/backups/restore: a restore from an uploaded .rgb
// file (#937), size-capped and streamed to a temporary file so the hub does not
// hold the whole archive in memory.
func (b *backupHandlers) restoreUpload(w http.ResponseWriter, r *http.Request) {
	b.restoreUploadWithLimit(w, r, maxBackupUploadBytes)
}

func (b *backupHandlers) restoreUploadWithLimit(w http.ResponseWriter, r *http.Request, limit int64) {
	k, ok := b.keptOr404(w)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	mr, err := r.MultipartReader()
	if err != nil {
		writeJSONErrorCode(w, http.StatusBadRequest, "the upload must be multipart/form-data", codeBackupInvalid)
		return
	}
	var passphrase string
	var tmp *os.File
	var filename string
	var fileSize int64
	defer func() {
		if tmp != nil {
			name := tmp.Name()
			_ = tmp.Close()
			_ = os.Remove(name)
		}
	}()
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeJSONErrorCode(w, http.StatusRequestEntityTooLarge, "the uploaded backup file is too large", codeBackupTooLarge)
				return
			}
			writeJSONErrorCode(w, http.StatusBadRequest, "the uploaded request could not be read", codeBackupInvalid)
			return
		}
		switch part.FormName() {
		case "passphrase":
			raw, err := io.ReadAll(io.LimitReader(part, int64(maxBackupPassphrase)+1))
			_ = part.Close()
			if err != nil {
				var maxErr *http.MaxBytesError
				if errors.As(err, &maxErr) {
					writeJSONErrorCode(w, http.StatusRequestEntityTooLarge, "the uploaded backup file is too large", codeBackupTooLarge)
					return
				}
				writeJSONErrorCode(w, http.StatusBadRequest, "the uploaded request could not be read", codeBackupInvalid)
				return
			}
			if len(raw) > maxBackupPassphrase {
				writeJSONErrorCode(w, http.StatusBadRequest, "the passphrase is too long", codePassphraseShort)
				return
			}
			passphrase = string(raw)
		case "file":
			if tmp != nil {
				_ = part.Close()
				writeJSONErrorCode(w, http.StatusBadRequest, "send one backup file only", codeBackupInvalid)
				return
			}
			filename = part.FileName()
			f, err := os.CreateTemp("", "regulus-restore-upload-*.rgb")
			if err != nil {
				_ = part.Close()
				b.log.Error("creating temp file for backup upload", "err", err)
				writeJSONErrorCode(w, http.StatusInternalServerError, "the backup could not be made: see the hub's log", codeBackupFailed)
				return
			}
			tmp = f
			n, err := io.Copy(tmp, part)
			_ = part.Close()
			if err != nil {
				var maxErr *http.MaxBytesError
				if errors.As(err, &maxErr) {
					writeJSONErrorCode(w, http.StatusRequestEntityTooLarge, "the uploaded backup file is too large", codeBackupTooLarge)
					return
				}
				writeJSONErrorCode(w, http.StatusBadRequest, "the uploaded backup could not be read", codeBackupInvalid)
				return
			}
			fileSize = n
		default:
			_ = part.Close()
		}
	}
	if tmp == nil || fileSize == 0 {
		writeJSONErrorCode(w, http.StatusBadRequest, "choose a .rgb backup file to restore", codeBackupInvalid)
		return
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		b.log.Error("rewinding uploaded backup", "err", err)
		writeJSONErrorCode(w, http.StatusInternalServerError, "the backup could not be made: see the hub's log", codeBackupFailed)
		return
	}
	m, err := k.RequestRestoreUpload(r.Context(), storeActor(r), filename, passphrase, tmp)
	if err != nil {
		if !isRestoreInputError(err) {
			b.log.Warn("an uploaded restore was refused", "err", err)
		}
		b.keptError(w, err)
		return
	}
	writeJSONBody(w, http.StatusAccepted, map[string]any{
		"state": "restarting", "backup_created_at": m.CreatedAt, "backup_version": m.HubVersion,
	})
}
