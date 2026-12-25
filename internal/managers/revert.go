package managers

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// DefaultRevertTimeout is the 60-second commit-confirmed window from
// docs/managers-and-apps.md (#409, #287).
const DefaultRevertTimeout = 60 * time.Second

// ErrPendingNotFound is returned when confirming or reverting an unknown or
// already-completed commit-confirmed change.
var ErrPendingNotFound = errors.New("pending commit-confirmed change not found")

// ErrManagerBusy is returned when a manager already has a commit-confirmed
// change that is neither confirmed nor reverted: the revert of the first would
// restore an older state over the second.
var ErrManagerBusy = errors.New("this manager already has a change waiting for confirmation")

// Outcomes passed to OnEvent.
const (
	OutcomeConfirmed      = "confirmed"
	OutcomeRevertedManual = "reverted_manual"
	OutcomeRevertedByTime = "reverted_timeout"
)

// pendingChange is reserved before the change is applied and released once it
// is confirmed or its revert has run. timer is non-nil only while the change
// waits for confirmation.
type pendingChange struct {
	manager string
	plan    RevertPlan
	timer   *time.Timer
	revert  func(context.Context) error
}

// CommitConfirmed manages Level 2 changes: it applies a change and schedules an
// automatic revert if Confirm is not called within Timeout, so a change that
// cuts off the hub or administrator recovers on its own. When Store and Runner
// are set, pending reverts are persisted on disk in a replayable form and
// recovered across restarts (#1299).
type CommitConfirmed struct {
	Timeout time.Duration
	// Store persists pending RevertPlan records on disk when non-nil.
	Store *PendingStore
	// Runner executes a replayable RevertPlan when a timeout, manual revert, or
	// post-restart recovery triggers.
	Runner func(ctx context.Context, plan RevertPlan) error
	// OnEvent is told how each applied change ended; err is the failure of the
	// revert. It may be nil.
	OnEvent func(manager, id, outcome string, err error)
	// Now overrides time.Now in tests when non-nil.
	Now func() time.Time

	mu      sync.Mutex
	pending map[string]*pendingChange
}

// NewCommitConfirmed constructs a CommitConfirmed coordinator.
func NewCommitConfirmed(timeout time.Duration) *CommitConfirmed {
	if timeout <= 0 {
		timeout = DefaultRevertTimeout
	}
	return &CommitConfirmed{
		Timeout: timeout,
		pending: map[string]*pendingChange{},
	}
}

func (c *CommitConfirmed) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *CommitConfirmed) timeoutDuration() time.Duration {
	if c.Timeout <= 0 {
		return DefaultRevertTimeout
	}
	return c.Timeout
}

// HasPending reports whether manager currently has an unconfirmed Level 2
// change in memory or on disk.
func (c *CommitConfirmed) HasPending(manager string) bool {
	c.mu.Lock()
	for _, other := range c.pending {
		if other.manager == manager {
			c.mu.Unlock()
			return true
		}
	}
	c.mu.Unlock()
	if c.Store != nil {
		if _, ok, err := c.Store.Get(manager); err == nil && ok {
			return true
		}
	}
	return false
}

// Begin runs applyFn and starts the automatic revert timer. It refuses an id
// that is in use and a manager with a change still open. If applyFn fails, no
// timer is started and its error is returned.
func (c *CommitConfirmed) Begin(ctx context.Context, manager, id string, applyFn, revertFn func(context.Context) error) error {
	if id == "" {
		return errors.New("change id is required")
	}
	p := &pendingChange{manager: manager, revert: revertFn}
	if err := c.reserve(manager, id, p); err != nil {
		return err
	}

	if err := applyFn(ctx); err != nil {
		c.release(id)
		return err
	}

	timeout := c.timeoutDuration()
	// Under the lock: a timer that fires at once waits until p.timer is set.
	c.mu.Lock()
	p.timer = time.AfterFunc(timeout, func() {
		c.expire(id, p)
	})
	c.mu.Unlock()
	return nil
}

// BeginPlan runs applyFn to obtain a replayable RevertPlan, persists it to
// Store, and starts the revert timer.
func (c *CommitConfirmed) BeginPlan(ctx context.Context, manager, id string, applyFn func(context.Context) (RevertPlan, error)) (RevertPlan, error) {
	if id == "" {
		return RevertPlan{}, errors.New("change id is required")
	}
	p := &pendingChange{manager: manager}
	if err := c.reserve(manager, id, p); err != nil {
		return RevertPlan{}, err
	}

	plan, err := applyFn(ctx)
	if err != nil {
		c.release(id)
		return RevertPlan{}, err
	}
	now := c.now()
	plan.Manager = manager
	plan.ChangeID = id
	if plan.CreatedAt.IsZero() {
		plan.CreatedAt = now
	}
	if plan.Deadline.IsZero() {
		plan.Deadline = now.Add(c.timeoutDuration())
	}
	if c.Store != nil {
		if err := c.Store.Save(plan); err != nil {
			c.release(id)
			return RevertPlan{}, fmt.Errorf("persist revert plan: %w", err)
		}
	}
	c.mu.Lock()
	p.plan = plan
	wait := plan.Deadline.Sub(c.now())
	if wait < 0 {
		wait = 0
	}
	p.timer = time.AfterFunc(wait, func() {
		c.expire(id, p)
	})
	c.mu.Unlock()
	return plan, nil
}

// SchedulePlan persists an already-applied RevertPlan from the root helper and
// starts the agent-side revert timer for it (#1299).
func (c *CommitConfirmed) SchedulePlan(plan RevertPlan) error {
	if plan.ChangeID == "" {
		return errors.New("change_id is required")
	}
	if plan.Manager == "" {
		return errors.New("manager is required")
	}
	now := c.now()
	if plan.CreatedAt.IsZero() {
		plan.CreatedAt = now
	}
	if plan.Deadline.IsZero() {
		plan.Deadline = now.Add(c.timeoutDuration())
	}
	p := &pendingChange{manager: plan.Manager, plan: plan}
	if err := c.reserve(plan.Manager, plan.ChangeID, p); err != nil {
		return err
	}
	if c.Store != nil {
		if err := c.Store.Save(plan); err != nil {
			c.release(plan.ChangeID)
			return fmt.Errorf("persist revert plan: %w", err)
		}
	}
	c.mu.Lock()
	wait := plan.Deadline.Sub(c.now())
	if wait < 0 {
		wait = 0
	}
	p.timer = time.AfterFunc(wait, func() {
		c.expire(plan.ChangeID, p)
	})
	c.mu.Unlock()
	return nil
}

// Recover reloads any persisted RevertPlans from Store after a restart: plans
// whose deadline has already passed are reverted immediately, and remaining
// plans are re-armed for their remaining window (#1299).
func (c *CommitConfirmed) Recover(ctx context.Context) error {
	if c.Store == nil {
		return nil
	}
	plans, err := c.Store.List()
	if err != nil {
		return err
	}
	var errs []error
	for _, plan := range plans {
		if c.now().Before(plan.Deadline) {
			p := &pendingChange{manager: plan.Manager, plan: plan}
			if err := c.reserveMemoryOnly(plan.Manager, plan.ChangeID, p); err != nil {
				errs = append(errs, err)
				continue
			}
			c.mu.Lock()
			wait := plan.Deadline.Sub(c.now())
			if wait < 0 {
				wait = 0
			}
			p.timer = time.AfterFunc(wait, func() {
				c.expire(plan.ChangeID, p)
			})
			c.mu.Unlock()
			continue
		}
		// Deadline already expired while the process was down: revert now.
		rerr := c.runPlanRevert(ctx, plan)
		if derr := c.Store.Delete(plan.Manager, plan.ChangeID); derr != nil && rerr == nil {
			rerr = derr
		}
		c.event(plan.Manager, plan.ChangeID, OutcomeRevertedByTime, rerr)
		if rerr != nil {
			errs = append(errs, rerr)
		}
	}
	return errors.Join(errs...)
}

func (c *CommitConfirmed) reserve(manager, id string, p *pendingChange) error {
	if err := c.reserveMemoryOnly(manager, id, p); err != nil {
		return err
	}
	if c.Store != nil {
		if existing, ok, err := c.Store.Get(manager); err == nil && ok && existing.ChangeID != id {
			c.release(id)
			return ErrManagerBusy
		}
	}
	return nil
}

func (c *CommitConfirmed) reserveMemoryOnly(manager, id string, p *pendingChange) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.pending[id]; exists {
		return fmt.Errorf("commit-confirmed change %q already pending", id)
	}
	for _, other := range c.pending {
		if other.manager == manager {
			return ErrManagerBusy
		}
	}
	c.pending[id] = p
	return nil
}

// take stops the timer of a change that waits for confirmation and returns it,
// still reserved. want, when not nil, must be the change that has the id.
func (c *CommitConfirmed) take(id string, want *pendingChange) (*pendingChange, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.pending[id]
	if !ok || p.timer == nil || (want != nil && p != want) {
		return nil, false
	}
	p.timer.Stop()
	p.timer = nil
	return p, true
}

func (c *CommitConfirmed) release(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.pending, id)
}

func (c *CommitConfirmed) event(manager, id, outcome string, err error) {
	if c.OnEvent != nil {
		c.OnEvent(manager, id, outcome, err)
	}
}

func (c *CommitConfirmed) runRevert(ctx context.Context, p *pendingChange) error {
	if p.plan.Op != "" {
		return c.runPlanRevert(ctx, p.plan)
	}
	if p.revert != nil {
		return p.revert(ctx)
	}
	return errors.New("the backend gave no way to revert this change")
}

func (c *CommitConfirmed) runPlanRevert(ctx context.Context, plan RevertPlan) error {
	if c.Runner == nil {
		return errors.New("no revert runner configured")
	}
	return c.Runner(ctx, plan)
}

// Confirm cancels the automatic revert timer for id and commits the change.
func (c *CommitConfirmed) Confirm(id string) error {
	p, ok := c.take(id, nil)
	if !ok {
		return ErrPendingNotFound
	}
	if c.Store != nil {
		if err := c.Store.Delete(p.manager, id); err != nil {
			c.release(id)
			return err
		}
	}
	c.release(id)
	c.event(p.manager, id, OutcomeConfirmed, nil)
	return nil
}

// RevertNow immediately cancels the timer and runs the revert for id.
func (c *CommitConfirmed) RevertNow(ctx context.Context, id string) error {
	p, ok := c.take(id, nil)
	if !ok {
		return ErrPendingNotFound
	}
	err := c.runRevert(ctx, p)
	if c.Store != nil {
		_ = c.Store.Delete(p.manager, id)
	}
	c.release(id)
	c.event(p.manager, id, OutcomeRevertedManual, err)
	return err
}

func (c *CommitConfirmed) expire(id string, want *pendingChange) {
	p, ok := c.take(id, want)
	if !ok {
		return
	}
	err := c.runRevert(context.Background(), p)
	if c.Store != nil {
		_ = c.Store.Delete(p.manager, id)
	}
	c.release(id)
	c.event(p.manager, id, OutcomeRevertedByTime, err)
}

// PendingCount returns the number of changes still open: being applied,
// waiting for confirm, or being reverted.
func (c *CommitConfirmed) PendingCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.pending)
}
