// inventory.go keeps the latest inventory of each server (#62,
// docs/inventory.md): what its agent read about the machine (network,
// hardware, drivers, accounts, configuration), in the table agent_inventory,
// and serves it with GET /api/agents/{id}/inventory and POST .../refresh, both
// for inventory.system only and both audited. The agent side is
// internal/agent/inventory.go and the reading itself internal/inventory.
//
// After a connection the agent sends a header with its fingerprint; the hub
// compares it with the one of the snapshot it keeps, off the stream, and asks
// for a new snapshot only when they differ. An agent that never sent one (an
// older agent) is "not reported" and is never asked. A snapshot is written by
// the same writer as the agents' presence (seen.go), never on the stream.

package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/CodexCircle/Regulus/internal/storage"
	"google.golang.org/protobuf/proto"

	"github.com/CodexCircle/Regulus/internal/auth"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// The states of a server's inventory in the API.
const (
	InventoryReported    = "reported"     // a connected agent that sends it
	InventoryNotReported = "not_reported" // a connected agent that does not (older than #62)
	InventoryOffline     = "offline"      // not connected: what is stored, if anything
)

// Codes of the refusals of the inventory endpoints (hub.error.<code>).
const (
	codeInventoryUnavailable = "inventory_unavailable"
	codeInventoryOffline     = "inventory_offline"
	codeInventoryUpdateOnly  = "inventory_update_only"
	codeInventoryUnsupported = "inventory_not_supported"
	codeInventoryFailed      = "inventory_failed"
	codeInventoryTimeout     = "inventory_timeout"
)

func inventoryCodes() []string {
	return []string{codeInventoryUnavailable, codeInventoryOffline, codeInventoryUpdateOnly, codeInventoryUnsupported, codeInventoryFailed, codeInventoryTimeout}
}

// Errors of InventoryRefresh, each with its code.
var (
	ErrInventoryOffline     = errors.New("the server is not connected: its agent cannot be asked")
	ErrInventoryUpdateOnly  = errors.New("the agent of this server is too old and is connected only to be updated")
	ErrInventoryUnsupported = errors.New("the agent of this server does not report an inventory: update it")
	ErrInventoryFailed      = errors.New("the agent could not collect the inventory")
	ErrInventoryTimeout     = errors.New("the agent did not send the inventory in time")
)

const (
	// inventoryRefreshTimeout bounds a refresh asked from the dashboard.
	inventoryRefreshTimeout = 2 * time.Minute
	// inventoryAutoRefreshes is how many refreshes the hub itself asks for at
	// once (after a restart every agent reconnects with a header).
	inventoryAutoRefreshes = 4
	// maxFingerprint bounds what is kept of an agent's fingerprint.
	maxFingerprint = 128
)

// InventoryReport is what the hub knows of an agent's inventory on the
// current connection.
type InventoryReport struct {
	// Reported is true once the agent sent a header or a snapshot.
	Reported    bool
	Version     uint32
	Fingerprint string
}

// InventoryBody is the answer of the inventory endpoints.
type InventoryBody struct {
	Agent     string `json:"agent"`
	Connected bool   `json:"connected"`
	State     string `json:"state"`
	// CanRefresh: the agent is connected and reports an inventory.
	CanRefresh       bool       `json:"can_refresh"`
	InventoryVersion uint32     `json:"inventory_version,omitempty"`
	Trigger          string     `json:"trigger,omitempty"`
	CollectedAt      *time.Time `json:"collected_at"`
	ReceivedAt       *time.Time `json:"received_at"`
	// Snapshot is the InventorySnapshot in the protobuf JSON form (field names
	// as in the .proto, 64-bit numbers as strings); null when none is stored.
	Snapshot json.RawMessage `json:"snapshot"`
	// SecurityFacts is absent when the server's agent is not connected or
	// reported none. It is not part of the stored snapshot.
	SecurityFacts *SecurityFactsBody `json:"security_facts,omitempty"`
}

// SecurityFactsBody is what the agent reported of the security of its server
// (#721). A fact that is not there was not reported.
type SecurityFactsBody struct {
	UnattendedUpgrades *bool `json:"unattended_upgrades,omitempty"`
}

// InventoryControl is what the HTTP API needs for the inventory. *Hub
// implements it.
type InventoryControl interface {
	Inventory(ctx context.Context, user, agentID string) (InventoryBody, error)
	RefreshInventory(ctx context.Context, user, agentID string) (InventoryBody, error)
}

type inventoryRecord struct {
	version     uint32
	fingerprint string
	trigger     string
	collectedAt time.Time
	receivedAt  time.Time
	json        []byte
}

type inventoryWait struct {
	snap *agentv1.InventorySnapshot
	at   time.Time
}

type inventoryState struct {
	mu      sync.Mutex
	waiters map[string][]chan inventoryWait
	auto    chan struct{}
}

func newInventoryState() *inventoryState {
	return &inventoryState{waiters: map[string][]chan inventoryWait{}, auto: make(chan struct{}, inventoryAutoRefreshes)}
}

// noteInventory takes a snapshot or a header from the stream. It must not
// wait: the work is done by the writer and by a goroutine of its own.
func (s *agentServer) noteInventory(sess *session, snap *agentv1.InventorySnapshot, at time.Time) {
	if sess.info.UpdateOnly || snap.GetInventoryVersion() == 0 {
		return
	}
	if len(snap.Fingerprint) > maxFingerprint {
		snap.Fingerprint = snap.Fingerprint[:maxFingerprint]
	}
	s.mu.Lock()
	sess.info.Inventory = InventoryReport{Reported: true, Version: snap.GetInventoryVersion(), Fingerprint: snap.GetFingerprint()}
	s.mu.Unlock()
	if s.inventory != nil {
		s.inventory(sess.info.ID, snap, at)
	}
}

// onInventory is agentServer.inventory.
func (h *Hub) onInventory(agentID string, snap *agentv1.InventorySnapshot, at time.Time) {
	if snap.GetHeaderOnly() {
		go h.compareInventory(agentID, snap.GetInventoryVersion(), snap.GetFingerprint())
		return
	}
	h.inv.mu.Lock()
	for _, ch := range h.inv.waiters[agentID] {
		select {
		case ch <- inventoryWait{snap: snap, at: at}:
		default:
		}
	}
	h.inv.mu.Unlock()
	h.seen.put("inventory/"+agentID, func(ctx context.Context) error { return h.storeInventory(ctx, agentID, snap, at) })
}

// compareInventory asks a server that just connected for a new snapshot when
// the one stored is not the one it has.
func (h *Hub) compareInventory(agentID string, version uint32, fingerprint string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	rec, found, err := h.loadInventory(ctx, agentID)
	cancel()
	if err != nil {
		h.log.Warn("cannot read the stored inventory", "agent", agentID, "err", err)
		return
	}
	if found && rec.version == version && rec.fingerprint == fingerprint && fingerprint != "" {
		return
	}
	h.inv.auto <- struct{}{}
	defer func() { <-h.inv.auto }()
	ctx, cancel = context.WithTimeout(context.Background(), inventoryRefreshTimeout)
	defer cancel()
	res, err := h.agents.sendCommand(ctx, agentID, &agentv1.Command{Kind: &agentv1.Command_InventoryRefresh{InventoryRefresh: &agentv1.InventoryRefresh{}}})
	if err == nil && !res.GetSuccess() {
		err = errors.New(res.GetError())
	}
	if err != nil && !errors.Is(err, ErrAgentDisconnected) && !errors.Is(err, ErrAgentNotFound) {
		h.log.Warn("the agent did not send its inventory", "agent", agentID, "err", err)
	}
}

func inventoryJSON(snap *agentv1.InventorySnapshot) ([]byte, error) {
	return protojson.MarshalOptions{UseProtoNames: true}.Marshal(snap)
}

func (h *Hub) storeInventory(ctx context.Context, agentID string, snap *agentv1.InventorySnapshot, at time.Time) error {
	body, err := inventoryJSON(snap)
	if err != nil {
		return err
	}
	collected := at
	if ts := snap.GetCollectedAt(); ts.IsValid() {
		collected = ts.AsTime()
	}
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO agent_inventory (agent_id, inventory_version, fingerprint, trigger_kind, collected_at, received_at, size_bytes, snapshot_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (agent_id) DO UPDATE SET
			inventory_version = excluded.inventory_version, fingerprint = excluded.fingerprint, trigger_kind = excluded.trigger_kind,
			collected_at = excluded.collected_at, received_at = excluded.received_at, size_bytes = excluded.size_bytes,
			snapshot_json = excluded.snapshot_json`,
		agentID, int64(snap.GetInventoryVersion()), snap.GetFingerprint(), cutTrigger(snap.GetTrigger()),
		collected.UTC().Format(time.RFC3339Nano), at.UTC().Format(time.RFC3339Nano), int64(proto.Size(snap)), string(body)); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: at}, "agent_inventory", map[string]any{"agent_id": agentID}); err != nil {
		return err
	}
	return tx.Commit()
}

func cutTrigger(t string) string {
	switch t {
	case "request", "change", "start":
		return t
	}
	return ""
}

func (h *Hub) loadInventory(ctx context.Context, agentID string) (inventoryRecord, bool, error) {
	var r inventoryRecord
	var version int64
	var collected, received, body string
	err := h.db.QueryRowContext(ctx, `SELECT inventory_version, fingerprint, trigger_kind, collected_at, received_at, snapshot_json FROM agent_inventory WHERE agent_id = ?`, agentID).
		Scan(&version, &r.fingerprint, &r.trigger, &collected, &received, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	r.version = uint32(version) //nolint:gosec // written from a uint32
	r.collectedAt, _ = time.Parse(time.RFC3339Nano, collected)
	r.receivedAt, _ = time.Parse(time.RFC3339Nano, received)
	r.json = []byte(body)
	return r, true, nil
}

// inventoryBody describes what the hub has for agentID. ok is false for a
// server the hub does not know.
func (h *Hub) inventoryBody(ctx context.Context, agentID string, rec *inventoryRecord) (InventoryBody, bool, error) {
	b := InventoryBody{Agent: agentID, State: InventoryOffline}
	info, connected := h.agentInfo(agentID)
	if connected && !info.UpdateOnly {
		b.Connected = true
		b.State = InventoryNotReported
		if info.Inventory.Reported {
			b.State, b.CanRefresh = InventoryReported, true
		}
		if f := info.SecurityFacts; f != nil {
			b.SecurityFacts = &SecurityFactsBody{UnattendedUpgrades: f.UnattendedUpgrades}
		}
	}
	if rec == nil {
		r, found, err := h.loadInventory(ctx, agentID)
		if err != nil {
			return b, false, err
		}
		if found {
			rec = &r
		}
	}
	if rec != nil {
		c, r := rec.collectedAt.UTC(), rec.receivedAt.UTC()
		b.InventoryVersion, b.Trigger, b.CollectedAt, b.ReceivedAt, b.Snapshot = rec.version, rec.trigger, &c, &r, rec.json
		return b, true, nil
	}
	if connected || agentID == BuiltinAgentID {
		return b, true, nil
	}
	agents, err := h.fleet.Agents(ctx)
	if err != nil {
		return b, false, err
	}
	for _, a := range agents {
		if a.ID == agentID {
			return b, true, nil
		}
	}
	return b, false, nil
}

// Inventory returns the stored inventory of a server and records the read.
func (h *Hub) Inventory(ctx context.Context, user, agentID string) (InventoryBody, error) {
	b, ok, err := h.inventoryBody(ctx, agentID, nil)
	if err != nil {
		return b, err
	}
	if !ok {
		return b, ErrAgentNotFound
	}
	h.record(ctx, user, auth.EventInventoryRead, agentID, "inventory read", auth.CodeInventoryRead, "state", b.State)
	return b, nil
}

// RefreshInventory asks the agent for a new snapshot, waits for it and
// returns it. Every request is recorded, with how it ended.
func (h *Hub) RefreshInventory(ctx context.Context, user, agentID string) (InventoryBody, error) {
	outcome := "failed"
	defer func() {
		h.record(ctx, user, auth.EventInventoryRefresh, agentID, "inventory refresh: "+outcome, auth.CodeInventoryRefresh, "outcome", outcome)
	}()
	info, connected := h.agentInfo(agentID)
	switch {
	case !connected:
		if _, ok, err := h.inventoryBody(ctx, agentID, nil); err == nil && !ok {
			outcome = "not_found"
			return InventoryBody{}, ErrAgentNotFound
		}
		outcome = "offline"
		return InventoryBody{}, ErrInventoryOffline
	case info.UpdateOnly:
		outcome = "update_only"
		return InventoryBody{}, ErrInventoryUpdateOnly
	case !info.Inventory.Reported:
		outcome = "not_supported"
		return InventoryBody{}, ErrInventoryUnsupported
	}
	wait := make(chan inventoryWait, 1)
	h.inv.mu.Lock()
	h.inv.waiters[agentID] = append(h.inv.waiters[agentID], wait)
	h.inv.mu.Unlock()
	defer func() {
		h.inv.mu.Lock()
		list := h.inv.waiters[agentID]
		for i, ch := range list {
			if ch == wait {
				list = append(list[:i], list[i+1:]...)
				break
			}
		}
		if len(list) == 0 {
			delete(h.inv.waiters, agentID)
		} else {
			h.inv.waiters[agentID] = list
		}
		h.inv.mu.Unlock()
	}()
	cctx, cancel := context.WithTimeout(ctx, inventoryRefreshTimeout)
	defer cancel()
	res, err := h.agents.sendCommand(cctx, agentID, &agentv1.Command{Kind: &agentv1.Command_InventoryRefresh{InventoryRefresh: &agentv1.InventoryRefresh{}}})
	switch {
	case errors.Is(err, ErrAgentNotFound), errors.Is(err, ErrAgentDisconnected):
		outcome = "offline"
		return InventoryBody{}, ErrInventoryOffline
	case errors.Is(err, context.DeadlineExceeded):
		outcome = "timeout"
		return InventoryBody{}, ErrInventoryTimeout
	case err != nil:
		return InventoryBody{}, err
	case !res.GetSuccess():
		return InventoryBody{}, ErrInventoryFailed
	}
	// The snapshot comes before the answer on the stream, so it is normally
	// here already.
	select {
	case got := <-wait:
		body, err := inventoryJSON(got.snap)
		if err != nil {
			return InventoryBody{}, err
		}
		rec := &inventoryRecord{version: got.snap.GetInventoryVersion(), fingerprint: got.snap.GetFingerprint(), trigger: cutTrigger(got.snap.GetTrigger()), collectedAt: got.at, receivedAt: got.at, json: body}
		if ts := got.snap.GetCollectedAt(); ts.IsValid() {
			rec.collectedAt = ts.AsTime()
		}
		b, _, err := h.inventoryBody(ctx, agentID, rec)
		if err != nil {
			return b, err
		}
		outcome = "ok"
		return b, nil
	case <-time.After(5 * time.Second):
		outcome = "timeout"
		return InventoryBody{}, ErrInventoryTimeout
	}
}

// record writes an audit entry with its code, when the hub has accounts.
func (h *Hub) record(ctx context.Context, user, event, target, detail, code string, kv ...string) {
	if h.auth != nil {
		h.auth.RecordCode(ctx, user, event, target, detail, code, kv...)
	}
}

// ---- HTTP ----

type inventoryRoutes struct{ c InventoryControl }

func (ir inventoryRoutes) write(w http.ResponseWriter, b InventoryBody, err error) {
	switch {
	case ir.c == nil:
		writeJSONErrorCode(w, http.StatusNotFound, "the inventory is not available", codeInventoryUnavailable)
	case errors.Is(err, ErrAgentNotFound):
		writeJSONErrorCode(w, http.StatusNotFound, "agent not found", codeAgentNotFound)
	case errors.Is(err, ErrInventoryOffline):
		writeJSONErrorCode(w, http.StatusConflict, err.Error(), codeInventoryOffline)
	case errors.Is(err, ErrInventoryUpdateOnly):
		writeJSONErrorCode(w, http.StatusConflict, err.Error(), codeInventoryUpdateOnly)
	case errors.Is(err, ErrInventoryUnsupported):
		writeJSONErrorCode(w, http.StatusConflict, err.Error(), codeInventoryUnsupported)
	case errors.Is(err, ErrInventoryFailed):
		writeJSONErrorCode(w, http.StatusBadGateway, err.Error(), codeInventoryFailed)
	case errors.Is(err, ErrInventoryTimeout):
		writeJSONErrorCode(w, http.StatusGatewayTimeout, err.Error(), codeInventoryTimeout)
	case err != nil:
		writeInternal(w)
	default:
		writeJSONBody(w, http.StatusOK, b)
	}
}

// get serves GET /api/agents/{id}/inventory.
func (ir inventoryRoutes) get(w http.ResponseWriter, r *http.Request) {
	if ir.c == nil {
		ir.write(w, InventoryBody{}, nil)
		return
	}
	user, _ := auth.UserFrom(r.Context())
	b, err := ir.c.Inventory(r.Context(), user.Username, r.PathValue("id"))
	ir.write(w, b, err)
}

// refresh serves POST /api/agents/{id}/inventory/refresh.
func (ir inventoryRoutes) refresh(w http.ResponseWriter, r *http.Request) {
	if ir.c == nil {
		ir.write(w, InventoryBody{}, nil)
		return
	}
	user, _ := auth.UserFrom(r.Context())
	b, err := ir.c.RefreshInventory(r.Context(), user.Username, r.PathValue("id"))
	ir.write(w, b, err)
}
