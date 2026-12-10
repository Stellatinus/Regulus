package agent

import (
	"context"
	"sync"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/inventory"
)

// InventoryOptions configure the inventory of the machine (#62,
// docs/inventory.md). The zero value sends nothing and answers the command
// InventoryRefresh as unsupported, which the hub shows as "this server does
// not report an inventory".
type InventoryOptions struct {
	// Enabled turns it on: after every connection the agent sends a header
	// with the fingerprint, and a full snapshot when the hub asks for one or
	// when the fingerprint changes.
	Enabled bool
	// Collector reads the machine; nil reads this one (inventory.New).
	Collector *inventory.Collector
	// CheckEvery is how often the fingerprint is compared (default 5 minutes).
	CheckEvery time.Duration
	// Timeout bounds one collection (default 2 minutes).
	Timeout time.Duration
}

// inventoryState is the agent's side of the inventory. The collection runs
// beside the session's loop, never in it, so a slow machine never holds a
// heartbeat or a metrics report; at most one runs at a time.
type inventoryState struct {
	mu      sync.Mutex
	running bool
	// waiting are the ids of the InventoryRefresh commands the next snapshot
	// answers.
	waiting []string
	// sent is the fingerprint the hub was last told on this connection (loop
	// goroutine only, and the checker under mu).
	sent string
}

// inventoryOut is a snapshot ready to be sent by the loop.
type inventoryOut struct {
	snap *agentv1.InventorySnapshot
}

func (a *agent) inventoryCollector() *inventory.Collector {
	if c := a.opts.Inventory.Collector; c != nil {
		return c
	}
	c := inventory.New()
	c.Container = a.system.GetContainer()
	c.Pending = func() (bool, uint32, uint32, bool) {
		st := a.aptSnapshot()
		if st == nil || !st.GetSupported() {
			return false, 0, 0, false
		}
		return true, st.GetUpgradable(), st.GetSecurity(), st.GetRebootRequired()
	}
	a.opts.Inventory.Collector = c
	return c
}

// startInventory collects a full snapshot beside the loop and hands it to out.
// cmdID, when not empty, is an InventoryRefresh to answer once it is sent; a
// command that arrives while a collection runs is answered by that one.
func (a *agent) startInventory(ctx context.Context, trigger, cmdID string, out chan<- inventoryOut) {
	st := &a.inv
	st.mu.Lock()
	if cmdID != "" {
		st.waiting = append(st.waiting, cmdID)
	}
	if st.running {
		st.mu.Unlock()
		return
	}
	st.running = true
	st.mu.Unlock()
	col := a.inventoryCollector()
	go func() {
		cctx, cancel := context.WithTimeout(ctx, durOr(a.opts.Inventory.Timeout, 2*time.Minute))
		defer cancel()
		snap := col.Collect(cctx, trigger)
		select {
		case out <- inventoryOut{snap: snap}:
		case <-ctx.Done():
			st.mu.Lock()
			st.running = false
			st.mu.Unlock()
		}
	}()
}

// startInventoryCheck sends the header of a new connection, or checks the
// fingerprint against the last one sent and collects when it changed.
func (a *agent) startInventoryCheck(ctx context.Context, header bool, out chan<- inventoryOut) {
	st := &a.inv
	st.mu.Lock()
	if st.running {
		st.mu.Unlock()
		return
	}
	st.running = true
	sent := st.sent
	st.mu.Unlock()
	col := a.inventoryCollector()
	go func() {
		cctx, cancel := context.WithTimeout(ctx, durOr(a.opts.Inventory.Timeout, 2*time.Minute))
		defer cancel()
		var snap *agentv1.InventorySnapshot
		if header {
			snap = col.Header(cctx)
		} else if fp := col.Fingerprint(cctx); fp != sent {
			snap = col.Collect(cctx, inventory.TriggerChange)
		}
		if snap == nil {
			st.mu.Lock()
			st.running = false
			again := len(st.waiting) > 0
			st.mu.Unlock()
			if again { // a request came while the fingerprint was compared
				a.startInventory(ctx, inventory.TriggerRequest, "", out)
			}
			return
		}
		select {
		case out <- inventoryOut{snap: snap}:
		case <-ctx.Done():
			st.mu.Lock()
			st.running = false
			st.mu.Unlock()
		}
	}()
}

// inventorySent is called by the loop after it sent a snapshot: it frees the
// next collection and returns the commands to answer. again is true when a
// request came while a header was being made: it needs a full collection.
func (a *agent) inventorySent(snap *agentv1.InventorySnapshot) (ids []string, again bool) {
	st := &a.inv
	st.mu.Lock()
	defer st.mu.Unlock()
	st.running = false
	st.sent = snap.GetFingerprint()
	if snap.GetHeaderOnly() {
		return nil, len(st.waiting) > 0
	}
	ids = st.waiting
	st.waiting = nil
	return ids, false
}

// resetInventory forgets what the previous connection was told.
func (a *agent) resetInventory() {
	st := &a.inv
	st.mu.Lock()
	st.sent = ""
	st.waiting = nil
	st.mu.Unlock()
}
