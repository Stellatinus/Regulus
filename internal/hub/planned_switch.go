package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	maxRollbackRetention     = 365 * 24 * time.Hour
	// postTermTimeout bounds what still has to happen once the term may be
	// raised, when the caller's context no longer counts.
	postTermTimeout = 30 * time.Second
	// confirmWipeWord is what a request must say to destroy the old hub's data.
	confirmWipeWord = "wipe"
)

var (
	// ErrTermNotRaised is wrapped by RaiseTermAndActivate only when it knows
	// that nothing was committed on the new hub. Every other error from that
	// hook leaves the outcome unknown, and the old hub stays frozen (NODE-2).
	ErrTermNotRaised = errors.New("the term was not raised")

	errPlannedSwitchNotWired = errors.New("planned switch is not available on this hub")
	errPlannedSwitchConfig   = errors.New("invalid planned switch configuration")
	errPlannedSwitchRefused  = errors.New("planned switch refused")
)

// PlannedSwitchConfig configures a mutually approved planned switch with data (#1094).
type PlannedSwitchConfig struct {
	QuiesceWindow     time.Duration
	RollbackRetention time.Duration
	OldHubRole        string
	TargetHubID       string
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
		return c, fmt.Errorf("%w: old_hub_role must be %q or %q", errPlannedSwitchConfig, OldHubRoleRedundant, OldHubRoleAgent)
	}
	return c, nil
}

// PlannedSwitchResult records the outcome of a planned switch, including the
// measured write-freeze window (ENG-2, #1094).
type PlannedSwitchResult struct {
	Phase              string        `json:"phase"`
	OldTerm            uint64        `json:"old_term"`
	NewTerm            uint64        `json:"new_term"`
	NewHubID           string        `json:"new_hub_id,omitempty"`
	OldHubRole         string        `json:"old_hub_role"`
	WriteFreeze        time.Duration `json:"write_freeze"`
	WriteFreezeMS      int64         `json:"write_freeze_ms"`
	RollbackUntil      time.Time     `json:"rollback_until,omitzero"`
	AbortedPhase       string        `json:"aborted_phase,omitempty"`
	AbortReason        string        `json:"abort_reason,omitempty"`
	OldHubDataRetained bool          `json:"old_hub_data_retained"`
	TermRaised         bool          `json:"term_raised"`
	// OutcomeUnknown is true when the new hub may or may not have raised the
	// term: somebody has to look at it before the old hub writes again.
	OutcomeUnknown bool `json:"outcome_unknown,omitempty"`
	// WritesHeld is true when the old hub was left refusing writes.
	WritesHeld  bool      `json:"writes_held,omitempty"`
	CompletedAt time.Time `json:"completed_at"`
}

// PlannedSwitchHooks supplies the concrete replication, quiesce, term-bump,
// announcement, and fencing operations for PlannedSwitchCoordinator. All but
// Now are required: a coordinator with one missing refuses to start. Hooks
// must return when their context ends. BeginQuiesce must stop every write of
// this hub, not only the API's, and FenceOldHub must be durable: it has to
// hold after a restart. No production code supplies these hooks yet; the ones
// that raise the term or change the hub list must publish it with
// Hub.SetClusterState (#1248).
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

func (h PlannedSwitchHooks) complete() bool {
	return h.CurrentTerm != nil && h.TargetHubID != nil && h.PreSync != nil &&
		h.BeginQuiesce != nil && h.EndQuiesce != nil && h.FinalDelta != nil &&
		h.VerifyChecksums != nil && h.RaiseTermAndActivate != nil &&
		h.AnnounceSwitch != nil && h.FenceOldHub != nil && h.OnAudit != nil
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

// Execute runs the planned switch end to end. A failure before the term can
// have been raised ends the quiesce and leaves the old hub unchanged (ENG-5).
// Once it was, or may have been, the old hub is fenced, and writes are only
// released when something else (the fence) refuses them (NODE-2).
func (c *PlannedSwitchCoordinator) Execute(ctx context.Context, actor string, cfg PlannedSwitchConfig) (PlannedSwitchResult, error) {
	cfg, err := cfg.withDefaults()
	if err != nil {
		return PlannedSwitchResult{}, err
	}
	if !c.hooks.complete() {
		return PlannedSwitchResult{}, errPlannedSwitchNotWired
	}

	c.mu.Lock()
	if c.active {
		c.mu.Unlock()
		return PlannedSwitchResult{}, fmt.Errorf("%w: a planned switch is already in progress", errPlannedSwitchRefused)
	}
	oldTerm := c.hooks.CurrentTerm()
	if l := c.last; l != nil && (l.TermRaised || l.OutcomeUnknown) && oldTerm <= l.NewTerm {
		c.mu.Unlock()
		return PlannedSwitchResult{}, fmt.Errorf("%w: this hub already handed over at term %d", errPlannedSwitchRefused, l.NewTerm)
	}
	c.active = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.active = false
		c.mu.Unlock()
	}()

	newHubID := c.hooks.TargetHubID()
	if newHubID == "" || (cfg.TargetHubID != "" && cfg.TargetHubID != newHubID) {
		return PlannedSwitchResult{}, fmt.Errorf("%w: the target is not the paired redundant hub", errPlannedSwitchRefused)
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
	if err := c.hooks.PreSync(ctx); err != nil {
		return abort(PhasePreSync, fmt.Errorf("pre-sync: %w", err))
	}

	// Phase 2: Bounded quiesce (rejects writes with 503 maintenance; reads stay).
	freezeStart := c.hooks.Now()
	quiesceDeadline := freezeStart.Add(cfg.QuiesceWindow)
	quiesceCtx, cancelQuiesce := context.WithTimeout(ctx, cfg.QuiesceWindow)
	defer cancelQuiesce()

	endQuiesce := func() error {
		ectx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postTermTimeout)
		defer cancel()
		if err := c.hooks.EndQuiesce(ectx); err != nil {
			return fmt.Errorf("end quiesce: %w", err)
		}
		return nil
	}
	// thaw aborts from inside the quiesce. A quiesce that cannot be ended is
	// reported as such.
	thaw := func(phase string, cause error) (PlannedSwitchResult, error) {
		eerr := endQuiesce()
		res, err := abort(phase, errors.Join(cause, eerr))
		if eerr != nil {
			res.WritesHeld = true
			c.saveResult(res)
		}
		return res, err
	}

	if err := c.hooks.BeginQuiesce(quiesceCtx, quiesceDeadline); err != nil {
		return thaw(PhaseQuiesce, fmt.Errorf("begin quiesce: %w", err))
	}

	// Phase 3: Final delta and per-table checksum verification.
	seq, err := c.hooks.FinalDelta(quiesceCtx)
	if err != nil {
		return thaw(PhaseFinalDelta, fmt.Errorf("final delta: %w", err))
	}
	ok, detail, err := c.hooks.VerifyChecksums(quiesceCtx, seq)
	if err != nil {
		return thaw(PhaseFinalDelta, fmt.Errorf("verify checksums: %w", err))
	}
	if !ok {
		return thaw(PhaseFinalDelta, fmt.Errorf("checksum mismatch at seq %d: %s", seq, detail))
	}
	if err := quiesceCtx.Err(); err != nil {
		return thaw(PhaseQuiesce, fmt.Errorf("quiesce window exceeded: %w", err))
	}

	// Phase 4: Atomic term + 1 and activation on new hub.
	newTerm := oldTerm + 1
	raiseErr := c.hooks.RaiseTermAndActivate(quiesceCtx, newTerm)
	if errors.Is(raiseErr, ErrTermNotRaised) {
		return thaw(PhaseSwitch, fmt.Errorf("raise term: %w", raiseErr))
	}
	freeze := max(c.hooks.Now().Sub(freezeStart), 0)

	// The term is, or may be, raised: the caller going away must not stop the
	// fencing.
	post, cancelPost := context.WithTimeout(context.WithoutCancel(ctx), postTermTimeout)
	defer cancelPost()
	rollbackUntil := c.hooks.Now().Add(cfg.RollbackRetention)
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
	}
	var warnings []error
	fenceErr := c.hooks.FenceOldHub(post, newTerm, rollbackUntil, cfg.OldHubRole)
	if fenceErr != nil {
		warnings = append(warnings, fmt.Errorf("fence old hub: %w", fenceErr))
		res.WritesHeld = true
	}
	event := "planned_switch_completed"
	if raiseErr != nil {
		// Unknown outcome: nothing is announced and the quiesce is not lifted.
		warnings = append(warnings, fmt.Errorf("raise term, outcome unknown: %w", raiseErr))
		res.Phase, res.TermRaised, res.OutcomeUnknown, res.WritesHeld = PhaseSwitch, false, true, true
		event = "planned_switch_outcome_unknown"
	} else {
		if err := c.hooks.AnnounceSwitch(post, newTerm, newHubID); err != nil {
			warnings = append(warnings, fmt.Errorf("announce switch: %w", err))
		}
		if fenceErr == nil {
			if err := endQuiesce(); err != nil {
				warnings = append(warnings, err)
				res.WritesHeld = true
			}
		}
	}

	res.CompletedAt = c.hooks.Now()
	if len(warnings) > 0 {
		res.AbortReason = errors.Join(warnings...).Error()
	}
	c.saveResult(res)
	c.audit(ctx, actor, event, newHubID, fmt.Sprintf("old_term=%d new_term=%d freeze_ms=%d old_hub_role=%s writes_held=%t", oldTerm, newTerm, res.WriteFreezeMS, cfg.OldHubRole, res.WritesHeld))
	return res, errors.Join(warnings...)
}

func (c *PlannedSwitchCoordinator) saveResult(res PlannedSwitchResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cp := res
	c.last = &cp
}

func (c *PlannedSwitchCoordinator) audit(ctx context.Context, actor, event, target, detail string) {
	if c.hooks.OnAudit != nil {
		// The record is written also when the request was cancelled (SEC-4).
		c.hooks.OnAudit(context.WithoutCancel(ctx), actor, event, target, detail)
	}
}

// plannedSwitchAPI serves GET/POST /api/failover/planned-switch and
// POST /api/failover/planned-switch/confirm-wipe (#1094).
type plannedSwitchAPI struct {
	coord       *PlannedSwitchCoordinator
	confirmWipe func(ctx context.Context, actor string) error
}

func writePlannedSwitchUnavailable(w http.ResponseWriter) {
	writeJSONErrorCode(w, http.StatusServiceUnavailable, "planned switch is not available on this hub", codePlannedSwitchUnavailable)
}

func (a plannedSwitchAPI) status(w http.ResponseWriter, _ *http.Request) {
	if a.coord == nil {
		writePlannedSwitchUnavailable(w)
		return
	}
	res, _ := a.coord.Status()
	w.Header().Set("Cache-Control", "no-store")
	writeJSONBody(w, http.StatusOK, res)
}

// plannedSwitchRequest is the body of POST /api/failover/planned-switch.
type plannedSwitchRequest struct {
	QuiesceWindowSeconds     int64  `json:"quiesce_window_seconds"`
	RollbackRetentionSeconds int64  `json:"rollback_retention_seconds"`
	OldHubRole               string `json:"old_hub_role"`
	TargetHubID              string `json:"target_hub_id"`
}

func (a plannedSwitchAPI) start(w http.ResponseWriter, r *http.Request) {
	if a.coord == nil {
		writePlannedSwitchUnavailable(w)
		return
	}
	var req plannedSwitchRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeJSONErrorCode(w, http.StatusBadRequest, "the request body is not valid JSON or is too large", codeInvalidJSON)
		return
	}
	// Bounded before the multiplication, which would otherwise overflow.
	quiesce := min(max(req.QuiesceWindowSeconds, 0), int64(maxQuiesceWindow/time.Second))
	retention := min(max(req.RollbackRetentionSeconds, 0), int64(maxRollbackRetention/time.Second))
	actor := ""
	if u, ok := auth.UserFrom(r.Context()); ok {
		actor = u.Username
	}
	res, err := a.coord.Execute(r.Context(), actor, PlannedSwitchConfig{
		QuiesceWindow:     time.Duration(quiesce) * time.Second,
		RollbackRetention: time.Duration(retention) * time.Second,
		OldHubRole:        req.OldHubRole,
		TargetHubID:       req.TargetHubID,
	})
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, errPlannedSwitchNotWired):
		writePlannedSwitchUnavailable(w)
	case errors.Is(err, errPlannedSwitchConfig):
		writeJSONErrorCode(w, http.StatusBadRequest, err.Error(), codePlannedSwitchRefused)
	case errors.Is(err, errPlannedSwitchRefused):
		writeJSONErrorCode(w, http.StatusConflict, err.Error(), codePlannedSwitchRefused)
	case err != nil && !res.TermRaised:
		writeJSONBody(w, http.StatusConflict, res)
	default:
		writeJSONBody(w, http.StatusOK, res)
	}
}

func (a plannedSwitchAPI) wipe(w http.ResponseWriter, r *http.Request) {
	if a.coord == nil || a.coord.hooks.OnAudit == nil || a.confirmWipe == nil {
		writePlannedSwitchUnavailable(w)
		return
	}
	var req struct {
		Confirm string `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil {
		writeJSONErrorCode(w, http.StatusBadRequest, "the request body is not valid JSON or is too large", codeInvalidJSON)
		return
	}
	if req.Confirm != confirmWipeWord {
		writeJSONErrorCode(w, http.StatusBadRequest, `destroying the old hub's data needs "confirm": "wipe"`, codePlannedSwitchWipeRefused)
		return
	}
	actor := ""
	if u, ok := auth.UserFrom(r.Context()); ok {
		actor = u.Username
	}
	a.coord.audit(r.Context(), actor, "planned_switch_wipe_requested", "", "")
	if err := a.confirmWipe(r.Context(), actor); err != nil {
		a.coord.audit(r.Context(), actor, "planned_switch_wipe_failed", "", "")
		writeJSONErrorCode(w, http.StatusConflict, "the old hub's data was not wiped", codePlannedSwitchWipeRefused)
		return
	}
	a.coord.audit(r.Context(), actor, "planned_switch_wiped", "", "")
	w.Header().Set("Cache-Control", "no-store")
	writeJSONBody(w, http.StatusOK, map[string]any{"wiped": true})
}
