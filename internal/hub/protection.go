package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/managers"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// Bounds on what an agent reports (ENG-6).
const (
	maxReportedManagers = 32
	maxManagerName      = 64
	maxManagerVersion   = 128
	maxManagerObsBytes  = 16 << 10
)

// protectionChangedEvent says that a server's protection managers changed. It
// carries no observation data: the live stream is open to anyone who may see
// the servers, and the data gets its own permission with its page (#766, SEC-1).
type protectionChangedEvent struct {
	Type     string            `json:"type"`
	ID       string            `json:"id"`
	Managers []managers.Report `json:"managers"`
}

// protectionStore keeps the latest detected protection manager states per
// server in the replicated protection_states table (#762). The table is the
// only copy, so a redundant hub or a restarted one has them (NODE-6).
type protectionStore struct {
	db *sql.DB
}

func newProtectionStore(db *sql.DB) *protectionStore { return &protectionStore{db: db} }

// Set replaces the server's states with reports (none removes them) and tells
// whether anything changed. A manager that is no longer reported is deleted,
// so a server never has more rows than one report may hold.
func (p *protectionStore) Set(ctx context.Context, nodeID string, reports []managers.Report, at time.Time) (bool, error) {
	if nodeID == "" {
		return false, nil
	}
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	old, err := readProtection(ctx, tx, nodeID)
	if err != nil {
		return false, err
	}
	want := slices.Clone(reports)
	slices.SortFunc(want, compareReports)
	if slices.Equal(old, want) {
		return false, nil
	}
	opts := storage.RecordOptions{Now: at.UTC()}
	for _, r := range old {
		if slices.ContainsFunc(want, func(w managers.Report) bool { return w.Manager == r.Manager }) {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM protection_states WHERE node_id = ? AND manager = ?`, nodeID, r.Manager); err != nil {
			return false, err
		}
		if err := storage.RecordRowDelete(ctx, tx, opts, "protection_states", map[string]any{"node_id": nodeID, "manager": r.Manager}); err != nil {
			return false, err
		}
	}
	stamp := at.UTC().Format(time.RFC3339Nano)
	for _, r := range want {
		if slices.Contains(old, r) {
			continue
		}
		changed := 0
		if r.BackendChanged {
			changed = 1
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO protection_states (node_id, manager, backend, version, state, backend_changed, previous_backend, observation_json, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (node_id, manager) DO UPDATE SET
				backend = excluded.backend,
				version = excluded.version,
				state = excluded.state,
				backend_changed = excluded.backend_changed,
				previous_backend = excluded.previous_backend,
				observation_json = excluded.observation_json,
				updated_at = excluded.updated_at
		`, nodeID, r.Manager, r.Backend, r.Version, string(r.State), changed, r.PreviousBackend, r.ObservationJSON, stamp); err != nil {
			return false, err
		}
		if err := storage.RecordRowUpsert(ctx, tx, opts, "protection_states", map[string]any{"node_id": nodeID, "manager": r.Manager}); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// Get returns the server's states by manager; none means not reported.
func (p *protectionStore) Get(ctx context.Context, nodeID string) ([]managers.Report, error) {
	return readProtection(ctx, p.db, nodeID)
}

func readProtection(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, nodeID string) ([]managers.Report, error) {
	rows, err := q.QueryContext(ctx, `SELECT manager, backend, version, state, backend_changed, previous_backend, observation_json
		FROM protection_states WHERE node_id = ?`, nodeID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []managers.Report
	for rows.Next() {
		var r managers.Report
		var changed int
		if err := rows.Scan(&r.Manager, &r.Backend, &r.Version, &r.State, &changed, &r.PreviousBackend, &r.ObservationJSON); err != nil {
			return nil, err
		}
		r.BackendChanged = changed != 0
		out = append(out, r)
	}
	// Sorted here: the two databases do not collate alike.
	slices.SortFunc(out, compareReports)
	return out, rows.Err()
}

func compareReports(a, b managers.Report) int {
	switch {
	case a.Manager < b.Manager:
		return -1
	case a.Manager > b.Manager:
		return 1
	}
	return 0
}

// sanitizeManagerStates bounds a report: too many managers, repeated or
// overlong names and oversized or unreadable observations are dropped, and
// truncated says so.
func sanitizeManagerStates(in []*agentv1.ManagerState) (out []managers.Report, truncated bool) {
	if len(in) > maxReportedManagers {
		in = in[:maxReportedManagers]
		truncated = true
	}
	seen := map[string]bool{}
	for _, m := range in {
		r := managers.FromProto(m)
		if r.Manager == "" || seen[r.Manager] {
			continue
		}
		if len(r.Manager) > maxManagerName || len(r.Backend) > maxManagerName || len(r.PreviousBackend) > maxManagerName ||
			len(r.State) > maxManagerName || len(r.Version) > maxManagerVersion {
			truncated = true
			continue
		}
		if r.ObservationJSON != "" && (len(r.ObservationJSON) > maxManagerObsBytes || !json.Valid([]byte(r.ObservationJSON))) {
			r.ObservationJSON = ""
			truncated = true
		}
		seen[r.Manager] = true
		out = append(out, r)
	}
	return out, truncated
}

// noteManagers stores what a heartbeat reports. A heartbeat without managers
// says nothing new: the agent sends them only when they changed.
func (s *agentServer) noteManagers(sess *session, states []*agentv1.ManagerState, now time.Time) {
	if len(states) == 0 || sess.info.UpdateOnly {
		return
	}
	reports, truncated := sanitizeManagerStates(states)
	if truncated {
		s.logReportProblem(sess, "an agent reported too many managers or an oversized or unreadable one; it was dropped")
	}
	if len(reports) > 0 {
		s.storeProtection(sess.info.ID, reports, now)
	}
}

// storeProtection writes the states off the agent's stream (seen.go) and
// publishes protection.changed once they are stored.
func (s *agentServer) storeProtection(nodeID string, reports []managers.Report, at time.Time) {
	if s.protection == nil {
		return
	}
	write := func(ctx context.Context) error {
		changed, err := s.protection.Set(ctx, nodeID, reports, at)
		if err != nil || !changed {
			return err
		}
		ev := protectionChangedEvent{Type: "protection.changed", ID: nodeID, Managers: make([]managers.Report, 0, len(reports))}
		for _, r := range reports {
			r.ObservationJSON = ""
			ev.Managers = append(ev.Managers, r)
		}
		s.events.publish(ev)
		return nil
	}
	if s.background != nil {
		s.background("protection/"+nodeID, write)
		return
	}
	if err := write(context.Background()); err != nil {
		s.log.Warn("store protection manager states", "agent", nodeID, "err", err)
	}
}

// confirmedBackendsWait bounds the read of the confirmed backends during the
// agent handshake.
const confirmedBackendsWait = 500 * time.Millisecond

// SetConfirmedBackend stores an administrator-confirmed backend for a node's
// manager in the replicated hub database (#1300, NODE-6).
func (p *protectionStore) SetConfirmedBackend(ctx context.Context, nodeID, manager, backend string, at time.Time) error {
	if p == nil || p.db == nil || nodeID == "" || manager == "" || backend == "" {
		return nil
	}
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	opts := storage.RecordOptions{Now: at.UTC()}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO node_confirmed_backends (node_id, manager, backend, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (node_id, manager) DO UPDATE SET
			backend = excluded.backend,
			updated_at = excluded.updated_at
	`, nodeID, manager, backend, at.UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, opts, "node_confirmed_backends", map[string]any{"node_id": nodeID, "manager": manager}); err != nil {
		return err
	}
	return tx.Commit()
}

// ConfirmedBackends returns the hub-stored confirmed manager -> backend map for nodeID (#1300).
func (p *protectionStore) ConfirmedBackends(ctx context.Context, nodeID string) (map[string]string, error) {
	if p == nil || p.db == nil || nodeID == "" {
		return nil, nil
	}
	rows, err := p.db.QueryContext(ctx, `SELECT manager, backend FROM node_confirmed_backends WHERE node_id = ?`, nodeID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var mgr, backend string
		if err := rows.Scan(&mgr, &backend); err != nil {
			return nil, err
		}
		if mgr != "" && backend != "" {
			out[mgr] = backend
		}
	}
	return out, rows.Err()
}

// ConfirmManagerBackend stores the administrator-confirmed backend for a
// node's manager in the hub database and pushes it to the connected node (#1300).
func (h *Hub) ConfirmManagerBackend(ctx context.Context, nodeID, manager, backend string) error {
	if h == nil || h.agents == nil || h.agents.protection == nil {
		return nil
	}
	if err := h.agents.protection.SetConfirmedBackend(ctx, nodeID, manager, backend, time.Now()); err != nil {
		return err
	}
	cmd := &agentv1.Command{
		Kind: &agentv1.Command_ConfirmManagerBackend{
			ConfirmManagerBackend: &agentv1.ConfirmManagerBackend{
				Manager: manager,
				Backend: backend,
			},
		},
	}
	_, _ = h.agents.sendCommand(ctx, nodeID, cmd)
	return nil
}
