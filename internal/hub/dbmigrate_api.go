package hub

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/dbmigrate"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// Moving the hub's database to the other backend from the dashboard and the
// console (#124, docs/database.md "Moving to the other database"). The hub
// runs dbmigrate in maintenance: write requests are refused with 503
// (maintenanceGuard), the agents are disconnected and refused with
// Unavailable so they reconnect by themselves afterwards, the timers stop and
// the writes that reads make as a side effect are frozen. A failed copy ends
// the maintenance; a verified one keeps it until the switch, which is
// prepared here and made by `regulus db switch` as root (the hub cannot write
// /etc/regulus/regulus.env nor restart itself).

const (
	codeMigrationUnavailable  = "migration_unavailable"
	codeMigrationBusy         = "migration_busy"
	codeMigrationChecksFailed = "migration_checks_failed"
	codeMigrationNotVerified  = "migration_not_verified"
	codeMaintenance           = "maintenance"
	codeHubDemoted            = "hub_demoted"
)

// migrationCodes are the codes of this file, for the catalog test (#354).
func migrationCodes() []string {
	return []string{codeMigrationUnavailable, codeMigrationBusy, codeMigrationChecksFailed, codeMigrationNotVerified, codeMaintenance, codeHubDemoted}
}

// Errors of MigrationControl.
var (
	ErrMigrationBusy        = errors.New("a database move is already in progress")
	ErrMigrationNotVerified = errors.New("there is no verified copy to switch to")
)

// MigrationControl runs a database move. The hub implements it; a test can
// fake it.
type MigrationControl interface {
	MigrationStatus() dbmigrate.Status
	CheckMigration(ctx context.Context, req dbmigrate.Request) []dbmigrate.Check
	// StartMigration checks, and when every check passes puts the hub in
	// maintenance and starts the copy in the background. With a failed check
	// it returns the checks and dbmigrate.ErrChecksFailed.
	StartMigration(ctx context.Context, req dbmigrate.Request, actor string) ([]dbmigrate.Check, error)
	CancelMigration(ctx context.Context, actor string) error
	PrepareSwitch(ctx context.Context, actor string) (string, error)
}

// migrationJob is the one move a hub runs at a time.
type migrationJob struct {
	mu        sync.Mutex
	phase     string
	target    dbmigrate.Target // the password stays here until prepared or cancelled
	moveAside bool
	checks    []dbmigrate.Check
	progress  *dbmigrate.StatusProgress
	result    *dbmigrate.Result
	errText   string
	actor     string
	started   time.Time
	cancel    context.CancelFunc
	done      chan struct{}
}

// InMaintenance reports whether the hub refuses writes because it moves its
// database.
func (h *Hub) InMaintenance() bool { return h.maint.Load() }

// enterMaintenance stops everything that writes to the database on its own:
// the timers (and waits for them, so the last history flush is done), the
// agents, the side-effect writes of reads; then waits for the presence writes
// the disconnections queued.
func (h *Hub) enterMaintenance() {
	h.maint.Store(true)
	if h.auth != nil {
		h.auth.Freeze(true)
	}
	h.timersMu.Lock()
	stop := h.stopTimers
	h.timersRunning = false
	h.timersMu.Unlock()
	if stop != nil {
		stop()
	}
	h.timersWG.Wait()
	h.agents.pause()
	if h.seen != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		h.seen.settled(ctx)
		cancel()
	}
	h.log.Warn("the hub is in maintenance: it refuses changes and agent connections while it moves its database")
}

// leaveMaintenance undoes enterMaintenance.
func (h *Hub) leaveMaintenance() {
	h.maint.Store(false)
	if h.auth != nil {
		h.auth.Freeze(false)
	}
	h.agents.resume()
	if !h.demoted.Load() {
		h.startTimers()
	}
	h.log.Info("the hub left maintenance")
}

func (h *Hub) migrationPlan(req dbmigrate.Request) dbmigrate.Plan {
	return dbmigrate.Plan{Source: h.cfg.Storage(), Target: req.Target.Config(h.cfg.DataDir), MoveAside: req.MoveAside}
}

func (h *Hub) migrationEnv() dbmigrate.Env {
	return dbmigrate.Env{
		Busy: func(ctx context.Context) string {
			switch {
			case h.updateRunning(ctx):
				return "an update of the hub is running"
			case h.rolloutRunning():
				return "a rollout of updates to the servers is running"
			}
			return ""
		},
		Redundancy: func(context.Context) string {
			if h.demoted.Load() {
				return "another hub holds this database's active-hub lock: stop it first (a redundant hub must be detached before a move)"
			}
			return "" // a redundant hub does not exist yet (docs/hub-redundancy.md)
		},
	}
}

// MigrationStatus implements MigrationControl.
func (h *Hub) MigrationStatus() dbmigrate.Status {
	j := &h.migration
	j.mu.Lock()
	defer j.mu.Unlock()
	cur := h.cfg.Storage()
	st := dbmigrate.Status{Phase: j.phase, Maintenance: h.maint.Load(), Current: cur.Describe(), CurrentType: storageType(cur),
		Actor: j.actor, Checks: j.checks, Progress: j.progress, Error: j.errText}
	if st.Phase == "" {
		st.Phase = dbmigrate.PhaseIdle
	}
	if j.phase != "" && j.phase != dbmigrate.PhaseIdle {
		st.Target = j.target.Config(h.cfg.DataDir).Describe()
		started := j.started
		st.StartedAt = &started
	}
	if j.result != nil {
		st.Result = dbmigrate.ResultStatus(*j.result)
	}
	if j.phase == dbmigrate.PhaseSwitchPrepared {
		st.SwitchCommand = dbmigrate.SwitchCommand
	}
	return st
}

func storageType(c storage.Config) string {
	if c.IsPostgres() {
		return storage.TypePostgres
	}
	return storage.TypeSQLite
}

// CheckMigration implements MigrationControl.
func (h *Hub) CheckMigration(ctx context.Context, req dbmigrate.Request) []dbmigrate.Check {
	return dbmigrate.Precheck(ctx, h.migrationPlan(req), h.migrationEnv())
}

// StartMigration implements MigrationControl.
func (h *Hub) StartMigration(ctx context.Context, req dbmigrate.Request, actor string) ([]dbmigrate.Check, error) {
	j := &h.migration
	j.mu.Lock()
	switch j.phase {
	case dbmigrate.PhaseRunning, dbmigrate.PhaseVerified, dbmigrate.PhaseSwitchPrepared:
		j.mu.Unlock()
		return nil, ErrMigrationBusy
	}
	// Taken now, so a second start waits for this one's answer.
	j.phase = dbmigrate.PhaseRunning
	j.mu.Unlock()

	plan := h.migrationPlan(req)
	checks := dbmigrate.Precheck(ctx, plan, h.migrationEnv())
	if c := dbmigrate.Failed(checks); c != nil {
		j.mu.Lock()
		j.phase, j.checks = dbmigrate.PhaseIdle, checks
		j.mu.Unlock()
		return checks, dbmigrate.ErrChecksFailed
	}
	from, to := plan.Source.Describe(), plan.Target.Describe()
	h.recordDB(actor, auth.EventDatabaseMigrationStarted, "from "+from+" to "+to, auth.CodeDatabaseMigration, "from", from, "to", to)

	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	j.mu.Lock()
	j.target, j.moveAside, j.checks, j.actor = req.Target, req.MoveAside, checks, actor
	j.progress, j.result, j.errText = &dbmigrate.StatusProgress{}, nil, ""
	j.started, j.cancel, j.done = time.Now(), cancel, make(chan struct{})
	done := j.done
	j.mu.Unlock()

	h.enterMaintenance()
	go func() {
		defer close(done)
		defer cancel()
		res, err := dbmigrate.Run(runCtx, plan, h.migrationEnv(), func(p dbmigrate.Progress) {
			j.mu.Lock()
			j.progress = &dbmigrate.StatusProgress{Table: p.Table, Index: p.Index, Tables: p.Tables, Rows: p.Rows}
			j.mu.Unlock()
		})
		if err != nil {
			h.log.Error("moving the database failed; the target is as it was and the hub goes on with its database", "from", from, "to", to, "err", err)
			cancelled := errors.Is(err, context.Canceled)
			j.mu.Lock()
			if cancelled {
				j.phase, j.errText = dbmigrate.PhaseIdle, ""
			} else {
				j.phase, j.errText = dbmigrate.PhaseFailed, err.Error()
			}
			if len(res.Checks) > 0 {
				j.checks = res.Checks
			}
			j.target.Password = ""
			j.mu.Unlock()
			h.leaveMaintenance()
			if cancelled {
				return // CancelMigration records it
			}
			h.recordDB(actor, auth.EventDatabaseMigrationFailed, "nothing was changed; see the hub log", auth.CodeDatabaseMigrationFailed)
			return
		}
		j.mu.Lock()
		j.phase, j.result, j.progress = dbmigrate.PhaseVerified, &res, nil
		j.mu.Unlock()
		rows, tables := strconv.FormatInt(res.Report.Rows(), 10), strconv.Itoa(len(res.Report.Tables))
		h.log.Info("the database was copied and verified; the hub stays in maintenance until the switch", "from", from, "to", to, "rows", rows, "tables", tables)
		h.recordDB(actor, auth.EventDatabaseMigrationVerified, "from "+from+" to "+to+": "+rows+" rows in "+tables+" tables",
			auth.CodeDatabaseMigrationVerified, "from", from, "to", to, "rows", rows, "tables", tables)
	}()
	return checks, nil
}

// CancelMigration implements MigrationControl: it stops a running copy (the
// target stays as it was), or gives up a verified copy or a prepared switch
// (the copy stays in the target, which is no longer empty), and leaves
// maintenance.
func (h *Hub) CancelMigration(_ context.Context, actor string) error {
	j := &h.migration
	j.mu.Lock()
	phase, cancel, done := j.phase, j.cancel, j.done
	j.mu.Unlock()
	switch phase {
	case dbmigrate.PhaseRunning:
		if cancel != nil {
			cancel()
			<-done // the goroutine leaves maintenance
		}
	case dbmigrate.PhaseVerified, dbmigrate.PhaseSwitchPrepared:
		if err := dbmigrate.RemovePending(h.cfg.DataDir); err != nil {
			return err
		}
		h.leaveMaintenance()
	}
	j.mu.Lock()
	j.phase, j.target, j.result, j.progress, j.errText, j.checks = dbmigrate.PhaseIdle, dbmigrate.Target{}, nil, nil, "", nil
	j.mu.Unlock()
	if phase != dbmigrate.PhaseIdle && phase != "" {
		h.recordDB(actor, auth.EventDatabaseMigrationCancelled, "", "")
	}
	return nil
}

// PrepareSwitch implements MigrationControl: the verified target's settings
// go to dbmigrate.PendingFile and the password leaves the hub's memory.
func (h *Hub) PrepareSwitch(_ context.Context, actor string) (string, error) {
	j := &h.migration
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.phase == dbmigrate.PhaseSwitchPrepared {
		return dbmigrate.SwitchCommand, nil
	}
	if j.phase != dbmigrate.PhaseVerified || j.result == nil {
		return "", ErrMigrationNotVerified
	}
	p := dbmigrate.Pending{Target: j.target, Source: j.result.Source, Schema: j.result.Report.Schema, Tables: j.result.Report.Tables,
		PreparedAt: time.Now().UTC(), PreparedBy: actor}
	if err := dbmigrate.WritePending(h.cfg.DataDir, p); err != nil {
		return "", err
	}
	j.phase = dbmigrate.PhaseSwitchPrepared
	j.target.Password = ""
	to := j.target.Config(h.cfg.DataDir).Describe()
	h.recordDB(actor, auth.EventDatabaseSwitchPrepared, "to "+to+": run "+dbmigrate.SwitchCommand, auth.CodeDatabaseMigration, "from", j.result.Source, "to", to)
	return dbmigrate.SwitchCommand, nil
}

// discardStalePending removes a prepared switch found when the hub starts:
// the switch is made before the restart, so one that is still there was
// prepared before a restart that did not switch, and the hub may have
// written to its database since; switching to that copy would lose it.
func (h *Hub) discardStalePending() {
	if _, err := os.Stat(filepath.Join(h.cfg.DataDir, dbmigrate.PendingFile)); err != nil {
		return
	}
	if err := dbmigrate.RemovePending(h.cfg.DataDir); err != nil {
		h.log.Warn("cannot remove a stale prepared database switch", "err", err)
		return
	}
	h.log.Warn("a prepared database switch was discarded: the hub restarted before regulus db switch was run; move the data again")
}

func (h *Hub) recordDB(actor, event, detail, code string, kv ...string) {
	if h.auth == nil {
		return
	}
	h.auth.RecordCode(context.Background(), actor, event, "database", detail, code, kv...)
}

// recordDatabaseMove writes the switch made while the hub was stopped into the
// audit log, once (#944).
func (h *Hub) recordDatabaseMove(ctx context.Context) {
	r, ok := dbmigrate.ReadMoveRecord(h.cfg.DataDir)
	if !ok {
		return
	}
	detail := "from " + r.From + " to " + r.To
	if r.By != "" {
		detail += " (" + r.By + ")"
	}
	if h.auth != nil {
		h.auth.RecordCode(ctx, auth.SystemActor, auth.EventDatabaseMoved, "database", detail,
			auth.CodeDatabaseMigration, "from", r.From, "to", r.To)
	}
	if err := dbmigrate.RemoveMoveRecord(h.cfg.DataDir); err != nil {
		h.log.Warn("removing the database move record", "err", err)
	}
}

// migrationHandlers serve /api/database/migration and the console's socket.
type migrationHandlers struct {
	m MigrationControl
	// actor names who acts when there is no logged-in user (the console).
	actor string
}

func (m migrationHandlers) who(r *http.Request) string {
	if u, ok := auth.UserFrom(r.Context()); ok {
		return u.Username
	}
	if m.actor != "" {
		return m.actor
	}
	return "unknown"
}

func (m migrationHandlers) available(w http.ResponseWriter) bool {
	if m.m == nil {
		writeJSONErrorCode(w, http.StatusNotFound, "moving the database is not available", codeMigrationUnavailable)
		return false
	}
	return true
}

// status is GET /api/database/migration.
func (m migrationHandlers) status(w http.ResponseWriter, _ *http.Request) {
	if !m.available(w) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSONBody(w, http.StatusOK, m.m.MigrationStatus())
}

// check is POST /api/database/migration/check.
func (m migrationHandlers) check(w http.ResponseWriter, r *http.Request) {
	if !m.available(w) {
		return
	}
	var req dbmigrate.Request
	if !decodeBody(w, r, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	writeJSONBody(w, http.StatusOK, map[string]any{"checks": m.m.CheckMigration(ctx, req)})
}

// start is POST /api/database/migration.
func (m migrationHandlers) start(w http.ResponseWriter, r *http.Request) {
	if !m.available(w) {
		return
	}
	var req dbmigrate.Request
	if !decodeBody(w, r, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	checks, err := m.m.StartMigration(ctx, req, m.who(r))
	switch {
	case errors.Is(err, ErrMigrationBusy):
		writeJSONErrorCode(w, http.StatusConflict, err.Error(), codeMigrationBusy)
	case errors.Is(err, dbmigrate.ErrChecksFailed):
		writeJSONBody(w, http.StatusConflict, map[string]any{"error": err.Error(), "code": codeMigrationChecksFailed, "checks": checks})
	case err != nil:
		writeInternal(w)
	default:
		writeJSONBody(w, http.StatusAccepted, m.m.MigrationStatus())
	}
}

// cancel is POST /api/database/migration/cancel.
func (m migrationHandlers) cancel(w http.ResponseWriter, r *http.Request) {
	if !m.available(w) {
		return
	}
	if err := m.m.CancelMigration(r.Context(), m.who(r)); err != nil {
		writeInternal(w)
		return
	}
	writeJSONBody(w, http.StatusOK, m.m.MigrationStatus())
}

// prepare is POST /api/database/migration/switch.
func (m migrationHandlers) prepare(w http.ResponseWriter, r *http.Request) {
	if !m.available(w) {
		return
	}
	if _, err := m.m.PrepareSwitch(r.Context(), m.who(r)); err != nil {
		if errors.Is(err, ErrMigrationNotVerified) {
			writeJSONErrorCode(w, http.StatusConflict, err.Error(), codeMigrationNotVerified)
			return
		}
		writeInternal(w)
		return
	}
	writeJSONBody(w, http.StatusOK, m.m.MigrationStatus())
}

// maintenanceGuard refuses the requests that change something while the hub
// moves its database: everything under /api/ but GET, HEAD and OPTIONS, the
// move's own routes, signing out and the proof of the password (which the
// switch asks for).
func maintenanceGuard(on func() bool, next http.Handler) http.Handler {
	if on == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if on() && changes(r) {
			w.Header().Set("Retry-After", "30")
			writeJSONErrorCode(w, http.StatusServiceUnavailable, "the hub is in maintenance while it moves its database: changes are refused until it is done", codeMaintenance)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func changes(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	p := r.URL.Path
	return strings.HasPrefix(p, "/api/") &&
		!strings.HasPrefix(p, "/api/database/migration") &&
		p != "/api/auth/logout" && p != "/api/account/reauth"
}

// demotedGuard refuses all write requests under /api/ while another hub holds
// the PostgreSQL active-hub lock (#1043, NODE-2). Read-only endpoints stay
// available so status can still be inspected.
func demotedGuard(on func() bool, next http.Handler) http.Handler {
	if on == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if on() && demotedChanges(r) {
			w.Header().Set("Retry-After", "30")
			writeJSONErrorCode(w, http.StatusServiceUnavailable, "another hub holds the active-hub lock of this database: this hub is read-only and refuses changes", codeHubDemoted)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func demotedChanges(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return strings.HasPrefix(r.URL.Path, "/api/")
}
