package hub

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/CodexCircle/Regulus/internal/storage"
)

func openTestReplicatedDB(t *testing.T, _ string) *sql.DB {
	t.Helper()
	db, err := storage.OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestPlannedSwitchSuccessAndMeasuredFreeze(t *testing.T) {
	t.Parallel()
	srcDB := openTestReplicatedDB(t, "old-hub")
	dstDB := openTestReplicatedDB(t, "new-hub")

	if _, err := srcDB.Exec(`INSERT INTO settings (key, value) VALUES ('site_name', 'Alpha')`); err != nil {
		t.Fatal(err)
	}

	var quiescing atomic.Bool
	var oldTerm atomic.Uint64
	oldTerm.Store(4)
	var newTerm atomic.Uint64
	newTerm.Store(4)
	var oldFenced atomic.Bool
	var oldRole string
	var announcedTerm uint64

	// Wire real maintenanceGuard to verify writes return 503 maintenance while reads return 200.
	guard := maintenanceGuard(quiescing.Load, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	coord := NewPlannedSwitchCoordinator(fillSwitchHooks(PlannedSwitchHooks{
		CurrentTerm: func() uint64 { return oldTerm.Load() },
		TargetHubID: func() string { return "hub-2" },
		PreSync: func(ctx context.Context) error {
			// Copy initial state to dstDB while old hub stays live.
			_, err := dstDB.Exec(`INSERT OR REPLACE INTO settings (key, value) VALUES ('site_name', 'Alpha')`)
			return err
		},
		BeginQuiesce: func(ctx context.Context, deadline time.Time) error {
			quiescing.Store(true)
			// Verify writes are rejected with 503 maintenance while reads succeed.
			wWrite := httptest.NewRecorder()
			guard.ServeHTTP(wWrite, httptest.NewRequest(http.MethodPost, "/api/settings", bytes.NewBufferString(`{}`)))
			if wWrite.Code != http.StatusServiceUnavailable {
				return errors.New("expected 503 maintenance during quiesce write")
			}
			wRead := httptest.NewRecorder()
			guard.ServeHTTP(wRead, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
			if wRead.Code != http.StatusOK {
				return errors.New("expected 200 for read during quiesce")
			}
			return nil
		},
		EndQuiesce: func(ctx context.Context) error {
			quiescing.Store(false)
			return nil
		},
		FinalDelta: func(ctx context.Context) (int64, error) {
			if _, err := srcDB.Exec(`INSERT OR REPLACE INTO settings (key, value) VALUES ('final_key', 'Beta')`); err != nil {
				return 0, err
			}
			if _, err := dstDB.Exec(`INSERT OR REPLACE INTO settings (key, value) VALUES ('final_key', 'Beta')`); err != nil {
				return 0, err
			}
			return 42, nil
		},
		VerifyChecksums: func(ctx context.Context, seq int64) (bool, string, error) {
			_, s1, err := storage.ReadReplicatedChecksums(ctx, srcDB, "sqlite")
			if err != nil {
				return false, "", err
			}
			_, s2, err := storage.ReadReplicatedChecksums(ctx, dstDB, "sqlite")
			if err != nil {
				return false, "", err
			}
			return slices.Equal(s1, s2), "compared", nil
		},
		RaiseTermAndActivate: func(ctx context.Context, term uint64) error {
			newTerm.Store(term)
			return nil
		},
		AnnounceSwitch: func(ctx context.Context, term uint64, hubID string) error {
			announcedTerm = term
			return nil
		},
		FenceOldHub: func(ctx context.Context, term uint64, until time.Time, targetRole string) error {
			oldFenced.Store(true)
			oldRole = targetRole
			return nil
		},
	}))

	res, err := coord.Execute(context.Background(), "admin", PlannedSwitchConfig{
		QuiesceWindow:     2 * time.Second,
		RollbackRetention: 24 * time.Hour,
		OldHubRole:        OldHubRoleAgent,
	})
	if err != nil {
		t.Fatalf("planned switch failed: %v", err)
	}
	if res.Phase != PhaseFinalized || !res.TermRaised || res.OldTerm != 4 || res.NewTerm != 5 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if !oldFenced.Load() || oldRole != OldHubRoleAgent || announcedTerm != 5 || newTerm.Load() != 5 {
		t.Fatalf("post-switch state invalid: fenced=%v role=%q announced=%d newTerm=%d", oldFenced.Load(), oldRole, announcedTerm, newTerm.Load())
	}
	if !res.OldHubDataRetained || res.RollbackUntil.IsZero() {
		t.Fatalf("expected old hub data retained with rollback window, got %+v", res)
	}
	if quiescing.Load() {
		t.Fatal("quiesce should be cleared after switch")
	}
	t.Logf("measured write freeze: %s (%d ms)", res.WriteFreeze, res.WriteFreezeMS)
}

func TestPlannedSwitchAbortsCleanlyAtEachPhase(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		wantPhase string
		cfg       PlannedSwitchConfig
		hooks     func(quiescing *atomic.Bool, term *atomic.Uint64) PlannedSwitchHooks
	}{
		{
			name:      "pre_sync_failure",
			wantPhase: PhasePreSync,
			cfg:       PlannedSwitchConfig{OldHubRole: OldHubRoleRedundant},
			hooks: func(q *atomic.Bool, term *atomic.Uint64) PlannedSwitchHooks {
				return PlannedSwitchHooks{
					CurrentTerm: func() uint64 { return term.Load() },
					PreSync:     func(context.Context) error { return errors.New("snapshot stream broken") },
				}
			},
		},
		{
			name:      "quiesce_window_exceeded",
			wantPhase: PhaseQuiesce,
			cfg:       PlannedSwitchConfig{QuiesceWindow: 15 * time.Millisecond, OldHubRole: OldHubRoleRedundant},
			hooks: func(q *atomic.Bool, term *atomic.Uint64) PlannedSwitchHooks {
				return PlannedSwitchHooks{
					CurrentTerm:  func() uint64 { return term.Load() },
					BeginQuiesce: func(context.Context, time.Time) error { q.Store(true); return nil },
					EndQuiesce:   func(context.Context) error { q.Store(false); return nil },
					FinalDelta: func(ctx context.Context) (int64, error) {
						time.Sleep(40 * time.Millisecond)
						return 0, nil
					},
				}
			},
		},
		{
			name:      "checksum_mismatch",
			wantPhase: PhaseFinalDelta,
			cfg:       PlannedSwitchConfig{OldHubRole: OldHubRoleRedundant},
			hooks: func(q *atomic.Bool, term *atomic.Uint64) PlannedSwitchHooks {
				return PlannedSwitchHooks{
					CurrentTerm:     func() uint64 { return term.Load() },
					BeginQuiesce:    func(context.Context, time.Time) error { q.Store(true); return nil },
					EndQuiesce:      func(context.Context) error { q.Store(false); return nil },
					FinalDelta:      func(context.Context) (int64, error) { return 10, nil },
					VerifyChecksums: func(context.Context, int64) (bool, string, error) { return false, "users table differs", nil },
				}
			},
		},
		{
			name:      "raise_term_crash",
			wantPhase: PhaseSwitch,
			cfg:       PlannedSwitchConfig{OldHubRole: OldHubRoleRedundant},
			hooks: func(q *atomic.Bool, term *atomic.Uint64) PlannedSwitchHooks {
				return PlannedSwitchHooks{
					CurrentTerm:          func() uint64 { return term.Load() },
					BeginQuiesce:         func(context.Context, time.Time) error { q.Store(true); return nil },
					EndQuiesce:           func(context.Context) error { q.Store(false); return nil },
					FinalDelta:           func(context.Context) (int64, error) { return 10, nil },
					VerifyChecksums:      func(context.Context, int64) (bool, string, error) { return true, "", nil },
					RaiseTermAndActivate: func(context.Context, uint64) error { return fmt.Errorf("%w: new hub crashed", ErrTermNotRaised) },
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var quiescing atomic.Bool
			var term atomic.Uint64
			term.Store(3)

			coord := NewPlannedSwitchCoordinator(fillSwitchHooks(tc.hooks(&quiescing, &term)))
			res, err := coord.Execute(context.Background(), "admin", tc.cfg)
			if err == nil {
				t.Fatal("expected abort error")
			}
			if res.Phase != PhaseAborted || res.AbortedPhase != tc.wantPhase || res.TermRaised {
				t.Fatalf("unexpected abort result: %+v", res)
			}
			if quiescing.Load() {
				t.Fatal("quiesce must be exited after abort")
			}
			if term.Load() != 3 {
				t.Fatalf("term changed on abort: got %d want 3", term.Load())
			}
		})
	}
}

func TestPlannedSwitchPostTermFailureKeepsOldHubFenced(t *testing.T) {
	t.Parallel()
	var oldFenced atomic.Bool
	var quiescing atomic.Bool
	coord := NewPlannedSwitchCoordinator(fillSwitchHooks(PlannedSwitchHooks{
		CurrentTerm:          func() uint64 { return 7 },
		BeginQuiesce:         func(context.Context, time.Time) error { quiescing.Store(true); return nil },
		EndQuiesce:           func(context.Context) error { quiescing.Store(false); return nil },
		RaiseTermAndActivate: func(context.Context, uint64) error { return nil },
		AnnounceSwitch:       func(context.Context, uint64, string) error { return errors.New("old hub crashed during announce") },
		FenceOldHub: func(context.Context, uint64, time.Time, string) error {
			oldFenced.Store(true)
			return nil
		},
	}))

	res, err := coord.Execute(context.Background(), "admin", PlannedSwitchConfig{OldHubRole: OldHubRoleRedundant})
	if err == nil {
		t.Fatal("expected post-term warning error")
	}
	if !res.TermRaised || res.NewTerm != 8 || !oldFenced.Load() || quiescing.Load() {
		t.Fatalf("after term is raised, old hub must stay fenced and switch must not roll back: %+v", res)
	}
}

func TestPlannedSwitchHTTPAPI(t *testing.T) {
	t.Parallel()
	coord := NewPlannedSwitchCoordinator(fillSwitchHooks(PlannedSwitchHooks{}))
	wiped := false
	api := plannedSwitchAPI{
		coord: coord,
		confirmWipe: func(_ context.Context, _ string) error {
			wiped = true
			return nil
		},
	}

	req := httptest.NewRequest(http.MethodPost, "/api/failover/planned-switch", bytes.NewBufferString(`{"old_hub_role":"agent"}`))
	rec := httptest.NewRecorder()
	api.start(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST planned-switch = %d: %s", rec.Code, rec.Body.String())
	}
	var res PlannedSwitchResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.NewTerm != 2 {
		t.Fatalf("unexpected response: %s err=%v", rec.Body.String(), err)
	}

	wReq := httptest.NewRequest(http.MethodPost, "/api/failover/planned-switch/confirm-wipe", bytes.NewBufferString(`{"confirm":"wipe"}`))
	wRec := httptest.NewRecorder()
	api.wipe(wRec, wReq)
	if wRec.Code != http.StatusOK || !wiped {
		t.Fatalf("POST confirm-wipe = %d wiped=%v body=%s", wRec.Code, wiped, wRec.Body.String())
	}
}

// fillSwitchHooks gives every hook a test does not care about a no-op that
// succeeds: the coordinator refuses to start with one missing.
func fillSwitchHooks(h PlannedSwitchHooks) PlannedSwitchHooks {
	if h.CurrentTerm == nil {
		h.CurrentTerm = func() uint64 { return 1 }
	}
	if h.TargetHubID == nil {
		h.TargetHubID = func() string { return "hub-2" }
	}
	if h.PreSync == nil {
		h.PreSync = func(context.Context) error { return nil }
	}
	if h.BeginQuiesce == nil {
		h.BeginQuiesce = func(context.Context, time.Time) error { return nil }
	}
	if h.EndQuiesce == nil {
		h.EndQuiesce = func(context.Context) error { return nil }
	}
	if h.FinalDelta == nil {
		h.FinalDelta = func(context.Context) (int64, error) { return 1, nil }
	}
	if h.VerifyChecksums == nil {
		h.VerifyChecksums = func(context.Context, int64) (bool, string, error) { return true, "", nil }
	}
	if h.RaiseTermAndActivate == nil {
		h.RaiseTermAndActivate = func(context.Context, uint64) error { return nil }
	}
	if h.AnnounceSwitch == nil {
		h.AnnounceSwitch = func(context.Context, uint64, string) error { return nil }
	}
	if h.FenceOldHub == nil {
		h.FenceOldHub = func(context.Context, uint64, time.Time, string) error { return nil }
	}
	if h.OnAudit == nil {
		h.OnAudit = func(context.Context, string, string, string, string) {}
	}
	return h
}

func TestPlannedSwitchRefusesWithAHookMissing(t *testing.T) {
	t.Parallel()
	h := fillSwitchHooks(PlannedSwitchHooks{PreSync: func(context.Context) error {
		t.Fatal("nothing may run without every hook")
		return nil
	}})
	h.VerifyChecksums = nil
	if _, err := NewPlannedSwitchCoordinator(h).Execute(context.Background(), "admin", PlannedSwitchConfig{}); !errors.Is(err, errPlannedSwitchNotWired) {
		t.Fatalf("err = %v", err)
	}
}

func TestPlannedSwitchRefusesAnotherTarget(t *testing.T) {
	t.Parallel()
	coord := NewPlannedSwitchCoordinator(fillSwitchHooks(PlannedSwitchHooks{}))
	if _, err := coord.Execute(context.Background(), "admin", PlannedSwitchConfig{TargetHubID: "intruder"}); !errors.Is(err, errPlannedSwitchRefused) {
		t.Fatalf("err = %v", err)
	}
}

func TestPlannedSwitchUnknownOutcomeKeepsWritesHeld(t *testing.T) {
	t.Parallel()
	var quiescing, fenced, announced atomic.Bool
	coord := NewPlannedSwitchCoordinator(fillSwitchHooks(PlannedSwitchHooks{
		BeginQuiesce:         func(context.Context, time.Time) error { quiescing.Store(true); return nil },
		EndQuiesce:           func(context.Context) error { quiescing.Store(false); return nil },
		RaiseTermAndActivate: func(context.Context, uint64) error { return errors.New("connection lost") },
		AnnounceSwitch:       func(context.Context, uint64, string) error { announced.Store(true); return nil },
		FenceOldHub: func(context.Context, uint64, time.Time, string) error {
			fenced.Store(true)
			return nil
		},
	}))
	res, err := coord.Execute(context.Background(), "admin", PlannedSwitchConfig{})
	if err == nil || !res.OutcomeUnknown || res.TermRaised || !res.WritesHeld {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	if !quiescing.Load() || !fenced.Load() || announced.Load() {
		t.Fatalf("quiescing=%v fenced=%v announced=%v", quiescing.Load(), fenced.Load(), announced.Load())
	}
	if _, err := coord.Execute(context.Background(), "admin", PlannedSwitchConfig{}); !errors.Is(err, errPlannedSwitchRefused) {
		t.Fatalf("a second switch: err = %v", err)
	}
}

func TestPlannedSwitchFailedFenceKeepsWritesHeld(t *testing.T) {
	t.Parallel()
	var quiescing atomic.Bool
	coord := NewPlannedSwitchCoordinator(fillSwitchHooks(PlannedSwitchHooks{
		BeginQuiesce: func(context.Context, time.Time) error { quiescing.Store(true); return nil },
		EndQuiesce:   func(context.Context) error { quiescing.Store(false); return nil },
		FenceOldHub: func(context.Context, uint64, time.Time, string) error {
			return errors.New("disk full")
		},
	}))
	res, err := coord.Execute(context.Background(), "admin", PlannedSwitchConfig{})
	if err == nil || !res.TermRaised || !res.WritesHeld || !quiescing.Load() {
		t.Fatalf("res = %+v err = %v quiescing = %v", res, err, quiescing.Load())
	}
}

func TestPlannedSwitchFencesWhenTheCallerGoesAway(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	var fenceCtxErr error
	coord := NewPlannedSwitchCoordinator(fillSwitchHooks(PlannedSwitchHooks{
		RaiseTermAndActivate: func(context.Context, uint64) error { cancel(); return nil },
		FenceOldHub: func(c context.Context, _ uint64, _ time.Time, _ string) error {
			fenceCtxErr = c.Err()
			return nil
		},
	}))
	if _, err := coord.Execute(ctx, "admin", PlannedSwitchConfig{}); err != nil || fenceCtxErr != nil {
		t.Fatalf("err = %v, fence context = %v", err, fenceCtxErr)
	}
}

func TestPlannedSwitchWipeNeedsConfirmation(t *testing.T) {
	t.Parallel()
	api := plannedSwitchAPI{
		coord: NewPlannedSwitchCoordinator(fillSwitchHooks(PlannedSwitchHooks{})),
		confirmWipe: func(context.Context, string) error {
			t.Fatal("wiped without confirmation")
			return nil
		},
	}
	rec := httptest.NewRecorder()
	api.wipe(rec, httptest.NewRequest(http.MethodPost, "/api/failover/planned-switch/confirm-wipe", strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
}
