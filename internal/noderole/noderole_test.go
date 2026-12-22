package noderole

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRoleTableCapabilities(t *testing.T) {
	cases := []struct {
		role    Role
		pureHub bool
		want    RoleCaps
	}{
		{RoleAgent, false, RoleCaps{MayHostWorkloads: true}},
		{RoleAgent, true, RoleCaps{MayHostWorkloads: true}}, // pure_hub ignored on non-hub role
		{RoleHub, false, RoleCaps{ServesAgents: true, WritesState: true, MayHostWorkloads: true}},
		{RoleHub, true, RoleCaps{ServesAgents: true, WritesState: true, MayHostWorkloads: false}},
		{RoleHubRedundant, false, RoleCaps{ReplicatesFrom: true, MayHostWorkloads: true}},
		{RoleHubRedundant, true, RoleCaps{ReplicatesFrom: true, MayHostWorkloads: false}},
	}
	for _, tc := range cases {
		got, ok := EffectiveCaps(tc.role, tc.pureHub)
		if !ok {
			t.Fatalf("role %q not known", tc.role)
		}
		if got != tc.want {
			t.Errorf("EffectiveCaps(%s, pure=%v) = %+v, want %+v", tc.role, tc.pureHub, got, tc.want)
		}
	}
	if _, ok := Capabilities(Role("unknown")); ok {
		t.Error("expected unknown role to return ok=false")
	}
}

func TestTransitionTable(t *testing.T) {
	cand := &Candidate{
		TokenHash:   "sha256:abc",
		RequestedAt: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC),
		ExpiresAt:   time.Date(2026, 12, 21, 16, 0, 0, 0, time.UTC),
	}

	cases := []struct {
		name     string
		cur      State
		req      TransitionRequest
		wantErr  error
		wantCode string
		check    func(t *testing.T, next State)
	}{
		{
			name: "T1 legal agent to candidate",
			cur:  State{Role: RoleAgent, Term: 1},
			req:  TransitionRequest{Transition: T1, Term: 1, Candidate: cand},
			check: func(t *testing.T, n State) {
				if n.Role != RoleAgent || n.Candidate == nil || n.Candidate.TokenHash != cand.TokenHash {
					t.Fatalf("unexpected state: %+v", n)
				}
			},
		},
		{
			name:     "T1 refused on hub",
			cur:      State{Role: RoleHub, Term: 1},
			req:      TransitionRequest{Transition: T1, Term: 1, Candidate: cand},
			wantErr:  ErrCandidateNotAllowed,
			wantCode: "role_candidate_not_allowed",
		},
		{
			name:     "T1 refused when candidate pending",
			cur:      State{Role: RoleAgent, Term: 1, Candidate: cand},
			req:      TransitionRequest{Transition: T1, Term: 1, Candidate: cand},
			wantErr:  ErrCandidatePending,
			wantCode: "role_candidate_pending",
		},
		{
			name: "T2 legal cancel candidate",
			cur:  State{Role: RoleAgent, Term: 1, Candidate: cand},
			req:  TransitionRequest{Transition: T2, Term: 1},
			check: func(t *testing.T, n State) {
				if n.Candidate != nil {
					t.Fatalf("expected candidate cleared: %+v", n)
				}
			},
		},
		{
			name:     "T2 refused without candidate",
			cur:      State{Role: RoleAgent, Term: 1},
			req:      TransitionRequest{Transition: T2, Term: 1},
			wantErr:  ErrNoCandidatePending,
			wantCode: "role_no_candidate_pending",
		},
		{
			name: "T3 legal candidate to hub-redundant",
			cur:  State{Role: RoleAgent, Term: 2, Candidate: cand},
			req:  TransitionRequest{Transition: T3, Term: 2, HasPeerHub: true, PeerPureHub: true, PureHub: true},
			check: func(t *testing.T, n State) {
				if n.Role != RoleHubRedundant || !n.PureHub || n.Candidate != nil {
					t.Fatalf("unexpected state: %+v", n)
				}
			},
		},
		{
			name:     "T3 refused non-pure redundant for pure hub",
			cur:      State{Role: RoleAgent, Term: 2, Candidate: cand},
			req:      TransitionRequest{Transition: T3, Term: 2, HasPeerHub: true, PeerPureHub: true, PureHub: false},
			wantErr:  ErrPureHubMismatch,
			wantCode: "role_pure_hub_mismatch",
		},
		{
			name: "T4 legal candidate to hub raises term",
			cur:  State{Role: RoleAgent, Term: 2, Candidate: cand},
			req:  TransitionRequest{Transition: T4, Term: 3},
			check: func(t *testing.T, n State) {
				if n.Role != RoleHub || n.Term != 3 || n.Candidate != nil {
					t.Fatalf("unexpected state: %+v", n)
				}
			},
		},
		{
			name:     "T4 refused without raising term",
			cur:      State{Role: RoleAgent, Term: 2, Candidate: cand},
			req:      TransitionRequest{Transition: T4, Term: 2},
			wantErr:  ErrTermNotRaised,
			wantCode: "role_term_not_raised",
		},
		{
			name: "T5 legal hub to hub-redundant",
			cur:  State{Role: RoleHub, Term: 2},
			req:  TransitionRequest{Transition: T5, Term: 3},
			check: func(t *testing.T, n State) {
				if n.Role != RoleHubRedundant || n.Term != 3 {
					t.Fatalf("unexpected state: %+v", n)
				}
			},
		},
		{
			name: "T6 legal hub to agent when another hub exists",
			cur:  State{Role: RoleHub, Term: 2},
			req:  TransitionRequest{Transition: T6, Term: 3, LastActiveHub: false},
			check: func(t *testing.T, n State) {
				if n.Role != RoleAgent || n.PureHub {
					t.Fatalf("unexpected state: %+v", n)
				}
			},
		},
		{
			name:     "T6 refused for last active hub",
			cur:      State{Role: RoleHub, Term: 2},
			req:      TransitionRequest{Transition: T6, Term: 2, LastActiveHub: true},
			wantErr:  ErrLastActiveHub,
			wantCode: "role_last_active_hub",
		},
		{
			name: "T7 legal failover hub-redundant to hub raises term",
			cur:  State{Role: RoleHubRedundant, Term: 2},
			req:  TransitionRequest{Transition: T7, Term: 3},
			check: func(t *testing.T, n State) {
				if n.Role != RoleHub || n.Term != 3 {
					t.Fatalf("unexpected state: %+v", n)
				}
			},
		},
		{
			name:     "T7 refused without raising term",
			cur:      State{Role: RoleHubRedundant, Term: 2},
			req:      TransitionRequest{Transition: T7, Term: 2},
			wantErr:  ErrTermNotRaised,
			wantCode: "role_term_not_raised",
		},
		{
			name: "T8 legal hub-redundant to agent when replication stopped",
			cur:  State{Role: RoleHubRedundant, Term: 2, PureHub: true},
			req:  TransitionRequest{Transition: T8, Term: 2, ReplicationStopped: true},
			check: func(t *testing.T, n State) {
				if n.Role != RoleAgent || n.PureHub {
					t.Fatalf("unexpected state: %+v", n)
				}
			},
		},
		{
			name:     "T8 refused while replication active",
			cur:      State{Role: RoleHubRedundant, Term: 2},
			req:      TransitionRequest{Transition: T8, Term: 2, ReplicationStopped: false},
			wantErr:  ErrReplicationActive,
			wantCode: "role_replication_active",
		},
		{
			name: "T9 old hub stops writing on higher term",
			cur:  State{Role: RoleHub, Term: 2},
			req:  TransitionRequest{Transition: T9, Term: 5},
			check: func(t *testing.T, n State) {
				if n.Role != RoleHub || !n.ReadOnly || n.Term != 5 {
					t.Fatalf("unexpected state: %+v", n)
				}
			},
		},
		{
			name:     "stale term always refused",
			cur:      State{Role: RoleHub, Term: 5},
			req:      TransitionRequest{Transition: T10, Term: 4, PureHub: true},
			wantErr:  ErrStaleTerm,
			wantCode: "role_stale_term",
		},
		{
			name:     "T10 refused on agent",
			cur:      State{Role: RoleAgent, Term: 1},
			req:      TransitionRequest{Transition: T10, Term: 1, PureHub: true},
			wantErr:  ErrPureHubNotAllowed,
			wantCode: "role_pure_hub_not_allowed",
		},
		{
			name:     "T10 refused when workloads exist",
			cur:      State{Role: RoleHub, Term: 1, PureHub: false},
			req:      TransitionRequest{Transition: T10, Term: 1, PureHub: true, HasWorkloads: true},
			wantErr:  ErrHasWorkloads,
			wantCode: "role_has_workloads",
		},
		{
			name:     "T10 refused when redundant hub is not pure",
			cur:      State{Role: RoleHub, Term: 1, PureHub: false},
			req:      TransitionRequest{Transition: T10, Term: 1, PureHub: true, HasPeerHub: true, PeerPureHub: false},
			wantErr:  ErrPureHubMismatch,
			wantCode: "role_pure_hub_mismatch",
		},
		{
			name: "T10 legal pure_hub on to off",
			cur:  State{Role: RoleHub, Term: 1, PureHub: true},
			req:  TransitionRequest{Transition: T10, Term: 1, PureHub: false},
			check: func(t *testing.T, n State) {
				if n.PureHub {
					t.Fatalf("expected pure_hub false: %+v", n)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			next, err := CheckTransition(tc.cur, tc.req)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("got err %v, want %v", err, tc.wantErr)
				}
				var re *Error
				if !errors.As(err, &re) || re.Code != tc.wantCode {
					t.Fatalf("got error code %v, want %q", err, tc.wantCode)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.check != nil {
				tc.check(t, next)
			}
		})
	}
}

func TestStoreJournalAndCrashRecovery(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)

	initial := State{Role: RoleHubRedundant, Term: 2, Hubs: []HubEndpoint{{ID: "hub-1", Address: "hub1.local:8443"}}}
	if err := store.Save(initial); err != nil {
		t.Fatalf("save initial: %v", err)
	}

	// Crash before commit (prepare fails): state stays hub-redundant, journal cleared.
	_, err := store.ApplyTransition(TransitionRequest{Transition: T7, Term: 3}, TransitionHooks{
		Prepare: func(cur, next State) error { return errors.New("simulated crash") },
	})
	if err == nil {
		t.Fatal("expected prepare error")
	}
	got, ok, err := store.Load()
	if err != nil || !ok {
		t.Fatalf("load after failed prepare: ok=%v err=%v", ok, err)
	}
	if got.Role != RoleHubRedundant || got.Term != 2 || got.Journal != nil {
		t.Fatalf("expected rollback to old state, got %+v", got)
	}

	// Simulate leftover step=prepare journal on disk after a hard crash.
	crashedPrep := initial.Clone()
	crashedPrep.Journal = &JournalEntry{Transition: T7, From: RoleHubRedundant, To: RoleHub, Term: 3, Step: StepPrepare}
	if err := store.Save(crashedPrep); err != nil {
		t.Fatalf("save crashed prepare: %v", err)
	}
	rec, action, err := store.Recover(nil)
	if err != nil || action != RecoveryRolledBack {
		t.Fatalf("recover prepare: action=%s err=%v", action, err)
	}
	if rec.Role != RoleHubRedundant || rec.Journal != nil {
		t.Fatalf("unexpected recovered state: %+v", rec)
	}

	// Simulate crash during announce: commit already happened, Recover retries announce and completes.
	announced := false
	_, err = store.ApplyTransition(TransitionRequest{Transition: T7, Term: 3}, TransitionHooks{
		Announce: func(next State) error { return errors.New("network down") },
	})
	if err == nil {
		t.Fatal("expected announce error")
	}
	rec, action, err = store.Recover(func(st State) error {
		announced = st.Role == RoleHub && st.Term == 3
		return nil
	})
	if err != nil || action != RecoveryCompleted || !announced {
		t.Fatalf("recover announce: action=%s announced=%v err=%v", action, announced, err)
	}
	if rec.Role != RoleHub || rec.Term != 3 || rec.Journal != nil {
		t.Fatalf("unexpected final state: %+v", rec)
	}
}

func TestStoreIgnoresUnknownFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, StateFileName)
	raw := `{"schema_version":1,"role":"agent","term":4,"future_field":"ignored"}`
	if err := os.WriteFile(path, []byte(raw), 0o640); err != nil {
		t.Fatal(err)
	}
	st, ok, err := NewStore(dir).Load()
	if err != nil || !ok {
		t.Fatalf("load: ok=%v err=%v", ok, err)
	}
	if st.Role != RoleAgent || st.Term != 4 {
		t.Fatalf("unexpected state: %+v", st)
	}
}

func TestEnsureStateFileIdempotent(t *testing.T) {
	dir := t.TempDir()
	created, err := EnsureStateFile(dir)
	if err != nil || !created {
		t.Fatalf("first EnsureStateFile: created=%v err=%v", created, err)
	}
	if err := NewStore(dir).Save(State{Role: RoleHub, Term: 7}); err != nil {
		t.Fatal(err)
	}
	created, err = EnsureStateFile(dir)
	if err != nil || created {
		t.Fatalf("second EnsureStateFile must not overwrite: created=%v err=%v", created, err)
	}
	st, ok, err := NewStore(dir).Load()
	if err != nil || !ok || st.Role != RoleHub || st.Term != 7 {
		t.Fatalf("existing state changed: ok=%v st=%+v err=%v", ok, st, err)
	}
}
