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

// A Runner wraps these to say what became of a revert it did not run.
var (
	// ErrRevertUnreachable: the revert was not heard. The plan is kept and the
	// revert is tried again.
	ErrRevertUnreachable = errors.New("the revert could not be delivered")
	// ErrNotPending: the side that applies changes has no such change open
	// (confirmed or reverted already). The plan is dropped.
	ErrNotPending = errors.New("no such change is waiting for confirmation")
)

// DefaultRevertRetry is the pause before an undelivered revert is tried again.
const DefaultRevertRetry = 5 * time.Second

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
	// overdue: the window has closed and the revert is not delivered yet, so
	// the change can no longer be confirmed.
	overdue bool
}

// CommitConfirmed manages Level 2 changes: it applies a change and schedules an
// automatic revert if Confirm is not called within Timeout, so a change that
// cuts off the hub or administrator recovers on its own. When Store and Runner
// are set, pending reverts are persisted on disk in a replayable form and
// recovered across restarts (#1299).
type CommitConfirmed struct {
	Timeout time.Duration
	// Retry is the pause after ErrRevertUnreachable; 0 means DefaultRevertRetry.
	Retry time.Duration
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
		// A record that cannot be read blocks too: it may be a change that
		// still has to be reverted.
		if _, ok, err := c.Store.Get(manager); err != nil || ok {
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
// starts the agent-side revert timer for it (#1299). When the plan cannot be
// stored it would not survive a restart, so the change is reverted at once.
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
	if c.has(plan.ChangeID) {
		return nil // already scheduled, for example taken over from the helper
	}
	p := &pendingChange{manager: plan.Manager, plan: plan}
	if err := c.reserve(plan.Manager, plan.ChangeID, p); err != nil {
		return err
	}
	if c.Store != nil {
		if err := c.Store.Save(plan); err != nil {
			err = fmt.Errorf("persist revert plan: %w", err)
			return errors.Join(err, c.finish(context.Background(), plan.ChangeID, p, OutcomeRevertedByTime))
		}
	}
	c.arm(plan.ChangeID, p)
	return nil
}

// arm starts the timer of a reserved plan. The wait is never longer than the
// window: a clock that went back across a reboot must not postpone a revert.
func (c *CommitConfirmed) arm(id string, p *pendingChange) {
	c.mu.Lock()
	defer c.mu.Unlock()
	wait := max(min(p.plan.Deadline.Sub(c.now()), c.timeoutDuration()), 0)
	p.timer = time.AfterFunc(wait, func() {
		c.expire(id, p)
	})
}

// Recover reloads any persisted RevertPlans from Store after a restart: plans
// whose deadline has already passed are reverted immediately, and remaining
// plans are re-armed for their remaining window (#1299). A plan that is
// already scheduled is left alone.
func (c *CommitConfirmed) Recover(ctx context.Context) error {
	if c.Store == nil {
		return nil
	}
	plans, err := c.Store.List()
	errs := []error{err}
	for _, plan := range plans {
		if c.has(plan.ChangeID) {
			continue
		}
		p := &pendingChange{manager: plan.Manager, plan: plan}
		if err := c.reserveMemoryOnly(plan.Manager, plan.ChangeID, p); err != nil {
			errs = append(errs, err)
			continue
		}
		if c.now().Before(plan.Deadline) {
			c.arm(plan.ChangeID, p)
			continue
		}
		// Deadline already expired while the process was down: revert now.
		errs = append(errs, c.finish(ctx, plan.ChangeID, p, OutcomeRevertedByTime))
	}
	return errors.Join(errs...)
}

func (c *CommitConfirmed) has(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.pending[id]
	return ok
}

// finish runs the revert of a change that is reserved and has no timer running.
// An undelivered revert keeps the plan and is tried again; it is reported the
// first time only.
func (c *CommitConfirmed) finish(ctx context.Context, id string, p *pendingChange, outcome string) error {
	err := c.runRevert(ctx, p)
	if errors.Is(err, ErrRevertUnreachable) {
		retry := c.Retry
		if retry <= 0 {
			retry = DefaultRevertRetry
		}
		c.mu.Lock()
		first := !p.overdue
		p.overdue = true
		p.timer = time.AfterFunc(retry, func() {
			c.expire(id, p)
		})
		c.mu.Unlock()
		if first {
			c.event(p.manager, id, outcome, err)
		}
		return err
	}
	// Told before the plan is dropped: a restart in between runs the revert
	// again, which finds nothing pending, instead of losing the outcome.
	if !errors.Is(err, ErrNotPending) {
		c.event(p.manager, id, outcome, err)
	}
	if c.Store != nil {
		_ = c.Store.Delete(p.manager, id)
	}
	c.release(id)
	if errors.Is(err, ErrNotPending) {
		return nil
	}
	return err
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
	return c.ConfirmWith(id, nil)
}

// ConfirmWith is Confirm for a change that another process holds too: commit
// tells that process. The plan is dropped only after commit succeeded; when it
// fails the revert stays scheduled.
func (c *CommitConfirmed) ConfirmWith(id string, commit func() error) error {
	p, ok := c.take(id, nil)
	if !ok {
		return ErrPendingNotFound
	}
	c.mu.Lock()
	overdue := p.overdue
	c.mu.Unlock()
	if overdue {
		c.arm(id, p)
		return ErrPendingNotFound
	}
	if commit != nil {
		if err := commit(); err != nil {
			if errors.Is(err, ErrNotPending) {
				if c.Store != nil {
					_ = c.Store.Delete(p.manager, id)
				}
				c.release(id)
				return err
			}
			c.rearm(id, p)
			return err
		}
	}
	if c.Store != nil {
		// After commit a record left behind is harmless: its revert finds
		// nothing pending.
		if err := c.Store.Delete(p.manager, id); err != nil && commit == nil {
			c.rearm(id, p)
			return err
		}
	}
	c.release(id)
	c.event(p.manager, id, OutcomeConfirmed, nil)
	return nil
}

// rearm restores the timer that take stopped. A change begun with Begin has no
// deadline on record and gets a whole window again.
func (c *CommitConfirmed) rearm(id string, p *pendingChange) {
	if p.plan.Deadline.IsZero() {
		p.plan.Deadline = c.now().Add(c.timeoutDuration())
	}
	c.arm(id, p)
}

// RevertNow immediately cancels the timer and runs the revert for id.
func (c *CommitConfirmed) RevertNow(ctx context.Context, id string) error {
	p, ok := c.take(id, nil)
	if !ok {
		return ErrPendingNotFound
	}
	return c.finish(ctx, id, p, OutcomeRevertedManual)
}

func (c *CommitConfirmed) expire(id string, want *pendingChange) {
	p, ok := c.take(id, want)
	if !ok {
		return
	}
	_ = c.finish(context.Background(), id, p, OutcomeRevertedByTime) // told to OnEvent
}

// PendingCount returns the number of changes still open: being applied,
// waiting for confirm, or being reverted.
func (c *CommitConfirmed) PendingCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.pending)
}
