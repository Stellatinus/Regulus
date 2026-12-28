package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// MaxPluginEffectsPerPlugin caps the number of stored effect records per
// plugin (ENG-6, #1128). Over this cap new effects are refused without evicting
// existing records.
const MaxPluginEffectsPerPlugin = 200

// ErrPluginEffectsCapReached is returned when a plugin reaches
// MaxPluginEffectsPerPlugin.
var ErrPluginEffectsCapReached = errors.New("plugin effect record cap reached")

// PluginAPICounter records Host API call and denial counts for one plugin and
// operation (#1128).
type PluginAPICounter struct {
	PluginID     string `json:"plugin_id"`
	Op           string `json:"op"`
	Calls        int64  `json:"calls"`
	Denied       int64  `json:"denied"`
	LastCallAt   string `json:"last_call_at,omitempty"`
	LastDeniedAt string `json:"last_denied_at,omitempty"`
	LastAuditAt  string `json:"last_audit_at,omitempty"`
}

// PluginEffect records a single external change mediated by the Host API for a
// plugin, storing only identifiers and never values or content (SEC-12, #1128).
type PluginEffect struct {
	ID        string `json:"id"`
	PluginID  string `json:"plugin_id"`
	Op        string `json:"op"`
	TargetID  string `json:"target_id"`
	InverseOp string `json:"inverse_op,omitempty"`
	CreatedAt string `json:"created_at"`
}

// RecordPluginAPICall increments the call or denied counter for (pluginID, op).
// When allowed is false, it returns auditNeeded=true at most once per hour per
// (pluginID, op) with the current denied count (SEC-12, #1128).
func RecordPluginAPICall(ctx context.Context, db *sql.DB, pluginID, op string, allowed bool, now time.Time) (auditNeeded bool, deniedCount int64, err error) {
	if db == nil {
		return false, 0, errors.New("db is nil")
	}
	if pluginID == "" || op == "" {
		return false, 0, errors.New("pluginID and op are required")
	}
	ts := now.UTC().Format(time.RFC3339Nano)

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var calls, denied int64
	var lastCallAt, lastDeniedAt, lastAuditAt string
	err = tx.QueryRowContext(ctx,
		`SELECT calls, denied, last_call_at, last_denied_at, last_audit_at
		   FROM plugin_api_counters WHERE plugin_id = ? AND op = ?`,
		pluginID, op,
	).Scan(&calls, &denied, &lastCallAt, &lastDeniedAt, &lastAuditAt)

	inserted := false
	if errors.Is(err, sql.ErrNoRows) {
		inserted = true
		err = nil
	} else if err != nil {
		return false, 0, err
	}

	if allowed {
		calls++
		lastCallAt = ts
	} else {
		denied++
		lastDeniedAt = ts
		if lastAuditAt == "" {
			auditNeeded = true
		} else if parsed, perr := time.Parse(time.RFC3339Nano, lastAuditAt); perr != nil || now.UTC().Sub(parsed) >= time.Hour {
			auditNeeded = true
		}
		if auditNeeded {
			lastAuditAt = ts
		}
		deniedCount = denied
	}

	if inserted {
		_, err = tx.ExecContext(ctx,
			`INSERT INTO plugin_api_counters (plugin_id, op, calls, denied, last_call_at, last_denied_at, last_audit_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			pluginID, op, calls, denied, lastCallAt, lastDeniedAt, lastAuditAt,
		)
	} else {
		_, err = tx.ExecContext(ctx,
			`UPDATE plugin_api_counters
			    SET calls = ?, denied = ?, last_call_at = ?, last_denied_at = ?, last_audit_at = ?
			  WHERE plugin_id = ? AND op = ?`,
			calls, denied, lastCallAt, lastDeniedAt, lastAuditAt, pluginID, op,
		)
	}
	if err != nil {
		return false, 0, err
	}
	if err := tx.Commit(); err != nil {
		return false, 0, err
	}
	return auditNeeded, deniedCount, nil
}

// RecordPluginEffect stores a new effect record for pluginID unless the plugin
// has already reached MaxPluginEffectsPerPlugin (ENG-6).
func RecordPluginEffect(ctx context.Context, db *sql.DB, pluginID, op, targetID, inverseOp string, now time.Time) (PluginEffect, error) {
	if db == nil {
		return PluginEffect{}, errors.New("db is nil")
	}
	if pluginID == "" || op == "" || targetID == "" {
		return PluginEffect{}, errors.New("pluginID, op and targetID are required")
	}
	eff := PluginEffect{
		ID:        uuid.NewString(),
		PluginID:  pluginID,
		Op:        op,
		TargetID:  targetID,
		InverseOp: inverseOp,
		CreatedAt: now.UTC().Format(time.RFC3339Nano),
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return PluginEffect{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM plugin_effects WHERE plugin_id = ?`, pluginID).Scan(&count); err != nil {
		return PluginEffect{}, err
	}
	if count >= MaxPluginEffectsPerPlugin {
		return PluginEffect{}, fmt.Errorf("%w (%d)", ErrPluginEffectsCapReached, MaxPluginEffectsPerPlugin)
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO plugin_effects (id, plugin_id, op, target_id, inverse_op, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		eff.ID, eff.PluginID, eff.Op, eff.TargetID, eff.InverseOp, eff.CreatedAt,
	); err != nil {
		return PluginEffect{}, err
	}
	if err := tx.Commit(); err != nil {
		return PluginEffect{}, err
	}
	return eff, nil
}

// ListPluginMediation returns all Host API counters and effect records for pluginID.
func ListPluginMediation(ctx context.Context, db *sql.DB, pluginID string) ([]PluginAPICounter, []PluginEffect, error) {
	if db == nil {
		return nil, nil, errors.New("db is nil")
	}
	counters := []PluginAPICounter{}
	rows, err := db.QueryContext(ctx,
		`SELECT plugin_id, op, calls, denied, last_call_at, last_denied_at, last_audit_at
		   FROM plugin_api_counters
		  WHERE plugin_id = ?
		  ORDER BY op ASC`,
		pluginID,
	)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var c PluginAPICounter
		if err := rows.Scan(&c.PluginID, &c.Op, &c.Calls, &c.Denied, &c.LastCallAt, &c.LastDeniedAt, &c.LastAuditAt); err != nil {
			return nil, nil, err
		}
		counters = append(counters, c)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	effects := []PluginEffect{}
	erows, err := db.QueryContext(ctx,
		`SELECT id, plugin_id, op, target_id, inverse_op, created_at
		   FROM plugin_effects
		  WHERE plugin_id = ?
		  ORDER BY created_at DESC`,
		pluginID,
	)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = erows.Close() }()
	for erows.Next() {
		var e PluginEffect
		if err := erows.Scan(&e.ID, &e.PluginID, &e.Op, &e.TargetID, &e.InverseOp, &e.CreatedAt); err != nil {
			return nil, nil, err
		}
		effects = append(effects, e)
	}
	if err := erows.Err(); err != nil {
		return nil, nil, err
	}
	return counters, effects, nil
}

// GetPluginEffect fetches one effect record for pluginID by effectID.
func GetPluginEffect(ctx context.Context, db *sql.DB, pluginID, effectID string) (PluginEffect, error) {
	if db == nil {
		return PluginEffect{}, errors.New("db is nil")
	}
	var e PluginEffect
	err := db.QueryRowContext(ctx,
		`SELECT id, plugin_id, op, target_id, inverse_op, created_at
		   FROM plugin_effects
		  WHERE plugin_id = ? AND id = ?`,
		pluginID, effectID,
	).Scan(&e.ID, &e.PluginID, &e.Op, &e.TargetID, &e.InverseOp, &e.CreatedAt)
	return e, err
}

// DeletePluginEffect removes one effect record for pluginID by effectID.
func DeletePluginEffect(ctx context.Context, db *sql.DB, pluginID, effectID string) error {
	if db == nil {
		return errors.New("db is nil")
	}
	_, err := db.ExecContext(ctx, `DELETE FROM plugin_effects WHERE plugin_id = ? AND id = ?`, pluginID, effectID)
	return err
}
