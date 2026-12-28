package automation

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
)

const (
	// MaxRunsPerAutomation bounds the stored run history per automation (ENG-6).
	MaxRunsPerAutomation = 200
	// MaxRunAge bounds how long run records are kept (ENG-6).
	MaxRunAge = 90 * 24 * time.Hour
)

// Outcome is the terminal status of a single automation run.
type Outcome string

const (
	OutcomeOK      Outcome = "ok"
	OutcomeFailed  Outcome = "failed"
	OutcomeSkipped Outcome = "skipped"
	OutcomeRefused Outcome = "refused"
)

// RunStep is one step's machine-readable result inside a Run. It never holds
// message content or command output (SEC-12).
type RunStep struct {
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
	Result string `json:"result"` // ok, failed, skipped, refused
	Code   string `json:"code,omitempty"`
}

// Run is the persisted record of a single automation execution (#1168).
type Run struct {
	ID           string    `json:"id"`
	AutomationID string    `json:"automation_id"`
	Version      int       `json:"version"`
	Owner        string    `json:"owner"`
	TriggerKind  string    `json:"trigger_kind"`
	TriggerRef   string    `json:"trigger_ref,omitempty"`
	Outcome      Outcome   `json:"outcome"`
	Steps        []RunStep `json:"steps"`
	StartedAt    time.Time `json:"started_at"`
	EndedAt      time.Time `json:"ended_at"`
}

func newRunID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// SetEnabled enables or disables a stored automation and records replication
// metadata (NODE-6).
func (s *Store) SetEnabled(ctx context.Context, id string, enabled bool) (Record, error) {
	return s.setEnabled(ctx, id, enabled, nil)
}

// Enable enables the automation only if it is still the one saved at seen, so
// that nobody enables a definition other than the one they looked at (SEC-4).
// It returns ErrChanged otherwise.
func (s *Store) Enable(ctx context.Context, id string, seen time.Time) (Record, error) {
	return s.setEnabled(ctx, id, true, &seen)
}

func (s *Store) setEnabled(ctx context.Context, id string, enabled bool, seen *time.Time) (Record, error) {
	now := s.now().UTC()
	var rec Record
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		rec, err = scanRecord(tx.QueryRowContext(ctx, selectRecord+` WHERE id = ?`, id).Scan)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if seen != nil && !rec.UpdatedAt.Equal(*seen) {
			return ErrChanged
		}
		val := 0
		if enabled {
			val = 1
		}
		rec.Definition.Enabled = enabled
		rec.UpdatedAt = now
		raw, err := encode(rec.Definition)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE automations SET enabled = ?, definition = ?, updated_at = ? WHERE id = ?`,
			val, string(raw), now.Format(time.RFC3339Nano), id); err != nil {
			return err
		}
		if !enabled {
			opts := storage.RecordOptions{Now: now}
			if err := storage.RecordWhereDeletes(ctx, tx, opts, "automation_keep_state", []string{"id"}, `automation_id = ?`, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM automation_keep_state WHERE automation_id = ?`, id); err != nil {
				return err
			}
		}
		return storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "automations", map[string]any{"id": id})
	})
	if err != nil {
		return Record{}, fmt.Errorf("set automation enabled: %w", err)
	}
	return rec, nil
}

// ClaimScheduleSlot atomically records slot as the last fired schedule slot
// for automationID and returns true if this slot had not yet been claimed.
// Keeping this in the replicated database ensures a hub restart or failover
// never fires the same scheduled slot twice (NODE-2, NODE-6).
func (s *Store) ClaimScheduleSlot(ctx context.Context, automationID, slot string) (bool, error) {
	now := s.now().UTC()
	claimed := false
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var prev string
		err := tx.QueryRowContext(ctx, `SELECT last_slot FROM automation_schedule_state WHERE automation_id = ?`, automationID).Scan(&prev)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil && prev == slot {
			return nil
		}
		stamp := now.Format(time.RFC3339Nano)
		if errors.Is(err, sql.ErrNoRows) {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO automation_schedule_state (automation_id, last_slot, updated_at) VALUES (?, ?, ?)`,
				automationID, slot, stamp); err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx,
				`UPDATE automation_schedule_state SET last_slot = ?, updated_at = ? WHERE automation_id = ?`,
				slot, stamp, automationID); err != nil {
				return err
			}
		}
		claimed = true
		return storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "automation_schedule_state", map[string]any{"automation_id": automationID})
	})
	if err != nil {
		return false, fmt.Errorf("claim schedule slot: %w", err)
	}
	return claimed, nil
}

// RecordRun persists a Run and prunes history beyond MaxRunsPerAutomation and
// MaxRunAge (ENG-6).
func (s *Store) RecordRun(ctx context.Context, run Run) (Run, error) {
	if run.ID == "" {
		run.ID = newRunID()
	}
	if run.StartedAt.IsZero() {
		run.StartedAt = s.now().UTC()
	}
	if run.EndedAt.IsZero() {
		run.EndedAt = run.StartedAt
	}
	if run.Steps == nil {
		run.Steps = []RunStep{}
	}
	stepsJSON, err := json.Marshal(run.Steps)
	if err != nil {
		return Run{}, fmt.Errorf("encode run steps: %w", err)
	}
	now := s.now().UTC()
	cutoff := now.Add(-MaxRunAge).Format(time.RFC3339Nano)
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO automation_runs (id, automation_id, version, owner, trigger_kind, trigger_ref, outcome, steps, started_at, ended_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			run.ID, run.AutomationID, run.Version, run.Owner, run.TriggerKind, run.TriggerRef,
			string(run.Outcome), string(stepsJSON),
			run.StartedAt.UTC().Format(time.RFC3339Nano), run.EndedAt.UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
		if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "automation_runs", map[string]any{"id": run.ID}); err != nil {
			return err
		}
		// Prune runs older than MaxRunAge.
		if err := storage.RecordWhereDeletes(ctx, tx, storage.RecordOptions{Now: now}, "automation_runs", []string{"id"},
			`automation_id = ? AND started_at < ?`, run.AutomationID, cutoff); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM automation_runs WHERE automation_id = ? AND started_at < ?`,
			run.AutomationID, cutoff); err != nil {
			return err
		}
		// Prune runs beyond MaxRunsPerAutomation (keep newest).
		rows, err := tx.QueryContext(ctx,
			`SELECT id FROM automation_runs WHERE automation_id = ? ORDER BY started_at DESC, id DESC`,
			run.AutomationID)
		if err != nil {
			return err
		}
		var excess []string
		for idx := 0; rows.Next(); idx++ {
			var oldID string
			if err := rows.Scan(&oldID); err != nil {
				_ = rows.Close()
				return err
			}
			if idx >= MaxRunsPerAutomation {
				excess = append(excess, oldID)
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()
		for _, oldID := range excess {
			if _, err := tx.ExecContext(ctx, `DELETE FROM automation_runs WHERE id = ?`, oldID); err != nil {
				return err
			}
			if err := storage.RecordRowDelete(ctx, tx, storage.RecordOptions{Now: now}, "automation_runs", map[string]any{"id": oldID}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Run{}, fmt.Errorf("record automation run: %w", err)
	}
	return run, nil
}

// ListRuns returns up to limit runs for automationID, newest first.
func (s *Store) ListRuns(ctx context.Context, automationID string, limit int) ([]Run, error) {
	if limit <= 0 || limit > MaxRunsPerAutomation {
		limit = MaxRunsPerAutomation
	}
	rows, err := s.read.QueryContext(ctx,
		`SELECT id, automation_id, version, owner, trigger_kind, trigger_ref, outcome, steps, started_at, ended_at
		 FROM automation_runs WHERE automation_id = ? ORDER BY started_at DESC, id DESC LIMIT ?`,
		automationID, limit)
	if err != nil {
		return nil, fmt.Errorf("list automation runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Run
	for rows.Next() {
		var r Run
		var outcome, stepsJSON, started, ended string
		if err := rows.Scan(&r.ID, &r.AutomationID, &r.Version, &r.Owner, &r.TriggerKind, &r.TriggerRef,
			&outcome, &stepsJSON, &started, &ended); err != nil {
			return nil, fmt.Errorf("scan automation run: %w", err)
		}
		r.Outcome = Outcome(outcome)
		_ = json.Unmarshal([]byte(stepsJSON), &r.Steps)
		if r.Steps == nil {
			r.Steps = []RunStep{}
		}
		r.StartedAt, _ = time.Parse(time.RFC3339Nano, started)
		r.EndedAt, _ = time.Parse(time.RFC3339Nano, ended)
		out = append(out, r)
	}
	return out, rows.Err()
}
