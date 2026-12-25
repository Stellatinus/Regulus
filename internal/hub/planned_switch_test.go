package hub

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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

	coord := NewPlannedSwitchCoordinator(PlannedSwitchHooks{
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
			return len(s1) == len(s2), "matched", nil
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
	})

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
					RaiseTermAndActivate: func(context.Context, uint64) error { return errors.New("new hub crashed") },
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var quiescing atomic.Bool
			var term atomic.Uint64
			term.Store(3)

			coord := NewPlannedSwitchCoordinator(tc.hooks(&quiescing, &term))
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
	var oldFenced atomic.Bool
	var quiescing atomic.Bool
	coord := NewPlannedSwitchCoordinator(PlannedSwitchHooks{
		CurrentTerm:          func() uint64 { return 7 },
		BeginQuiesce:         func(context.Context, time.Time) error { quiescing.Store(true); return nil },
		EndQuiesce:           func(context.Context) error { quiescing.Store(false); return nil },
		RaiseTermAndActivate: func(context.Context, uint64) error { return nil },
		AnnounceSwitch:       func(context.Context, uint64, string) error { return errors.New("old hub crashed during announce") },
		FenceOldHub: func(context.Context, uint64, time.Time, string) error {
			oldFenced.Store(true)
			return nil
		},
	})

	res, err := coord.Execute(context.Background(), "admin", PlannedSwitchConfig{OldHubRole: OldHubRoleRedundant})
	if err == nil {
		t.Fatal("expected post-term warning error")
	}
	if !res.TermRaised || res.NewTerm != 8 || !oldFenced.Load() || quiescing.Load() {
		t.Fatalf("after term is raised, old hub must stay fenced and switch must not roll back: %+v", res)
	}
}

func TestPlannedSwitchHTTPAPI(t *testing.T) {
	coord := NewPlannedSwitchCoordinator(PlannedSwitchHooks{
		CurrentTerm: func() uint64 { return 1 },
		TargetHubID: func() string { return "hub-2" },
	})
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

	wReq := httptest.NewRequest(http.MethodPost, "/api/failover/planned-switch/confirm-wipe", bytes.NewBufferString(`{}`))
	wRec := httptest.NewRecorder()
	api.wipe(wRec, wReq)
	if wRec.Code != http.StatusOK || !wiped {
		t.Fatalf("POST confirm-wipe = %d wiped=%v body=%s", wRec.Code, wiped, wRec.Body.String())
	}
}
