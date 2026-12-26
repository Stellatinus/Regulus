// forget.go is the hub side of forgetting a revoked server (#652): what is
// deleted with the registry row, and what is kept and detached. The rules are
// in docs/decisions/fleet/agents/0652-forget-a-revoked-server.md.

package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/fleet"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// Codes of the answers of the forget endpoint (the dashboard words them).
const (
	codeAgentNotRevoked = "agent_not_revoked"
	codeForgetName      = "agent_forget_name"
)

func forgetCodes() []string { return []string{codeAgentNotRevoked, codeForgetName} }

// forgetDeletes are the tables whose rows only make sense with the server:
// they are deleted with it. Every statement takes the id of the server.
var forgetDeletes = []string{
	`DELETE FROM metric_buckets WHERE agent_id = ?`,
	`DELETE FROM alert_dismissals WHERE alert_id IN (SELECT id FROM alerts WHERE agent_id = ?)`,
	`DELETE FROM alerts WHERE agent_id = ?`,
	`DELETE FROM node_ssh WHERE agent_id = ?`,
	`DELETE FROM app_tokens WHERE node_id = ?`,
	`DELETE FROM agent_inventory WHERE agent_id = ?`,
	`DELETE FROM node_power WHERE agent_id = ?`,
	`DELETE FROM smart_agents WHERE agent_id = ?`,
	`DELETE FROM disk_usage_agents WHERE agent_id = ?`,
	`DELETE FROM service_io_totals WHERE agent_id = ?`,
	`DELETE FROM service_io_samples WHERE agent_id = ?`,
	`DELETE FROM service_disk_space WHERE agent_id = ?`,
	`DELETE FROM protection_states WHERE node_id = ?`,
	`DELETE FROM cluster_nodes WHERE node_id = ?`,
}

// forgetSlotTables hold rows keyed by a disk's identity key; the key of a disk
// that cannot be identified is "slot:<server>:<device>", so these rows are
// tracked on that server only and go with it.
var forgetSlotTables = []string{
	"disk_events", "disk_metadata", "disk_io_totals", "disk_io_samples", "smart_samples", "smart_disks", "disks",
}

// forgetDetached name the columns of the disk history that hold a server id
// and are rewritten to the detached id: the disk stays, the server is gone.
var forgetDetached = []string{
	`UPDATE disks SET agent_id = ?, present = 0 WHERE agent_id = ?`,
	`UPDATE disk_events SET agent_id = ? WHERE agent_id = ?`,
	`UPDATE disk_events SET from_agent = ? WHERE from_agent = ?`,
	`UPDATE disk_events SET to_agent = ? WHERE to_agent = ?`,
	`UPDATE disk_moves SET from_agent = ? WHERE from_agent = ?`,
	`UPDATE disk_moves SET to_agent = ? WHERE to_agent = ?`,
	`UPDATE disk_io_totals SET agent_id = ? WHERE agent_id = ?`,
	`UPDATE disk_io_samples SET agent_id = ? WHERE agent_id = ?`,
	`UPDATE smart_disks SET agent_id = ? WHERE agent_id = ?`,
	`UPDATE smart_samples SET agent_id = ? WHERE agent_id = ?`,
}

// ForgetAgent forgets a revoked server: its record and what only made sense
// with it are deleted, the identity history of its disks stays, detached from
// it (fleet.DetachedID). confirmName is the name typed by the administrator.
// The audit log is not rewritten.
func (h *Hub) ForgetAgent(ctx context.Context, by, id, confirmName string) error {
	if id == BuiltinAgentID {
		return fleet.ErrNotFound
	}
	// The apps update policy is one setting with a key per server; it is
	// changed under the lock its other writers take.
	h.appsPolicyMu.Lock()
	defer h.appsPolicyMu.Unlock()
	if err := h.fleet.Forget(ctx, by, id, confirmName, forgetStorage); err != nil {
		return err
	}
	h.appAPI.purgeNode(id)
	return nil
}

// forgetStorage is the fleet.Detacher of the hub's tables.
func forgetStorage(ctx context.Context, tx *sql.Tx, id, detached string) error {
	// A server id is made of lower-case letters, digits and "-"; anything else
	// would be a pattern in the LIKE below, so it is refused, not escaped.
	if id == "" || strings.ContainsAny(id, `%_\`) {
		return errors.New("not the id of an enrolled server")
	}
	slotPrefix := "slot:" + id + ":%"

	// A disk that cannot be identified is tracked on this server only: it is
	// removed with its history.
	for _, t := range forgetSlotTables {
		if class, ok := storage.ClassifyTable(t); ok && class.ShouldReplicate() {
			pkCol := "identity_key"
			if t == "disk_events" {
				pkCol = "id"
			}
			if err := storage.RecordWhereDeletes(ctx, tx, storage.RecordOptions{}, t, []string{pkCol}, `identity_key LIKE ?`, slotPrefix); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+t+` WHERE identity_key LIKE ?`, slotPrefix); err != nil {
			return err
		}
	}
	// The disks that can be identified were on this server: they are not seen
	// anywhere now, which is what the log of a disk that disappeared says.
	now := time.Now()
	stamp := now.UTC().Format(time.RFC3339)
	opts := storage.RecordOptions{Now: now}
	rows, err := tx.QueryContext(ctx, `SELECT identity_key FROM disks WHERE agent_id = ? AND identifiable = 1 AND present = 1`, id)
	if err != nil {
		return err
	}
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			_ = rows.Close()
			return err
		}
		keys = append(keys, k)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, k := range keys {
		res, err := tx.ExecContext(ctx,
			`UPDATE disk_metadata SET status = 'not_seen' WHERE identity_key = ? AND status = 'active'`, k)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			if err := storage.RecordRowUpsert(ctx, tx, opts, "disk_metadata", map[string]any{"identity_key": k}); err != nil {
				return err
			}
		}
		var eventID int64
		if err := tx.QueryRowContext(ctx,
			`INSERT INTO disk_events (at, identity_key, event, agent_id) VALUES (?, ?, 'not_seen', ?) RETURNING id`, stamp, k, detached).Scan(&eventID); err != nil {
			return err
		}
		if err := storage.RecordRowUpsert(ctx, tx, opts, "disk_events", map[string]any{"id": eventID}); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE disks SET contested_by = '' WHERE contested_by = ?`, id); err != nil {
		return err
	}
	for _, q := range forgetDetached {
		if _, err := tx.ExecContext(ctx, q, detached, id); err != nil {
			return err
		}
	}
	for _, d := range []struct {
		table, pk, where string
	}{
		{"disks", "identity_key", `agent_id = ?`},
		{"disk_events", "id", `agent_id = ?`},
		{"disk_events", "id", `from_agent = ?`},
		{"disk_events", "id", `to_agent = ?`},
		{"disk_moves", "id", `from_agent = ?`},
		{"disk_moves", "id", `to_agent = ?`},
		{"smart_disks", "identity_key", `agent_id = ?`},
	} {
		if err := storage.RecordWhereUpserts(ctx, tx, opts, d.table, []string{d.pk}, d.where, detached); err != nil {
			return err
		}
	}
	if err := storage.RecordWhereDeletes(ctx, tx, opts, "alert_dismissals", []string{"alert_id", "username"}, `alert_id IN (SELECT id FROM alerts WHERE agent_id = ?)`, id); err != nil {
		return err
	}
	for _, del := range []struct {
		table, pk string
	}{
		{"alerts", "id"},
		{"node_ssh", "agent_id"},
		{"agent_inventory", "agent_id"},
		{"node_power", "agent_id"},
		{"smart_agents", "agent_id"},
	} {
		if err := storage.RecordWhereDeletes(ctx, tx, opts, del.table, []string{del.pk}, `agent_id = ?`, id); err != nil {
			return err
		}
	}
	if err := storage.RecordWhereDeletes(ctx, tx, opts, "protection_states", []string{"node_id", "manager"}, `node_id = ?`, id); err != nil {
		return err
	}
	if err := storage.RecordWhereDeletes(ctx, tx, opts, "cluster_nodes", []string{"node_id"}, `node_id = ?`, id); err != nil {
		return err
	}
	if err := storage.RecordWhereDeletes(ctx, tx, opts, "app_tokens", []string{"app_id", "node_id"}, `node_id = ?`, id); err != nil {
		return err
	}
	for _, q := range forgetDeletes {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	return forgetAppsPolicy(ctx, tx, id)
}

// forgetAppsPolicy removes the update-policy overrides of the server's apps
// (keys "<server>/<app>" of the setting settingAppsUpdatePolicy, #845).
func forgetAppsPolicy(ctx context.Context, tx *sql.Tx, id string) error {
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, settingAppsUpdatePolicy).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var m map[string]bool
	if json.Unmarshal([]byte(raw), &m) != nil {
		return nil // not ours to repair
	}
	changed := false
	for k := range m {
		if strings.HasPrefix(k, id+"/") {
			delete(m, k)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE settings SET value = ? WHERE key = ?`, string(b), settingAppsUpdatePolicy); err != nil {
		return err
	}
	return storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{}, "settings", map[string]any{"key": settingAppsUpdatePolicy})
}

// forget is the handler of POST /api/agents/{id}/forget.
func (f fleetHandlers) forget(w http.ResponseWriter, r *http.Request) {
	if f.fleet == nil {
		http.NotFound(w, r)
		return
	}
	var req struct {
		ConfirmName string `json:"confirm_name"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	by, _ := auth.UserFrom(r.Context())
	err := f.fleet.ForgetAgent(r.Context(), by.Username, r.PathValue("id"), req.ConfirmName)
	switch {
	case errors.Is(err, fleet.ErrNotFound):
		writeJSONErrorCode(w, http.StatusNotFound, "no enrolled agent with this id", codeAgentNotEnrolled)
	case errors.Is(err, fleet.ErrNotRevoked):
		writeJSONErrorCode(w, http.StatusConflict, err.Error(), codeAgentNotRevoked)
	case errors.Is(err, fleet.ErrForgetName):
		writeJSONErrorCode(w, http.StatusBadRequest, err.Error(), codeForgetName)
	case err != nil:
		writeInternal(w)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
