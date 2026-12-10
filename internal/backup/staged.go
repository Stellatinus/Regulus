package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
)

// The restore asked for from the dashboard (#651, docs/backup.md "Restore from
// the dashboard: design"). It runs in two halves:
//
//   - Stage, while the hub runs: decrypt and check the whole file into
//     data_dir/restore-pending/ and write request.json there last. Nothing of
//     the hub changes; a failure is an answer to the browser.
//   - ApplyPending, in the restore mode, with the hub stopped and the caller
//     holding the lock of the data directory: import into a staging place
//     (a SQLite file of the pending directory, a PostgreSQL schema of its
//     own), then swap it with the live data, keeping the live data in
//     restore-old-<time>/ (and the schema <schema>_pre_restore_<time>). Every
//     step is recorded in request.json first, so a process that dies in the
//     middle is settled at the next start: what was moved is put back and the
//     restore is not tried again.
//
// The result is written to data_dir/restore-result.json for the hub to record
// in the audit log and show.

const (
	// PendingDir is the directory of a staged restore in the data directory.
	PendingDir = "restore-pending"
	// ResultFile is the outcome of the last restore of the dashboard.
	ResultFile = "restore-result.json"

	requestFile  = "request.json"
	stagedParts  = "parts"
	stagedData   = "data"
	restoreOld   = "restore-old-"
	stateStaged  = "staged"
	stateApplied = "applying"
)

// The outcome of a restore.
const (
	OutcomeRestored = "restored"
	OutcomeFailed   = "failed"
)

// Why a restore failed, as codes (the dashboard has a text for each). The
// detail of the error is in the hub's log only: it can name paths.
const (
	ReasonInterrupted = "interrupted"   // the process ended during the restore; what was moved was put back
	ReasonImport      = "import_failed" // the import into the staging place failed; nothing live was touched
	ReasonSwap        = "swap_failed"   // the swap failed; what was moved was put back
	ReasonBusy        = "database_busy" // another hub runs on the PostgreSQL database
	ReasonUnreadable  = "request_unreadable"
	ReasonUndoFailed  = "undo_failed" // the swap failed and the old data could not be put back: it is in PreviousData
)

// ErrRestoreBusy: a restore is already staged.
var ErrRestoreBusy = errors.New("a restore is already waiting for the hub to restart")

// pendingRequest is request.json of the pending directory.
type pendingRequest struct {
	File        string    `json:"file"`
	RequestedBy string    `json:"requested_by"`
	RequestedAt time.Time `json:"requested_at"`
	Manifest    Manifest  `json:"manifest"`
	State       string    `json:"state"`
	// MovedTo is the directory (in the data directory) the live data is moved
	// to, recorded before the first move; Moved the names that were there.
	MovedTo string   `json:"moved_to,omitempty"`
	Moved   []string `json:"moved,omitempty"`
	// Schemas of a PostgreSQL restore: the live one, the staging one and the
	// one the live tables are moved to.
	LiveSchema    string `json:"live_schema,omitempty"`
	StagingSchema string `json:"staging_schema,omitempty"`
	OldSchema     string `json:"old_schema,omitempty"`
}

// RestoreResult is restore-result.json: what the last restore of the
// dashboard did.
type RestoreResult struct {
	Outcome         string    `json:"outcome"`
	Reason          string    `json:"reason,omitempty"`
	File            string    `json:"file"`
	RequestedBy     string    `json:"requested_by"`
	RequestedAt     time.Time `json:"requested_at"`
	FinishedAt      time.Time `json:"finished_at"`
	BackupCreatedAt time.Time `json:"backup_created_at"`
	BackupVersion   string    `json:"backup_version"`
	// PreviousData is the directory of the data directory that holds the data
	// the restore replaced (restore-old-<time>); PreviousSchema the PostgreSQL
	// schema with the tables it replaced. Empty when nothing was replaced.
	PreviousData   string `json:"previous_data,omitempty"`
	PreviousSchema string `json:"previous_schema,omitempty"`
	// Recorded is set once the hub wrote the result into the audit log.
	Recorded bool `json:"recorded"`
}

// StageOptions say what to stage.
type StageOptions struct {
	Storage     storage.Config
	Passphrase  string
	File        string // the name of the kept backup, for the record
	RequestedBy string
	Now         time.Time
}

// Pending reports whether a restore is staged and waits for the restore mode.
func Pending(dataDir string) bool {
	_, err := os.Stat(filepath.Join(dataDir, PendingDir, requestFile))
	return err == nil
}

// Stage decrypts and checks a backup into the pending directory and records
// the request. The installation is not changed. A wrong passphrase is
// ErrWrongPassphrase, a newer format ErrFormatNewer, a newer schema
// storage.ErrSchemaNewer; on any error the pending directory is removed.
func Stage(r io.Reader, opts StageOptions) (Manifest, error) {
	cfg := opts.Storage
	if err := cfg.Validate(); err != nil {
		return Manifest{}, err
	}
	if Pending(cfg.DataDir) {
		return Manifest{}, ErrRestoreBusy
	}
	dir := filepath.Join(cfg.DataDir, PendingDir)
	if err := os.RemoveAll(dir); err != nil {
		return Manifest{}, err
	}
	if err := os.MkdirAll(filepath.Join(dir, stagedParts), 0o700); err != nil {
		return Manifest{}, err
	}
	fail := func(err error) (Manifest, error) {
		_ = os.RemoveAll(dir)
		return Manifest{}, err
	}
	m, err := Extract(r, opts.Passphrase, filepath.Join(dir, stagedParts))
	if err != nil {
		return fail(err)
	}
	latest, err := storage.LatestSchema(cfg)
	if err != nil {
		return fail(err)
	}
	if m.SchemaVersion > latest {
		return fail(fmt.Errorf("the backup was made by Regulus %s with schema %d, and this version knows up to %d: %w",
			m.HubVersion, m.SchemaVersion, latest, storage.ErrSchemaNewer))
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	req := pendingRequest{File: opts.File, RequestedBy: opts.RequestedBy, RequestedAt: now.UTC(), Manifest: m, State: stateStaged}
	if err := writeJSON(filepath.Join(dir, requestFile), req); err != nil {
		return fail(err)
	}
	return m, nil
}

// CancelPending removes a staged restore that has not started.
func CancelPending(dataDir string) error {
	return os.RemoveAll(filepath.Join(dataDir, PendingDir))
}

// ApplyPending is the restore mode. The hub must not run: the caller holds the
// lock of the data directory. It returns nil when no restore is pending, and
// the result otherwise (also written to ResultFile). The error is the detail
// of a failure, for the log; the result says what is left.
func ApplyPending(ctx context.Context, cfg storage.Config, now time.Time) (*RestoreResult, error) {
	dir := filepath.Join(cfg.DataDir, PendingDir)
	raw, err := os.ReadFile(filepath.Join(dir, requestFile))
	if errors.Is(err, fs.ErrNotExist) {
		// A stage that did not end (no request): nothing was asked for.
		_ = os.RemoveAll(dir)
		return nil, nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	var req pendingRequest
	if err == nil {
		err = json.Unmarshal(raw, &req)
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		res := &RestoreResult{Outcome: OutcomeFailed, Reason: ReasonUnreadable, FinishedAt: now.UTC()}
		return res, errors.Join(err, writeJSON(filepath.Join(cfg.DataDir, ResultFile), res))
	}
	a := applier{cfg: cfg, dir: dir, req: req, now: now.UTC()}
	if req.State == stateApplied {
		return a.settleInterrupted(ctx)
	}
	return a.apply(ctx)
}

type applier struct {
	cfg storage.Config
	dir string
	req pendingRequest
	now time.Time
}

func (a *applier) save() error { return writeJSON(filepath.Join(a.dir, requestFile), a.req) }

func (a *applier) staging() string { return filepath.Join(a.dir, stagedData) }

// finish writes the result and removes the pending directory.
func (a *applier) finish(outcome, reason string, cause error) (*RestoreResult, error) {
	res := &RestoreResult{
		Outcome: outcome, Reason: reason, File: a.req.File, RequestedBy: a.req.RequestedBy, RequestedAt: a.req.RequestedAt,
		FinishedAt: a.now, BackupCreatedAt: a.req.Manifest.CreatedAt, BackupVersion: a.req.Manifest.HubVersion,
	}
	if outcome == OutcomeRestored || reason == ReasonUndoFailed {
		res.PreviousData = a.req.MovedTo
		res.PreviousSchema = a.req.OldSchema
	}
	werr := writeJSON(filepath.Join(a.cfg.DataDir, ResultFile), res)
	if werr == nil || outcome == OutcomeRestored {
		_ = os.RemoveAll(a.dir)
	}
	return res, errors.Join(cause, werr)
}

func (a *applier) apply(ctx context.Context) (*RestoreResult, error) {
	a.req.State = stateApplied
	if a.cfg.IsPostgres() {
		live, err := storage.PostgresSchema(ctx, a.cfg)
		if err != nil {
			return a.finish(OutcomeFailed, ReasonImport, err)
		}
		a.req.LiveSchema = live
		a.req.StagingSchema = live + "_restore"
	}
	if err := a.save(); err != nil {
		return a.finish(OutcomeFailed, ReasonImport, err)
	}

	// 1. The staging place.
	if err := a.importStaging(ctx); err != nil {
		a.dropStaging()
		return a.finish(OutcomeFailed, ReasonImport, err)
	}

	// 2. The swap, recorded before the first move.
	stamp := a.now.Format(timeLayout)
	a.req.MovedTo = restoreOld + stamp
	a.req.Moved = existing(a.cfg)
	if a.cfg.IsPostgres() {
		a.req.OldSchema = a.req.LiveSchema + "_pre_restore_" + stamp
	}
	if err := a.save(); err != nil {
		a.dropStaging()
		return a.finish(OutcomeFailed, ReasonImport, err)
	}
	if err := a.swapFiles(); err != nil {
		return a.undo(ReasonSwap, err)
	}
	if a.cfg.IsPostgres() {
		if err := storage.SwapSchemaTables(ctx, a.cfg, a.req.LiveSchema, a.req.StagingSchema, a.req.OldSchema); err != nil {
			reason := ReasonSwap
			if errors.Is(err, storage.ErrSwapBusy) {
				reason = ReasonBusy
			}
			return a.undo(reason, err)
		}
	}
	return a.finish(OutcomeRestored, "", nil)
}

// importStaging imports the tables and writes the keys into the staging place.
func (a *applier) importStaging(ctx context.Context) error {
	scfg := a.cfg
	scfg.DataDir = a.staging()
	if err := os.RemoveAll(scfg.DataDir); err != nil {
		return err
	}
	if err := os.MkdirAll(scfg.DataDir, 0o700); err != nil {
		return err
	}
	if a.cfg.IsPostgres() {
		if err := storage.ResetSchema(ctx, a.cfg, a.req.StagingSchema); err != nil {
			return err
		}
		scfg.Schema = a.req.StagingSchema
	}
	parts := filepath.Join(a.dir, stagedParts)
	tables, closeAll, err := openTables(parts, a.req.Manifest)
	if err != nil {
		return err
	}
	err = storage.Import(ctx, scfg, a.req.Manifest.SchemaVersion, tables)
	closeAll()
	if err != nil {
		return err
	}
	if !a.cfg.IsPostgres() {
		// The import closed the file: its write-ahead log is checkpointed and
		// gone. One left over would belong to the file and is not moved, so
		// it must not exist.
		wal := filepath.Join(scfg.DataDir, storage.FileName+"-wal")
		if st, err := os.Stat(wal); err == nil && st.Size() > 0 {
			return errors.New("the staged database still has a write-ahead log")
		}
		_ = os.Remove(wal)
		_ = os.Remove(filepath.Join(scfg.DataDir, storage.FileName+"-shm"))
	}
	return copyKeys(parts, scfg.DataDir)
}

func (a *applier) dropStaging() {
	_ = os.RemoveAll(a.staging())
	if a.cfg.IsPostgres() && a.req.StagingSchema != "" {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = storage.DropSchema(ctx, a.cfg, a.req.StagingSchema)
	}
}

// incoming are the names the swap moves from the staging place into the data
// directory.
func (a *applier) incoming() []string {
	names := []string{secretFile, pkiDir}
	if !a.cfg.IsPostgres() {
		names = append([]string{storage.FileName}, names...)
	}
	return names
}

// swapFiles moves the live files aside, then the staged ones in.
func (a *applier) swapFiles() error {
	if err := moveAside(a.cfg.DataDir, filepath.Join(a.cfg.DataDir, a.req.MovedTo), a.req.Moved); err != nil {
		return err
	}
	for _, n := range a.incoming() {
		src := filepath.Join(a.staging(), n)
		if _, err := os.Lstat(src); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := os.Rename(src, filepath.Join(a.cfg.DataDir, n)); err != nil {
			return fmt.Errorf("move %s in: %w", n, err)
		}
	}
	syncDir(a.cfg.DataDir)
	return nil
}

// putBack undoes any part of swapFiles from what request.json recorded: a name
// that was moved aside (it is in MovedTo) replaces what is in the data
// directory now; a name that came in where there was none is removed; a name
// that was never moved is left alone.
func (a *applier) putBack() error {
	if a.req.MovedTo == "" {
		return nil
	}
	old := filepath.Join(a.cfg.DataDir, a.req.MovedTo)
	moved := map[string]bool{}
	for _, n := range a.req.Moved {
		moved[n] = true
	}
	var errs []error
	for _, n := range a.incoming() {
		_, inOld := os.Lstat(filepath.Join(old, n))
		if moved[n] && inOld != nil {
			continue // never moved aside: it is still the live one
		}
		if err := os.RemoveAll(filepath.Join(a.cfg.DataDir, n)); err != nil {
			errs = append(errs, err)
		}
	}
	for _, n := range a.req.Moved {
		src := filepath.Join(old, n)
		if _, err := os.Lstat(src); err != nil {
			continue
		}
		if err := os.Rename(src, filepath.Join(a.cfg.DataDir, n)); err != nil {
			errs = append(errs, fmt.Errorf("put %s back: %w", n, err))
		}
	}
	if len(errs) == 0 {
		_ = os.Remove(old)
	}
	syncDir(a.cfg.DataDir)
	return errors.Join(errs...)
}

// undo puts the live data back after a failed swap and records the failure.
func (a *applier) undo(reason string, cause error) (*RestoreResult, error) {
	if err := a.putBack(); err != nil {
		// The old data is in MovedTo; the result names it. Keep the staging
		// place too: it is the only copy of what was being restored.
		return a.finish(OutcomeFailed, ReasonUndoFailed, errors.Join(cause, err))
	}
	a.dropStaging()
	return a.finish(OutcomeFailed, reason, cause)
}

// settleInterrupted finishes a restore whose process ended in the middle. It
// does not try again: a restore that may have ended the process once must not
// run at every start.
func (a *applier) settleInterrupted(ctx context.Context) (*RestoreResult, error) {
	if a.cfg.IsPostgres() && a.req.OldSchema != "" {
		// The swap of the tables is one transaction, after the keys: if the
		// schema of the old tables exists it committed, and the restore is done.
		if ok, err := storage.SchemaExists(ctx, a.cfg, a.req.OldSchema); err == nil && ok {
			return a.finish(OutcomeRestored, "", nil)
		} else if err != nil {
			// Without the database the outcome is unknown: leave the request
			// for the next start rather than undo a restore that may be done.
			return nil, fmt.Errorf("settle the interrupted restore: %w", err)
		}
	}
	return a.undo(ReasonInterrupted, errors.New("the restore was interrupted"))
}

// ReadResult reads restore-result.json.
func ReadResult(dataDir string) (RestoreResult, bool) {
	raw, err := os.ReadFile(filepath.Join(dataDir, ResultFile))
	if err != nil {
		return RestoreResult{}, false
	}
	var r RestoreResult
	if json.Unmarshal(raw, &r) != nil {
		return RestoreResult{}, false
	}
	return r, true
}

// MarkRecorded sets Recorded in restore-result.json.
func MarkRecorded(dataDir string) error {
	r, ok := ReadResult(dataDir)
	if !ok {
		return nil
	}
	r.Recorded = true
	return writeJSON(filepath.Join(dataDir, ResultFile), r)
}

// writeJSON writes v to path whole or not at all, mode 0600.
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-"+filepath.Base(path)+"-")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(append(b, '\n'))
	if err := errors.Join(werr, f.Chmod(0o600), f.Sync(), f.Close()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	syncDir(filepath.Dir(path))
	return nil
}
