package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
)

// Planned switch phases from decision 0109, section 4 (#1094).
const (
	PhaseIdle       = "idle"
	PhasePreSync    = "pre_sync"
	PhaseQuiesce    = "quiesce"
	PhaseFinalDelta = "final_delta"
	PhaseSwitch     = "switch"
	PhaseFinalized  = "finalized"
	PhaseAborted    = "aborted"
)

// Target roles for the old hub after a planned switch (0104 T5/T6, #1094).
const (
	OldHubRoleRedundant = "hub-redundant"
	OldHubRoleAgent     = "agent"
)

const (
	defaultQuiesceWindow     = 5 * time.Second
	maxQuiesceWindow         = 30 * time.Second
	defaultRollbackRetention = 24 * time.Hour
)

// PlannedSwitchConfig configures a mutually approved planned switch with data (#1094).
type PlannedSwitchConfig struct {
	QuiesceWindow     time.Duration `json:"quiesce_window,omitempty"`
	RollbackRetention time.Duration `json:"rollback_retention,omitempty"`
	OldHubRole        string        `json:"old_hub_role"`
	TargetHubID       string        `json:"target_hub_id,omitempty"`
}

func (c PlannedSwitchConfig) withDefaults() (PlannedSwitchConfig, error) {
	if c.QuiesceWindow <= 0 {
		c.QuiesceWindow = defaultQuiesceWindow
	}
	if c.QuiesceWindow > maxQuiesceWindow {
		c.QuiesceWindow = maxQuiesceWindow
	}
	if c.RollbackRetention <= 0 {
		c.RollbackRetention = defaultRollbackRetention
	}
	if c.OldHubRole == "" {
		c.OldHubRole = OldHubRoleRedundant
	}
	if c.OldHubRole != OldHubRoleRedundant && c.OldHubRole != OldHubRoleAgent {
		return c, fmt.Errorf("invalid old_hub_role %q: must be %q or %q", c.OldHubRole, OldHubRoleRedundant, OldHubRoleAgent)
	}
	return c, nil
}

// PlannedSwitchResult records the outcome of a planned switch, including the
// measured write-freeze window (ENG-2, #1094).
type PlannedSwitchResult struct {
	Phase               string        `json:"phase"`
	OldTerm             uint64        `json:"old_term"`
	NewTerm             uint64        `json:"new_term"`
	NewHubID            string        `json:"new_hub_id,omitempty"`
	OldHubRole          string        `json:"old_hub_role"`
	WriteFreeze         time.Duration `json:"write_freeze"`
	WriteFreezeMS       int64         `json:"write_freeze_ms"`
	RollbackUntil       time.Time     `json:"rollback_until,omitempty"`
	AbortedPhase        string        `json:"aborted_phase,omitempty"`
	AbortReason         string        `json:"abort_reason,omitempty"`
	OldHubDataRetained  bool          `json:"old_hub_data_retained"`
	TermRaised          bool          `json:"term_raised"`
	CompletedAt         time.Time     `json:"completed_at"`
}

// PlannedSwitchHooks supplies the concrete replication, quiesce, term-bump,
// announcement, and fencing operations for PlannedSwitchCoordinator.
type PlannedSwitchHooks struct {
	Now                  func() time.Time
	CurrentTerm          func() uint64
	TargetHubID          func() string
	PreSync              func(ctx context.Context) error
	BeginQuiesce         func(ctx context.Context, deadline time.Time) error
	EndQuiesce           func(ctx context.Context) error
	FinalDelta           func(ctx context.Context) (seq int64, err error)
	VerifyChecksums      func(ctx context.Context, seq int64) (match bool, detail string, err error)
	RaiseTermAndActivate func(ctx context.Context, newTerm uint64) error
	AnnounceSwitch       func(ctx context.Context, newTerm uint64, newHubID string) error
	FenceOldHub          func(ctx context.Context, newTerm uint64, rollbackUntil time.Time, targetRole string) error
	OnAudit              func(ctx context.Context, actor, event, target, detail string)
}

// PlannedSwitchCoordinator runs the five phases of decision 0109 section 4:
// pre-sync -> bounded quiesce -> final delta + checksum -> atomic term + 1 ->
// old hub role finalisation (#1094).
type PlannedSwitchCoordinator struct {
	hooks PlannedSwitchHooks

	mu     sync.Mutex
	active bool
	last   *PlannedSwitchResult
}

// NewPlannedSwitchCoordinator creates a coordinator with hooks.
func NewPlannedSwitchCoordinator(hooks PlannedSwitchHooks) *PlannedSwitchCoordinator {
	if hooks.Now == nil {
		hooks.Now = func() time.Time { return time.Now().UTC() }
	}
	return &PlannedSwitchCoordinator{hooks: hooks}
}

// Status returns the last planned switch result, if any.
func (c *PlannedSwitchCoordinator) Status() (PlannedSwitchResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last == nil {
		return PlannedSwitchResult{Phase: PhaseIdle}, false
	}
	return *c.last, true
}

// Execute runs the planned switch end to end. Any failure before
// RaiseTermAndActivate succeeds leaves quiesce and returns the old hub
// unchanged (ENG-5). Once RaiseTermAndActivate succeeds, the old hub stays
// fenced and available for cfg.RollbackRetention.
func (c *PlannedSwitchCoordinator) Execute(ctx context.Context, actor string, cfg PlannedSwitchConfig) (PlannedSwitchResult, error) {
	var err error
	cfg, err = cfg.withDefaults()
	if err != nil {
		return PlannedSwitchResult{}, err
	}

	c.mu.Lock()
	if c.active {
		c.mu.Unlock()
		return PlannedSwitchResult{}, errors.New("a planned switch is already in progress")
	}
	c.active = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.active = false
		c.mu.Unlock()
	}()

	oldTerm := uint64(0)
	if c.hooks.CurrentTerm != nil {
		oldTerm = c.hooks.CurrentTerm()
	}
	newHubID := cfg.TargetHubID
	if newHubID == "" && c.hooks.TargetHubID != nil {
		newHubID = c.hooks.TargetHubID()
	}
	c.audit(ctx, actor, "planned_switch_started", newHubID, fmt.Sprintf("old_term=%d old_hub_role=%s", oldTerm, cfg.OldHubRole))

	abort := func(phase string, cause error) (PlannedSwitchResult, error) {
		res := PlannedSwitchResult{
			Phase:        PhaseAborted,
			OldTerm:      oldTerm,
			NewTerm:      oldTerm,
			NewHubID:     newHubID,
			OldHubRole:   cfg.OldHubRole,
			AbortedPhase: phase,
			AbortReason:  cause.Error(),
			CompletedAt:  c.hooks.Now(),
		}
		c.saveResult(res)
		c.audit(ctx, actor, "planned_switch_aborted", newHubID, fmt.Sprintf("phase=%s old_term=%d", phase, oldTerm))
		return res, cause
	}

	// Phase 1: Pre-sync while old hub remains live.
	if c.hooks.PreSync != nil {
		if err := c.hooks.PreSync(ctx); err != nil {
			return abort(PhasePreSync, fmt.Errorf("pre-sync: %w", err))
		}
	}

	// Phase 2: Bounded quiesce (rejects writes with 503 maintenance; reads stay).
	freezeStart := c.hooks.Now()
	quiesceDeadline := freezeStart.Add(cfg.QuiesceWindow)
	if c.hooks.BeginQuiesce != nil {
		if err := c.hooks.BeginQuiesce(ctx, quiesceDeadline); err != nil {
			return abort(PhaseQuiesce, fmt.Errorf("begin quiesce: %w", err))
		}
	}
	endQuiesce := func() {
		if c.hooks.EndQuiesce != nil {
			_ = c.hooks.EndQuiesce(context.Background())
		}
	}

	quiesceCtx, cancelQuiesce := context.WithDeadline(ctx, quiesceDeadline)
	defer cancelQuiesce()

	// Phase 3: Final delta and per-table checksum verification.
	var seq int64
	if c.hooks.FinalDelta != nil {
		seq, err = c.hooks.FinalDelta(quiesceCtx)
		if err != nil {
			endQuiesce()
			return abort(PhaseFinalDelta, fmt.Errorf("final delta: %w", err))
		}
	}
	if c.hooks.VerifyChecksums != nil {
		ok, detail, err := c.hooks.VerifyChecksums(quiesceCtx, seq)
		if err != nil {
			endQuiesce()
			return abort(PhaseFinalDelta, fmt.Errorf("verify checksums: %w", err))
		}
		if !ok {
			endQuiesce()
			return abort(PhaseFinalDelta, fmt.Errorf("checksum mismatch at seq %d: %s", seq, detail))
		}
	}
	if err := quiesceCtx.Err(); err != nil {
		endQuiesce()
		return abort(PhaseQuiesce, fmt.Errorf("quiesce window exceeded: %w", err))
	}

	// Phase 4: Atomic term + 1 and activation on new hub.
	newTerm := oldTerm + 1
	if c.hooks.RaiseTermAndActivate != nil {
		if err := c.hooks.RaiseTermAndActivate(quiesceCtx, newTerm); err != nil {
			endQuiesce()
			return abort(PhaseSwitch, fmt.Errorf("raise term: %w", err))
		}
	}
	freeze := c.hooks.Now().Sub(freezeStart)
	if freeze < 0 {
		freeze = 0
	}

	// Term is now raised: old hub MUST stay fenced and available for RollbackRetention.
	rollbackUntil := c.hooks.Now().Add(cfg.RollbackRetention)
	var postWarnings []error
	if c.hooks.AnnounceSwitch != nil {
		if err := c.hooks.AnnounceSwitch(ctx, newTerm, newHubID); err != nil {
			postWarnings = append(postWarnings, fmt.Errorf("announce switch: %w", err))
		}
	}
	if c.hooks.FenceOldHub != nil {
		if err := c.hooks.FenceOldHub(ctx, newTerm, rollbackUntil, cfg.OldHubRole); err != nil {
			postWarnings = append(postWarnings, fmt.Errorf("fence old hub: %w", err))
		}
	}
	endQuiesce()

	res := PlannedSwitchResult{
		Phase:              PhaseFinalized,
		OldTerm:            oldTerm,
		NewTerm:            newTerm,
		NewHubID:           newHubID,
		OldHubRole:         cfg.OldHubRole,
		WriteFreeze:        freeze,
		WriteFreezeMS:      freeze.Milliseconds(),
		RollbackUntil:      rollbackUntil,
		OldHubDataRetained: true,
		TermRaised:         true,
		CompletedAt:        c.hooks.Now(),
	}
	if len(postWarnings) > 0 {
		res.AbortReason = errors.Join(postWarnings...).Error()
	}
	c.saveResult(res)
	c.audit(ctx, actor, "planned_switch_completed", newHubID, fmt.Sprintf("old_term=%d new_term=%d freeze_ms=%d old_hub_role=%s", oldTerm, newTerm, res.WriteFreezeMS, cfg.OldHubRole))
	return res, errors.Join(postWarnings...)
}

func (c *PlannedSwitchCoordinator) saveResult(res PlannedSwitchResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cp := res
	c.last = &cp
}

func (c *PlannedSwitchCoordinator) audit(ctx context.Context, actor, event, target, detail string) {
	if c.hooks.OnAudit != nil {
		c.hooks.OnAudit(ctx, actor, event, target, detail)
	}
}

// plannedSwitchAPI serves GET/POST /api/failover/planned-switch and
// POST /api/failover/planned-switch/confirm-wipe (#1094).
type plannedSwitchAPI struct {
	coord       *PlannedSwitchCoordinator
	confirmWipe func(ctx context.Context, actor string) error
}

func (a plannedSwitchAPI) status(w http.ResponseWriter, _ *http.Request) {
	if a.coord == nil {
		http.Error(w, "planned switch not available", http.StatusServiceUnavailable)
		return
	}
	res, _ := a.coord.Status()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(res)
}

func (a plannedSwitchAPI) start(w http.ResponseWriter, r *http.Request) {
	if a.coord == nil {
		http.Error(w, "planned switch not available", http.StatusServiceUnavailable)
		return
	}
	var cfg PlannedSwitchConfig
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&cfg); err != nil && err.Error() != "EOF" {
			writeJSONErrorCode(w, http.StatusBadRequest, "invalid planned switch configuration", "invalid_request")
			return
		}
	}
	actor := ""
	if u, ok := auth.UserFrom(r.Context()); ok {
		actor = u.Username
	}
	res, err := a.coord.Execute(r.Context(), actor, cfg)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		if res.TermRaised {
			w.WriteHeader(http.StatusOK)
		} else {
			w.WriteHeader(http.StatusConflict)
		}
	}
	_ = json.NewEncoder(w).Encode(res)
}

func (a plannedSwitchAPI) wipe(w http.ResponseWriter, r *http.Request) {
	if a.confirmWipe == nil {
		http.Error(w, "planned switch wipe not available", http.StatusServiceUnavailable)
		return
	}
	actor := ""
	if u, ok := auth.UserFrom(r.Context()); ok {
		actor = u.Username
	}
	if err := a.confirmWipe(r.Context(), actor); err != nil {
		writeJSONErrorCode(w, http.StatusConflict, err.Error(), "wipe_refused")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"wiped": true})
}
