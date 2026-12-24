package hub

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// The planned stops live in the table node_power, so that "off" survives a
// restart of the hub and a failover (#706, NODE-6). The memory of powerState
// is what is read; the table is written by the presence writer (seen.go),
// never on an agent's connection.

// loadPower reads the planned stops at start. The hub was not running, so no
// node is connected to it: every stop is one the node has left the hub for,
// and ends when it connects.
func (h *Hub) loadPower(ctx context.Context) error {
	rows, err := h.db.QueryContext(ctx, `SELECT agent_id, action, requested_by, requested_at, wake_by, wake_at, wake_reported FROM node_power`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	h.power.mu.Lock()
	defer h.power.mu.Unlock()
	for rows.Next() {
		var id, at, wakeAt string
		var reported int
		s := &plannedStop{Gone: true}
		if err := rows.Scan(&id, &s.Action, &s.By, &at, &s.WakeBy, &wakeAt, &reported); err != nil {
			return err
		}
		s.At, _ = time.Parse(time.RFC3339Nano, at)
		s.WakeAt, _ = time.Parse(time.RFC3339Nano, wakeAt)
		s.WakeReported = reported != 0
		h.power.planned[id] = s
	}
	return rows.Err()
}

// persistPower queues the write of what is remembered about a node now. It
// never waits.
func (h *Hub) persistPower(id string) {
	h.seen.put("power/"+id, func(ctx context.Context) error { return h.storePower(ctx, id) })
}

func (h *Hub) storePower(ctx context.Context, id string) error {
	s, ok := h.power.stopFor(id)
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	key := map[string]any{"agent_id": id}
	if !ok {
		if err := storage.RecordRowDelete(ctx, tx, storage.RecordOptions{}, "node_power", key); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM node_power WHERE agent_id = ?`, id); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		return tx.Commit()
	}
	wakeAt, reported := "", 0
	if !s.WakeAt.IsZero() {
		wakeAt = s.WakeAt.UTC().Format(time.RFC3339Nano)
	}
	if s.WakeReported {
		reported = 1
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO node_power (agent_id, action, requested_by, requested_at, wake_by, wake_at, wake_reported)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (agent_id) DO UPDATE SET
			action = excluded.action, requested_by = excluded.requested_by, requested_at = excluded.requested_at,
			wake_by = excluded.wake_by, wake_at = excluded.wake_at, wake_reported = excluded.wake_reported`,
		id, s.Action, s.By, s.At.UTC().Format(time.RFC3339Nano), s.WakeBy, wakeAt, reported); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{}, "node_power", key); err != nil {
		return err
	}
	return tx.Commit()
}

// noteConnFailure remembers that a server tried to connect and was not let in.
func (h *Hub) noteConnFailure(id, reason string) { h.power.noteConnFailure(id, reason) }

// powerConnChanged follows a node's connection. It does not block.
func (h *Hub) powerConnChanged(id string, connected bool) {
	ended, ok := h.power.connChanged(id, connected)
	if !ok {
		return
	}
	h.persistPower(id)
	if ended.WakeAt.IsZero() || ended.WakeReported {
		return
	}
	h.seen.put("power-woke/"+id, func(ctx context.Context) error {
		h.recordWake(ctx, ended.WakeBy, id, "connected")
		return nil
	})
}

// recordWake records how a Wake-on-LAN request ended.
func (h *Hub) recordWake(ctx context.Context, user, id, outcome string) {
	h.record(ctx, user, auth.EventNodePowerResult, id, outcome, auth.CodeNodePowerResult, "action", PowerWake, "outcome", outcome)
}

// expireWakes records the wake requests whose node did not connect in time.
func (h *Hub) expireWakes(ctx context.Context) {
	now := h.power.now()
	expired := map[string]string{} // node: who asked
	h.power.mu.Lock()
	for id, s := range h.power.planned {
		if !s.WakeAt.IsZero() && !s.WakeReported && now.Sub(s.WakeAt) > wakeLimit {
			s.WakeReported = true
			expired[id] = s.WakeBy
		}
	}
	h.power.mu.Unlock()
	for id, user := range expired {
		h.persistPower(id)
		h.recordWake(ctx, user, id, "timeout")
	}
}
