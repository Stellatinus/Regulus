package hub

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
)

// dbWatchInterval is how often the hub checks that the database answers.
const dbWatchInterval = 15 * time.Second

// dbHealth remembers whether the database answered the last time it was asked,
// so the problem can be shown (regulus status, the console) and logged once
// when it starts and once when it ends, not at every check.
type dbHealth struct {
	mu      sync.Mutex
	problem string
	// first is closed when the first check of watchDatabase has recorded its
	// result; it is made on first use.
	first chan struct{}
	// lost is set when another hub took over the database (#344); it goes
	// away when this hub holds the lock again (#356), whatever the pings say.
	lost string
}

// firstChecked returns a channel that is closed once the first check of
// watchDatabase has recorded its result. It is never closed when the hub does
// not watch its database (SQLite). A test that injects a state with set waits
// for it, so the first check cannot overwrite what it injected.
func (d *dbHealth) firstChecked() <-chan struct{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.first == nil {
		d.first = make(chan struct{})
	}
	return d.first
}

func (d *dbHealth) markFirstChecked() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.first == nil {
		d.first = make(chan struct{})
	}
	select {
	case <-d.first:
	default:
		close(d.first)
	}
}

func (d *dbHealth) setLost(p string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.lost = p
}

func (d *dbHealth) set(p string) (changed bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	changed = d.problem != p
	d.problem = p
	return changed
}

func (d *dbHealth) get() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.lost != "" {
		return d.lost
	}
	return d.problem
}

// checkDatabase pings the database once and records the result. database/sql
// opens a new connection by itself after PostgreSQL restarts, so the hub keeps
// running and recovers without a restart; this only reports it.
func (h *Hub) checkDatabase(ctx context.Context) {
	pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	problem := ""
	began := time.Now()
	if err := h.db.PingContext(pctx); err != nil {
		problem = storage.Explain(err)
	} else {
		h.stats.dbRead(time.Since(began))
	}
	if problem == "" {
		h.checkActiveLock(pctx)
	}
	if !h.dbState.set(problem) {
		return
	}
	if problem != "" {
		h.log.Error("database is not answering", "backend", h.cfg.Storage().Describe(), "problem", problem)
	} else {
		h.log.Info("database answers again", "backend", h.cfg.Storage().Describe())
	}
}

// checkActiveLock makes sure this hub still holds the "active hub" lock of the
// PostgreSQL database (#344). The lock lives as long as one database session;
// when PostgreSQL ends that session the hub takes the lock again. If another
// hub already holds it, two hubs are running on one database: this one logs
// loudly and stops the timers that must run in one place only (update checks,
// automatic rollouts) until it is restarted.
func (h *Hub) checkActiveLock(ctx context.Context) {
	if h.demoted.Load() {
		return
	}
	retaken, err := h.store.EnsureActive(ctx)
	switch {
	case err == nil && retaken:
		h.log.Warn("the database session that holds the active-hub lock was lost; the lock was taken again", "backend", h.cfg.Storage().Describe())
	case errors.Is(err, storage.ErrHubActive):
		if h.demote() {
			h.log.Error("another hub holds the active-hub lock of this database; this hub stopped its update and rollout timers and refuses changes until it is restarted", "backend", h.cfg.Storage().Describe())
		}
	case err != nil && ctx.Err() == nil:
		h.log.Warn("checking the active-hub lock", "err", storage.Explain(err))
	}
}

// demote stops the timers of a hub that no longer holds the active-hub lock
// and records the problem, which regulus status and the console show. It
// reports whether this call did it, so the log says it once. A demoted hub
// stays read-only and never promotes itself again (#1043, NODE-2).
func (h *Hub) demote() bool {
	if h.demoted.Swap(true) {
		return false
	}
	h.dbState.setLost("another hub took over this database: this hub stopped its update and rollout timers and refuses changes until it is restarted")
	h.timersMu.Lock()
	stop := h.stopTimers
	h.timersRunning = false
	h.timersMu.Unlock()
	if stop != nil {
		stop()
	}
	go h.alertLockLost() // said at once, by the hub that lost it (#404)
	return true
}

// watchDatabase checks the database until ctx ends, once at the start and
// then every dbWatchInterval. Only a remote database can go away, so SQLite is
// not polled. The local status socket reports what this records instead of
// pinging itself (#313).
func (h *Hub) watchDatabase(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	if !h.cfg.Storage().IsPostgres() {
		close(done)
		return done
	}
	go func() {
		defer close(done)
		t := time.NewTicker(dbWatchInterval)
		defer t.Stop()
		h.checkDatabase(ctx)
		h.dbState.markFirstChecked()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				h.checkDatabase(ctx)
			}
		}
	}()
	return done
}
