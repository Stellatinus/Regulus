package automation

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
)

// KeepState records a requirement that was started for an automation run under
// whenOff="keep" and must be stopped again after the run or on recovery after
// a hub restart or failover (NODE-6, #1169).
type KeepState struct {
	ID           string    `json:"id"`
	RunID        string    `json:"run_id"`
	AutomationID string    `json:"automation_id"`
	NodeID       string    `json:"node_id"`
	Kind         string    `json:"kind"`
	Name         string    `json:"name"`
	CreatedAt    time.Time `json:"created_at"`
	// FailedAt is when stopping it first failed; zero while none did.
	FailedAt time.Time `json:"failed_at,omitzero"`
}

// SaveKeepState persists a keep-state entry before starting the required unit.
func (s *Store) SaveKeepState(ctx context.Context, ks KeepState) (KeepState, error) {
	if ks.ID == "" {
		ks.ID = newRunID()
	}
	if ks.CreatedAt.IsZero() {
		ks.CreatedAt = s.now().UTC()
	}
	now := s.now().UTC()
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO automation_keep_state (id, run_id, automation_id, node_id, kind, name, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			ks.ID, ks.RunID, ks.AutomationID, ks.NodeID, ks.Kind, ks.Name,
			ks.CreatedAt.UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
		return storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "automation_keep_state", map[string]any{"id": ks.ID})
	})
	if err != nil {
		return KeepState{}, fmt.Errorf("save keep state: %w", err)
	}
	return ks, nil
}

// MarkKeepStateFailed records that stopping it failed at at.
func (s *Store) MarkKeepStateFailed(ctx context.Context, id string, at time.Time) error {
	now := s.now().UTC()
	return s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE automation_keep_state SET failed_at = ? WHERE id = ?`,
			at.UTC().Format(time.RFC3339Nano), id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		return storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "automation_keep_state", map[string]any{"id": id})
	})
}

// DeleteKeepState removes a keep-state entry after the requirement has been
// restored to stopped.
func (s *Store) DeleteKeepState(ctx context.Context, id string) error {
	now := s.now().UTC()
	return s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM automation_keep_state WHERE id = ?`, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		return storage.RecordRowDelete(ctx, tx, storage.RecordOptions{Now: now}, "automation_keep_state", map[string]any{"id": id})
	})
}

// DeleteKeepStatesForTarget removes any pending keep-state entries for
// (nodeID, kind, name), used when a later start action claims the target (#1298).
func (s *Store) DeleteKeepStatesForTarget(ctx context.Context, nodeID, kind, name string) error {
	now := s.now().UTC()
	return s.inTx(ctx, func(tx *sql.Tx) error {
		opts := storage.RecordOptions{Now: now}
		if err := storage.RecordWhereDeletes(ctx, tx, opts, "automation_keep_state", []string{"id"},
			`node_id = ? AND kind = ? AND name = ?`, nodeID, kind, name); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx,
			`DELETE FROM automation_keep_state WHERE node_id = ? AND kind = ? AND name = ?`,
			nodeID, kind, name)
		return err
	})
}

// ListKeepStates returns all pending keep-state entries ordered oldest-first.
func (s *Store) ListKeepStates(ctx context.Context) ([]KeepState, error) {
	rows, err := s.read.QueryContext(ctx,
		`SELECT id, run_id, automation_id, node_id, kind, name, created_at, failed_at
		 FROM automation_keep_state ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list keep states: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []KeepState
	for rows.Next() {
		var ks KeepState
		var created, failed string
		if err := rows.Scan(&ks.ID, &ks.RunID, &ks.AutomationID, &ks.NodeID, &ks.Kind, &ks.Name, &created, &failed); err != nil {
			return nil, fmt.Errorf("scan keep state: %w", err)
		}
		ks.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		ks.FailedAt, _ = time.Parse(time.RFC3339Nano, failed)
		out = append(out, ks)
	}
	return out, rows.Err()
}
