package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// clusterRegistry reads and updates the hub database's cluster topology and
// per-node role registry (#1248, NODE-2, NODE-3).
type clusterRegistry struct {
	db *storage.HubDB
}

func newClusterRegistry(db *storage.HubDB) *clusterRegistry {
	if db == nil {
		return nil
	}
	return &clusterRegistry{db: db}
}

// stateFor returns role, pure_hub, term, and the ordered hub list for nodeID
// from the hub database. If no rows exist yet, it falls back to defaults
// ("hub" for BuiltinAgentID, "agent" otherwise; term 1; empty hub list).
func (r *clusterRegistry) stateFor(ctx context.Context, nodeID string) (role string, pureHub bool, term uint64, hubs []*agentv1.HubEndpoint) {
	role = string(noderole.RoleAgent)
	if nodeID == BuiltinAgentID {
		role = string(noderole.RoleHub)
	}
	term = 1
	if r == nil || r.db == nil || r.db.Read == nil {
		return role, false, term, nil
	}

	var rawTerm int64
	var hubsJSON string
	err := r.db.Read.QueryRowContext(ctx,
		`SELECT term, hubs_json FROM cluster_state WHERE id = 1`,
	).Scan(&rawTerm, &hubsJSON)
	if err == nil {
		if rawTerm > 0 {
			term = uint64(rawTerm)
		}
		var stored []noderole.HubEndpoint
		if json.Unmarshal([]byte(hubsJSON), &stored) == nil {
			for _, ep := range stored {
				if ep.ID == "" && ep.Address == "" {
					continue
				}
				hubs = append(hubs, &agentv1.HubEndpoint{
					HubId:   ep.ID,
					Address: ep.Address,
				})
			}
		}
	}

	var dbRole string
	var dbPure int
	err = r.db.Read.QueryRowContext(ctx,
		`SELECT role, pure_hub FROM cluster_nodes WHERE node_id = ?`,
		nodeID,
	).Scan(&dbRole, &dbPure)
	if err == nil {
		if dbRole != "" {
			role = dbRole
		}
		pureHub = dbPure != 0
	}
	return role, pureHub, term, hubs
}

// setClusterState stores the cluster term and ordered hub endpoint list. A
// term lower than the stored term is refused (NODE-2). A nil list keeps the
// stored one; an empty, non-nil list clears it.
func (r *clusterRegistry) setClusterState(ctx context.Context, term uint64, hubs []noderole.HubEndpoint) error {
	if r == nil || r.db == nil || r.db.Write == nil {
		return errors.New("cluster registry is not available")
	}
	if term == 0 {
		return errors.New("term must be >= 1")
	}
	at := time.Now().UTC()
	now := at.Format(time.RFC3339Nano)
	tx, err := r.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var cur int64
	hubsJSON := "[]"
	err = tx.QueryRowContext(ctx, `SELECT term, hubs_json FROM cluster_state WHERE id = 1`).Scan(&cur, &hubsJSON)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && int64(term) < cur {
		return fmt.Errorf("stale term %d (current is %d)", term, cur)
	}
	if hubs != nil {
		b, err := json.Marshal(hubs)
		if err != nil {
			return err
		}
		hubsJSON = string(b)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO cluster_state (id, term, hubs_json, updated_at)
		VALUES (1, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			term = excluded.term,
			hubs_json = excluded.hubs_json,
			updated_at = excluded.updated_at
	`, int64(term), hubsJSON, now); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: at}, "cluster_state", map[string]any{"id": 1}); err != nil {
		return err
	}
	return tx.Commit()
}

// setNodeRole stores a node's role and pure_hub flag in the hub database.
func (r *clusterRegistry) setNodeRole(ctx context.Context, nodeID string, role noderole.Role, pureHub bool) error {
	if r == nil || r.db == nil || r.db.Write == nil {
		return errors.New("cluster registry is not available")
	}
	if nodeID == "" {
		return errors.New("node_id is required")
	}
	switch role {
	case noderole.RoleAgent, noderole.RoleHub, noderole.RoleHubRedundant, noderole.Role("candidate"):
	default:
		return fmt.Errorf("invalid node role %q", role)
	}
	if !noderole.IsHubRole(role) && pureHub {
		return errors.New("pure_hub is only valid for hub roles")
	}
	pure := 0
	if pureHub {
		pure = 1
	}
	at := time.Now().UTC()
	tx, err := r.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO cluster_nodes (node_id, role, pure_hub, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (node_id) DO UPDATE SET
			role = excluded.role,
			pure_hub = excluded.pure_hub,
			updated_at = excluded.updated_at
	`, nodeID, string(role), pure, at.Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: at}, "cluster_nodes", map[string]any{"node_id": nodeID}); err != nil {
		return err
	}
	return tx.Commit()
}

// clusterStateTimeout bounds the publication of a new cluster state to the
// connected agents.
const clusterStateTimeout = 30 * time.Second

// syncClusterRegistry copies what this hub's own node state record says (role,
// pure_hub, term, ordered hub list) into the replicated registry. Only an
// active hub writes: a redundant hub or a demoted one holds a copy of the
// active hub's registry. A term below the stored one is refused (NODE-2).
func (h *Hub) syncClusterRegistry(ctx context.Context, st noderole.State) error {
	if h.cluster == nil || (st.Role != "" && st.Role != noderole.RoleHub) {
		return nil
	}
	var errs []error
	if st.Term > 0 {
		errs = append(errs, h.cluster.setClusterState(ctx, st.Term, st.Hubs))
	}
	if st.Role == noderole.RoleHub {
		errs = append(errs, h.cluster.setNodeRole(ctx, BuiltinAgentID, st.Role, st.PureHub))
	}
	return errors.Join(errs...)
}

// seedClusterRegistry brings the registry up to date at startup: an
// installation that had its term, hub list or pure_hub before the registry
// existed has them only in the node state record (UPD-1). A failure leaves the
// stored registry as it is and does not stop the hub.
func (h *Hub) seedClusterRegistry(ctx context.Context) {
	st, ok, err := noderole.NewStore(h.cfg.DataDir).Load()
	if err == nil && ok {
		err = h.syncClusterRegistry(ctx, st)
	}
	if err != nil && h.log != nil {
		h.log.Warn("cluster registry not updated from the node state", "err", err)
	}
}

// pushClusterState sends Command_UpdateClusterState to the named connected
// agents (or all connected agents when nodeIDs is empty) that reported
// supports_cluster_state (#1248).
func (s *agentServer) pushClusterState(ctx context.Context, nodeIDs ...string) {
	if s == nil {
		return
	}
	var targets []string
	if len(nodeIDs) > 0 {
		targets = nodeIDs
	} else {
		for _, a := range s.agents() {
			if a.SupportsClusterState {
				targets = append(targets, a.ID)
			}
		}
	}
	for _, id := range targets {
		role, pureHub, term, hubs := s.clusterStateFor(id)
		cmd := &agentv1.Command{
			Kind: &agentv1.Command_UpdateClusterState{
				UpdateClusterState: &agentv1.UpdateClusterState{
					Role:    role,
					PureHub: pureHub,
					Term:    term,
					Hubs:    hubs,
				},
			},
		}
		if _, err := s.sendCommand(ctx, id, cmd); err != nil && s.log != nil {
			s.log.Debug("push cluster state skipped or failed", "agent", id, "err", err)
		}
	}
}

// SetClusterState updates the cluster term and ordered hub list in the hub
// registry and pushes UpdateClusterState to all connected capable agents.
func (h *Hub) SetClusterState(ctx context.Context, term uint64, hubs []noderole.HubEndpoint) error {
	if h == nil || h.cluster == nil {
		return errors.New("cluster registry is not available")
	}
	if err := h.cluster.setClusterState(ctx, term, hubs); err != nil {
		return err
	}
	if h.agents != nil {
		h.agents.pushClusterState(ctx)
	}
	return nil
}

// SetNodeClusterRole updates a node's role and pure_hub flag in the hub
// registry and pushes UpdateClusterState to that node if connected and capable.
func (h *Hub) SetNodeClusterRole(ctx context.Context, nodeID string, role noderole.Role, pureHub bool) error {
	if h == nil || h.cluster == nil {
		return errors.New("cluster registry is not available")
	}
	if err := h.cluster.setNodeRole(ctx, nodeID, role, pureHub); err != nil {
		return err
	}
	if h.agents != nil {
		h.agents.pushClusterState(ctx, nodeID)
	}
	return nil
}

var errNodeTypeFixed = errors.New("hub node type is fixed by its role")

// isValidNodeType reports whether t is a known non-hub node type or empty (unset).
func isValidNodeType(t string) bool {
	switch t {
	case "", "compute", "generic", "proxy", "storage", "dev-ai":
		return true
	default:
		return false
	}
}

// nodeTypes returns the effective node_type for every node in cluster_nodes.
// Hub roles always map to "hub" or "hub-backup"; agent nodes return their
// stored node_type (empty when unset).
func (r *clusterRegistry) nodeTypes(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	if r == nil || r.db == nil || r.db.Read == nil {
		return out, nil
	}
	rows, err := r.db.Read.QueryContext(ctx, `SELECT node_id, role, node_type FROM cluster_nodes`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, role, nt string
		if err := rows.Scan(&id, &role, &nt); err != nil {
			return nil, err
		}
		switch role {
		case string(noderole.RoleHub):
			out[id] = "hub"
		case string(noderole.RoleHubRedundant):
			out[id] = "hub-backup"
		default:
			if nt != "" {
				out[id] = nt
			}
		}
	}
	return out, rows.Err()
}

// setNodeType stores a node's display/preset type in cluster_nodes (#1014, NODE-3).
// Hub nodes keep their role-derived type and cannot be overridden.
func (r *clusterRegistry) setNodeType(ctx context.Context, nodeID, nodeType string) error {
	if r == nil || r.db == nil || r.db.Write == nil {
		return errors.New("cluster registry is not available")
	}
	if nodeID == "" {
		return errors.New("node_id is required")
	}
	if nodeID == BuiltinAgentID {
		return errNodeTypeFixed
	}
	if !isValidNodeType(nodeType) {
		return fmt.Errorf("invalid node type %q", nodeType)
	}
	at := time.Now().UTC()
	tx, err := r.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var existingRole string
	err = tx.QueryRowContext(ctx, `SELECT role FROM cluster_nodes WHERE node_id = ?`, nodeID).Scan(&existingRole)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if existingRole == string(noderole.RoleHub) || existingRole == string(noderole.RoleHubRedundant) {
		return errNodeTypeFixed
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO cluster_nodes (node_id, role, pure_hub, node_type, updated_at)
		VALUES (?, ?, 0, ?, ?)
		ON CONFLICT (node_id) DO UPDATE SET
			node_type = excluded.node_type,
			updated_at = excluded.updated_at
	`, nodeID, string(noderole.RoleAgent), nodeType, at.Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: at}, "cluster_nodes", map[string]any{"node_id": nodeID}); err != nil {
		return err
	}
	return tx.Commit()
}

// NodeTypes implements nodeTypeSource for GET /api/agents (#1014).
func (h *Hub) NodeTypes(ctx context.Context) (map[string]string, error) {
	if h == nil || h.cluster == nil {
		return map[string]string{}, nil
	}
	return h.cluster.nodeTypes(ctx)
}

// SetNodeType implements nodeTypeSetter for PUT /api/agents/{id}/node-type (#1014).
func (h *Hub) SetNodeType(ctx context.Context, nodeID, nodeType string) error {
	if h == nil || h.cluster == nil {
		return errors.New("cluster registry is not available")
	}
	return h.cluster.setNodeType(ctx, nodeID, nodeType)
}
