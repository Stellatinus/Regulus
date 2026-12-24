package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/backup"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// The hub's own backups (#651, docs/backup.md "Scheduled and pre-update
// backups" and "Restore from the dashboard: design"): the schedule and its
// stored passphrase, the timer that runs it, the pre-update backup the update
// manager asks for, and the first half of the restore from the dashboard (the
// check and the staging, while the hub runs). The second half, the restore
// mode, is RestoreMode (restore_mode.go).

// The settings of the schedule, in the settings table.
const (
	settingBackupSchedule   = "backup.schedule"
	settingBackupPassphrase = "backup.passphrase" // sealed with secret.key
	settingBackupLast       = "backup.last"       // the last scheduled backup, JSON
	// backupPassphrasePurpose separates the key of the stored passphrase from
	// every other use of secret.key.
	backupPassphrasePurpose = "regulus backup passphrase v1"
)

// Defaults and bounds of the schedule.
const (
	DefaultBackupTime = "03:30"
	DefaultBackupKeep = 7
	MaxBackupKeep     = 90
)

// ErrBackupBusy: another backup or a restore is being made.
var ErrBackupBusy = errors.New("a backup is being made: try again in a moment")

// errNoPassphrase: the hub's own backups need a stored passphrase.
var errNoPassphrase = errors.New("set the passphrase of the hub's backups first")

// BackupSchedule is the schedule of the hub's backups.
type BackupSchedule struct {
	Enabled bool   `json:"enabled"`
	Time    string `json:"time"` // "15:04", the hub's local time
	Keep    int    `json:"keep"`
}

// BackupLast is the result of the last scheduled backup.
type BackupLast struct {
	At   time.Time `json:"at"`
	OK   bool      `json:"ok"`
	File string    `json:"file,omitempty"`
	Size int64     `json:"size,omitempty"`
}

// BackupStatus is what Settings → Backup shows.
type BackupStatus struct {
	Schedule       BackupSchedule        `json:"schedule"`
	PassphraseSet  bool                  `json:"passphrase_set"`
	Postgres       bool                  `json:"postgres"`
	UpdatesEnabled bool                  `json:"updates_enabled"`
	Last           *BackupLast           `json:"last,omitempty"`
	Next           *time.Time            `json:"next,omitempty"`
	Files          []backup.StoredFile   `json:"files"`
	Restore        *backup.RestoreResult `json:"restore,omitempty"`
	// RestorePending is set between the request of a restore and the restart.
	RestorePending bool `json:"restore_pending"`
}

func defaultSchedule() BackupSchedule {
	return BackupSchedule{Time: DefaultBackupTime, Keep: DefaultBackupKeep}
}

// validate checks a schedule from the dashboard.
func (s BackupSchedule) validate() error {
	if _, err := time.Parse("15:04", s.Time); err != nil {
		return fmt.Errorf("the time must be HH:MM: %w", errBadSchedule)
	}
	if s.Keep < 1 || s.Keep > MaxBackupKeep {
		return fmt.Errorf("keep from 1 to %d backups: %w", MaxBackupKeep, errBadSchedule)
	}
	return nil
}

var errBadSchedule = errors.New("invalid backup schedule")

func (h *Hub) setting(ctx context.Context, key string) (string, bool, error) {
	var v string
	err := h.store.Read.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return v, err == nil, err
}

func (h *Hub) putSetting(ctx context.Context, key, value string) error {
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{}, "settings", map[string]any{"key": key}); err != nil {
		return err
	}
	return tx.Commit()
}

func (h *Hub) backupSchedule(ctx context.Context) (BackupSchedule, error) {
	s := defaultSchedule()
	v, ok, err := h.setting(ctx, settingBackupSchedule)
	if err != nil || !ok {
		return s, err
	}
	if err := json.Unmarshal([]byte(v), &s); err != nil {
		return defaultSchedule(), nil
	}
	return s, nil
}

func (h *Hub) backupBox() (*auth.SecretBox, error) {
	secret, err := auth.LoadOrCreateSecret(h.cfg.DataDir)
	if err != nil {
		return nil, err
	}
	return auth.NewSecretBox(secret, backupPassphrasePurpose)
}

// storedPassphrase is the passphrase of the hub's own backups; "" when none is set.
func (h *Hub) storedPassphrase(ctx context.Context) (string, error) {
	v, ok, err := h.setting(ctx, settingBackupPassphrase)
	if err != nil || !ok || v == "" {
		return "", err
	}
	box, err := h.backupBox()
	if err != nil {
		return "", err
	}
	plain, err := box.Open(v, []byte(settingBackupPassphrase))
	if err != nil {
		return "", fmt.Errorf("open the stored passphrase: %w", err)
	}
	return string(plain), nil
}

// BackupStatus implements KeptBackups.
func (h *Hub) BackupStatus(ctx context.Context) (BackupStatus, error) {
	s, err := h.backupSchedule(ctx)
	if err != nil {
		return BackupStatus{}, err
	}
	st := BackupStatus{Schedule: s, Postgres: h.cfg.Storage().IsPostgres(), UpdatesEnabled: h.updates != nil, RestorePending: backup.Pending(h.cfg.DataDir)}
	v, ok, err := h.setting(ctx, settingBackupPassphrase)
	if err != nil {
		return BackupStatus{}, err
	}
	st.PassphraseSet = ok && v != ""
	if v, ok, _ := h.setting(ctx, settingBackupLast); ok {
		var l BackupLast
		if json.Unmarshal([]byte(v), &l) == nil {
			st.Last = &l
		}
	}
	if s.Enabled && st.PassphraseSet {
		next := nextBackup(s, st.Last, time.Now())
		st.Next = &next
	}
	if st.Files, err = backup.List(h.cfg.DataDir); err != nil {
		return BackupStatus{}, err
	}
	if st.Files == nil {
		st.Files = []backup.StoredFile{}
	}
	if r, ok := backup.ReadResult(h.cfg.DataDir); ok {
		st.Restore = &r
	}
	return st, nil
}

// SetBackupSchedule implements KeptBackups. passphrase nil keeps the stored
// one, "" removes it (and turns the schedule off), anything else replaces it.
func (h *Hub) SetBackupSchedule(ctx context.Context, by string, s BackupSchedule, passphrase *string) (BackupStatus, error) {
	if err := s.validate(); err != nil {
		return BackupStatus{}, err
	}
	pp := "kept"
	if passphrase != nil {
		if *passphrase == "" {
			if err := h.putSetting(ctx, settingBackupPassphrase, ""); err != nil {
				return BackupStatus{}, err
			}
			s.Enabled = false
			pp = "removed"
		} else {
			box, err := h.backupBox()
			if err != nil {
				return BackupStatus{}, err
			}
			sealed, err := box.Seal([]byte(*passphrase), []byte(settingBackupPassphrase))
			if err != nil {
				return BackupStatus{}, err
			}
			if err := h.putSetting(ctx, settingBackupPassphrase, sealed); err != nil {
				return BackupStatus{}, err
			}
			pp = "set"
		}
	}
	if s.Enabled {
		if cur, err := h.storedPassphrase(ctx); err != nil || cur == "" {
			return BackupStatus{}, errNoPassphrase
		}
	}
	b, _ := json.Marshal(s)
	if err := h.putSetting(ctx, settingBackupSchedule, string(b)); err != nil {
		return BackupStatus{}, err
	}
	h.auth.RecordCode(ctx, by, auth.EventBackupScheduleChanged, "hub",
		fmt.Sprintf("enabled %t, at %s, keep %d, passphrase %s", s.Enabled, s.Time, s.Keep, pp), auth.CodeBackupScheduleChanged,
		"enabled", strconv.FormatBool(s.Enabled), "time", s.Time, "keep", strconv.Itoa(s.Keep), "passphrase", pp)
	return h.BackupStatus(ctx)
}

// lockBackup takes the one-at-a-time lock of backups and restores; wait says
// whether to wait for it (the timer and the pre-update backup) or to answer
// ErrBackupBusy at once (a request).
func (h *Hub) lockBackup(ctx context.Context, wait bool) (func(), error) {
	if wait {
		select {
		case h.backupSem <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	} else {
		select {
		case h.backupSem <- struct{}{}:
		default:
			return nil, ErrBackupBusy
		}
	}
	return func() { <-h.backupSem }, nil
}

// keepBackup makes a kept backup of kind with the stored passphrase, prunes
// the older ones of its kind, and records it. The caller holds lockBackup.
func (h *Hub) keepBackup(ctx context.Context, kind string, keep int) (backup.StoredFile, error) {
	pp, err := h.storedPassphrase(ctx)
	if err == nil && pp == "" {
		err = errNoPassphrase
	}
	var f backup.StoredFile
	var m backup.Manifest
	if err == nil {
		f, m, err = backup.Keep(ctx, kind, backup.CreateOptions{Storage: h.cfg.Storage(), HubVersion: h.version, Passphrase: pp, Now: time.Now(), WorkFactor: h.backupWorkFactor})
	}
	if err != nil {
		h.log.Error("making a backup", "kind", kind, "err", err)
		h.auth.RecordCode(ctx, auth.SystemActor, auth.EventBackupFailed, "hub", kind, auth.CodeBackupKeptFailed, "kind", kind)
		h.fireAutomationEvent("event.job_finished", "backup", "failed")
		return backup.StoredFile{}, err
	}
	size := humanSize(f.Size)
	h.auth.RecordCode(ctx, auth.SystemActor, auth.EventBackupCreated, f.Name, fmt.Sprintf("%s, %d tables, %s", kind, len(m.Tables), size), auth.CodeBackupKept,
		"kind", kind, "file", f.Name, "tables", strconv.Itoa(len(m.Tables)), "size", size)
	deleted, perr := backup.Prune(h.cfg.DataDir, kind, keep)
	for _, name := range deleted {
		h.auth.RecordCode(ctx, auth.SystemActor, auth.EventBackupDeleted, name, "retention", auth.CodeBackupDeleted, "file", name)
	}
	if perr != nil {
		h.log.Warn("deleting old backups", "err", perr)
	}
	h.fireAutomationEvent("event.job_finished", "backup", f.Name)
	return f, nil
}

// RunBackup implements KeptBackups: a scheduled backup now.
func (h *Hub) RunBackup(ctx context.Context) (backup.StoredFile, error) {
	unlock, err := h.lockBackup(ctx, false)
	if err != nil {
		return backup.StoredFile{}, err
	}
	defer unlock()
	s, err := h.backupSchedule(ctx)
	if err != nil {
		return backup.StoredFile{}, err
	}
	f, err := h.keepBackup(ctx, backup.KindScheduled, s.Keep)
	h.noteLast(ctx, time.Now(), f, err)
	return f, err
}

func (h *Hub) noteLast(ctx context.Context, at time.Time, f backup.StoredFile, err error) {
	l := BackupLast{At: at.UTC(), OK: err == nil, File: f.Name, Size: f.Size}
	b, _ := json.Marshal(l)
	if perr := h.putSetting(ctx, settingBackupLast, string(b)); perr != nil {
		h.log.Warn("recording the last backup", "err", perr)
	}
}

// nextBackup is the next time the schedule makes a backup: today's time if
// no backup was made since it, else tomorrow's.
func nextBackup(s BackupSchedule, last *BackupLast, now time.Time) time.Time {
	t, err := time.Parse("15:04", s.Time)
	if err != nil {
		t, _ = time.Parse("15:04", DefaultBackupTime)
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
	if last != nil && !last.At.Before(today) {
		return today.AddDate(0, 0, 1)
	}
	return today
}

// runBackupSchedule is the timer of the schedule (started with the other
// timers of the active hub).
func (h *Hub) runBackupSchedule(ctx context.Context) {
	tick := time.NewTicker(h.backupTick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			h.scheduledBackup(ctx, time.Now())
		}
	}
}

// scheduledBackup makes the day's backup when it is due.
func (h *Hub) scheduledBackup(ctx context.Context, now time.Time) {
	s, err := h.backupSchedule(ctx)
	if err != nil || !s.Enabled {
		return
	}
	var last *BackupLast
	if v, ok, _ := h.setting(ctx, settingBackupLast); ok {
		var l BackupLast
		if json.Unmarshal([]byte(v), &l) == nil {
			last = &l
		}
	}
	if now.Before(nextBackup(s, last, now)) {
		return
	}
	unlock, err := h.lockBackup(ctx, true)
	if err != nil {
		return
	}
	defer unlock()
	f, err := h.keepBackup(ctx, backup.KindScheduled, s.Keep)
	h.noteLast(ctx, now, f, err)
}

// preUpdateBackup is update.Options.BeforeApply: the pre-update backup.
func (h *Hub) preUpdateBackup(ctx context.Context, version string) error {
	if pp, err := h.storedPassphrase(ctx); err != nil || pp == "" {
		h.log.Warn("no pre-update backup: no backup passphrase is set (Settings, Backup)", "version", version)
		return err
	}
	unlock, err := h.lockBackup(ctx, true)
	if err != nil {
		return err
	}
	defer unlock()
	_, err = h.keepBackup(ctx, backup.KindPreUpdate, backup.PreUpdateKeep)
	return err
}

// OpenKeptBackup implements KeptBackups.
func (h *Hub) OpenKeptBackup(name string) (*os.File, error) {
	p, err := backup.Path(h.cfg.DataDir, name)
	if err != nil {
		return nil, err
	}
	return os.Open(p)
}

// Errors of a restore request, for the API.
var (
	errRestoreUpdating = errors.New("an update is being installed: restore after it ends")
	errRestoreStandby  = errors.New("this hub is not the active hub of its database")
	errBackupInvalid   = errors.New("the file is not a whole Regulus backup")
)

// RequestRestore implements KeptBackups: the first half of the restore from
// the dashboard. It checks and stages the kept backup name with passphrase
// (the stored one when empty), records the request, and asks Serve to stop so
// that the restore mode runs. Nothing of the hub changes before Serve stops.
func (h *Hub) RequestRestore(ctx context.Context, by, name, passphrase string) (backup.Manifest, error) {
	p, err := backup.Path(h.cfg.DataDir, name)
	if err != nil {
		return backup.Manifest{}, err
	}
	return h.requestRestore(ctx, by, name, passphrase, func() (io.ReadCloser, error) {
		return os.Open(p)
	})
}

// RequestRestoreUpload implements KeptBackups for a backup uploaded from the
// dashboard (#937): it validates, stages, audits and schedules the restart
// through the same path as a kept backup.
func (h *Hub) RequestRestoreUpload(ctx context.Context, by, name, passphrase string, in io.Reader) (backup.Manifest, error) {
	display := filepath.Base(strings.TrimSpace(name))
	if display == "" || display == "." || display == string(filepath.Separator) {
		display = "uploaded-backup.rgb"
	}
	return h.requestRestore(ctx, by, display, passphrase, func() (io.ReadCloser, error) {
		return io.NopCloser(in), nil
	})
}

func (h *Hub) requestRestore(ctx context.Context, by, name, passphrase string, openIn func() (io.ReadCloser, error)) (backup.Manifest, error) {
	if h.demoted.Load() {
		return backup.Manifest{}, errRestoreStandby
	}
	if st, err := h.updates.Status(ctx); err == nil && (st.Applying || st.HostRepairing) {
		return backup.Manifest{}, errRestoreUpdating
	}
	unlock, err := h.lockBackup(ctx, false)
	if err != nil {
		return backup.Manifest{}, err
	}
	defer unlock()
	if passphrase == "" {
		if passphrase, err = h.storedPassphrase(ctx); err != nil {
			return backup.Manifest{}, err
		}
		if passphrase == "" {
			return backup.Manifest{}, backup.ErrWrongPassphrase
		}
	}
	in, err := openIn()
	if err != nil {
		return backup.Manifest{}, err
	}
	defer func() { _ = in.Close() }()
	m, err := backup.Stage(in, backup.StageOptions{Storage: h.cfg.Storage(), Passphrase: passphrase, File: name, RequestedBy: by, Now: time.Now()})
	if err != nil {
		var pe *fs.PathError
		if !isRestoreInputError(err) && !errors.Is(err, backup.ErrRestoreBusy) && !errors.As(err, &pe) {
			err = fmt.Errorf("%w: %v", errBackupInvalid, err)
		}
		return backup.Manifest{}, err
	}
	when := m.CreatedAt.UTC().Format(time.RFC3339)
	h.auth.RecordCode(ctx, by, auth.EventBackupRestoreRequested, name, "made "+when+" by Regulus "+m.HubVersion, auth.CodeBackupRestoreRequested,
		"file", name, "time", when, "version", m.HubVersion)
	h.log.Warn("a restore was asked for: the hub stops and restores", "file", name, "by", by)
	// Stop a moment later, so the answer reaches the browser first.
	time.AfterFunc(h.restartDelay, h.requestRestart)
	return m, nil
}

// requestRestart asks Serve to stop and return ErrRestart.
func (h *Hub) requestRestart() {
	select {
	case h.restartReq <- struct{}{}:
	default:
	}
}

// recordRestoreResult writes the result of the last restore mode into the
// audit log, once.
func (h *Hub) recordRestoreResult(ctx context.Context) {
	r, ok := backup.ReadResult(h.cfg.DataDir)
	if !ok || r.Recorded {
		return
	}
	actor := r.RequestedBy
	if actor == "" {
		actor = auth.SystemActor
	}
	if r.Outcome == backup.OutcomeRestored {
		when := r.BackupCreatedAt.UTC().Format(time.RFC3339)
		h.auth.RecordCode(ctx, actor, auth.EventBackupRestored, r.File, "restored from a backup made "+when+" by Regulus "+r.BackupVersion,
			auth.CodeBackupRestored, "time", when, "version", r.BackupVersion)
	} else {
		h.auth.RecordCode(ctx, actor, auth.EventBackupRestoreFailed, r.File, r.Reason, auth.CodeBackupRestoreFailed, "file", r.File, "reason", r.Reason)
	}
	if err := backup.MarkRecorded(h.cfg.DataDir); err != nil {
		h.log.Warn("marking the restore as recorded", "err", err)
	}
}

// isRestoreInputError reports whether err is the backup's fault, not the hub's.
func isRestoreInputError(err error) bool {
	return errors.Is(err, backup.ErrWrongPassphrase) || errors.Is(err, backup.ErrFormatNewer) || errors.Is(err, storage.ErrSchemaNewer)
}

// withBackupTuning lowers the scrypt work factor of kept backups and the delay
// before a restore stops the hub (tests).
func withBackupTuning(workFactor int, restartDelay time.Duration) Option {
	return func(h *Hub) {
		h.backupWorkFactor = workFactor
		h.restartDelay = restartDelay
	}
}
