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
	timer   *time.Timer
	revert  func(context.Context) error
}

// CommitConfirmed manages Level 2 changes: it applies a change and schedules an
// automatic revert if Confirm is not called within Timeout, so a change that
// cuts off the hub or administrator recovers on its own. Pending changes are
// kept in memory only: a restart of the process that holds them loses their
// revert (docs/managers-and-apps.md, "What exists and what does not").
type CommitConfirmed struct {
	Timeout time.Duration
	// OnEvent is told how each applied change ended; err is the failure of the
	// revert. It may be nil.
	OnEvent func(manager, id, outcome string, err error)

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

// Begin runs applyFn and starts the automatic revert timer. It refuses an id
// that is in use and a manager with a change still open. If applyFn fails, no
// timer is started and its error is returned.
func (c *CommitConfirmed) Begin(ctx context.Context, manager, id string, applyFn, revertFn func(context.Context) error) error {
	if id == "" {
		return errors.New("change id is required")
	}
	p := &pendingChange{manager: manager, revert: revertFn}
	c.mu.Lock()
	if _, exists := c.pending[id]; exists {
		c.mu.Unlock()
		return fmt.Errorf("commit-confirmed change %q already pending", id)
	}
	for _, other := range c.pending {
		if other.manager == manager {
			c.mu.Unlock()
			return ErrManagerBusy
		}
	}
	c.pending[id] = p
	c.mu.Unlock()

	if err := applyFn(ctx); err != nil {
		c.release(id)
		return err
	}

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultRevertTimeout
	}
	// Under the lock: a timer that fires at once waits until p.timer is set.
	c.mu.Lock()
	p.timer = time.AfterFunc(timeout, func() {
		c.expire(id, p)
	})
	c.mu.Unlock()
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

// Confirm cancels the automatic revert timer for id and commits the change.
func (c *CommitConfirmed) Confirm(id string) error {
	p, ok := c.take(id, nil)
	if !ok {
		return ErrPendingNotFound
	}
	c.release(id)
	c.event(p.manager, id, OutcomeConfirmed, nil)
	return nil
}

// RevertNow immediately cancels the timer and runs the revert function for id.
func (c *CommitConfirmed) RevertNow(ctx context.Context, id string) error {
	p, ok := c.take(id, nil)
	if !ok {
		return ErrPendingNotFound
	}
	err := p.revert(ctx)
	c.release(id)
	c.event(p.manager, id, OutcomeRevertedManual, err)
	return err
}

func (c *CommitConfirmed) expire(id string, want *pendingChange) {
	p, ok := c.take(id, want)
	if !ok {
		return
	}
	err := p.revert(context.Background())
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
