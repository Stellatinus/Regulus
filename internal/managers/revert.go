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

type pendingChange struct {
	id     string
	timer  *time.Timer
	revert func(context.Context) error
}

// CommitConfirmed manages Level 2 changes on the agent: it applies a change and
// schedules an automatic revert if Confirm is not called within Timeout,
// so a change that cuts off the hub or administrator recovers on its own.
type CommitConfirmed struct {
	Timeout time.Duration
	OnEvent func(id, outcome string, err error)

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

// Begin runs applyFn and starts the automatic revert timer. If applyFn fails,
// no timer is started and its error is returned.
func (c *CommitConfirmed) Begin(ctx context.Context, id string, applyFn, revertFn func(context.Context) error) error {
	if id == "" {
		return errors.New("change id is required")
	}
	c.mu.Lock()
	if _, exists := c.pending[id]; exists {
		c.mu.Unlock()
		return fmt.Errorf("commit-confirmed change %q already pending", id)
	}
	c.mu.Unlock()

	if err := applyFn(ctx); err != nil {
		return err
	}

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultRevertTimeout
	}
	p := &pendingChange{id: id, revert: revertFn}
	p.timer = time.AfterFunc(timeout, func() {
		c.expire(id)
	})

	c.mu.Lock()
	c.pending[id] = p
	c.mu.Unlock()
	return nil
}

// Confirm cancels the automatic revert timer for id and commits the change.
func (c *CommitConfirmed) Confirm(id string) error {
	c.mu.Lock()
	p, ok := c.pending[id]
	if !ok {
		c.mu.Unlock()
		return ErrPendingNotFound
	}
	delete(c.pending, id)
	c.mu.Unlock()

	p.timer.Stop()
	if c.OnEvent != nil {
		c.OnEvent(id, "confirmed", nil)
	}
	return nil
}

// RevertNow immediately cancels the timer and runs the revert function for id.
func (c *CommitConfirmed) RevertNow(ctx context.Context, id string) error {
	c.mu.Lock()
	p, ok := c.pending[id]
	if !ok {
		c.mu.Unlock()
		return ErrPendingNotFound
	}
	delete(c.pending, id)
	c.mu.Unlock()

	p.timer.Stop()
	err := p.revert(ctx)
	if c.OnEvent != nil {
		c.OnEvent(id, "reverted_manual", err)
	}
	return err
}

func (c *CommitConfirmed) expire(id string) {
	c.mu.Lock()
	p, ok := c.pending[id]
	if !ok {
		c.mu.Unlock()
		return
	}
	delete(c.pending, id)
	c.mu.Unlock()

	err := p.revert(context.Background())
	if c.OnEvent != nil {
		c.OnEvent(id, "reverted_timeout", err)
	}
}

// PendingCount returns the number of unconfirmed changes waiting for confirm
// or automatic revert.
func (c *CommitConfirmed) PendingCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.pending)
}
