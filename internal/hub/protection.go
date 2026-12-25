package hub

import (
	"context"
	"database/sql"
	"sync"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/managers"
	"github.com/CodexCircle/Regulus/internal/storage"
)

const (
	maxReportedManagers   = 32      // ENG-6
	maxManagerObsBytes    = 16 << 10 // ENG-6
)

type protectionChangedEvent struct {
	Type     string            `json:"type"`
	ID       string            `json:"id"`
	Managers []managers.Report `json:"managers"`
}

// protectionStore stores the latest detected protection manager states per
// server in memory and in the replicated protection_states table (#762).
type protectionStore struct {
	db     *sql.DB
	driver string

	mu    sync.RWMutex
	nodes map[string][]managers.Report
}

func newProtectionStore(db *sql.DB, driver string) *protectionStore {
	return &protectionStore{
		db:     db,
		driver: driver,
		nodes:  map[string][]managers.Report{},
	}
}

func (p *protectionStore) Set(ctx context.Context, nodeID string, reports []managers.Report, at time.Time) (bool, error) {
	if nodeID == "" {
		return false, nil
	}
	cp := make([]managers.Report, len(reports))
	copy(cp, reports)

	p.mu.Lock()
	prev := p.nodes[nodeID]
	changed := !reportsEqual(prev, cp)
	p.nodes[nodeID] = cp
	p.mu.Unlock()

	if !changed || p.db == nil {
		return changed, nil
	}
	nowStr := at.UTC().Format(time.RFC3339Nano)
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return changed, err
	}
	defer func() { _ = tx.Rollback() }()

	rec, err := storage.ShouldRecordReplication(ctx, tx)
	if err != nil {
		return changed, err
	}
	for _, r := range cp {
		_, err := tx.ExecContext(ctx, `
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
		`, nodeID, r.Manager, r.Backend, r.Version, string(r.State), r.BackendChanged, r.PreviousBackend, r.ObservationJSON, nowStr)
		if err != nil {
			return changed, err
		}
		if rec {
			if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: at.UTC()}, "protection_states", map[string]any{
				"node_id": nodeID,
				"manager": r.Manager,
			}); err != nil {
				return changed, err
			}
		}
	}
	return changed, tx.Commit()
}

func (p *protectionStore) Get(nodeID string) []managers.Report {
	p.mu.RLock()
	defer p.mu.RUnlock()
	src := p.nodes[nodeID]
	if len(src) == 0 {
		return nil
	}
	out := make([]managers.Report, len(src))
	copy(out, src)
	return out
}

func reportsEqual(a, b []managers.Report) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sanitizeManagerStates(in []*agentv1.ManagerState) ([]managers.Report, bool) {
	if len(in) == 0 {
		return nil, false
	}
	truncated := false
	if len(in) > maxReportedManagers {
		in = in[:maxReportedManagers]
		truncated = true
	}
	out := make([]managers.Report, 0, len(in))
	for _, m := range in {
		if m == nil || m.GetManager() == "" {
			continue
		}
		rep := managers.FromProto(m)
		if len(rep.ObservationJSON) > maxManagerObsBytes {
			rep.ObservationJSON = ""
			truncated = true
		}
		out = append(out, rep)
	}
	return out, truncated
}

func (s *agentServer) noteManagers(sess *session, states []*agentv1.ManagerState, now time.Time) {
	if len(states) == 0 || sess == nil || sess.info.UpdateOnly {
		return
	}
	reports, truncated := sanitizeManagerStates(states)
	if truncated {
		s.logReportProblem(sess, "an agent reported too many managers or oversized observation; excess was dropped")
	}
	if len(reports) == 0 {
		return
	}
	if s.protection != nil {
		changed, err := s.protection.Set(context.Background(), sess.info.ID, reports, now)
		if err != nil {
			s.log.Warn("store protection manager states", "agent", sess.info.ID, "err", err)
			return
		}
		if !changed {
			return
		}
	}
	s.events.publish(protectionChangedEvent{
		Type:     "protection.changed",
		ID:       sess.info.ID,
		Managers: reports,
	})
}
