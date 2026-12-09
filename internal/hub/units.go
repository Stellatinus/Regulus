// units.go keeps what each agent says about its own Regulus units (the units
// check of the Updates page and of the node window, #643, #707, #791), shows
// the ones that are not ok in the node API, and sends the agent a repair for the
// ones it can create. The agent side is internal/agent/units.go, the check
// itself is internal/hostsync (CheckAgent), and the helper that repairs as root
// is the agent's update helper (internal/update, hostrepair.go). See
// docs/updates.md, "Units of an agent".

package hub

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/hostsync"
)

// Audit events of a repair of units (they start with update_, so the audit log
// groups them with the other updates).
const (
	EventUnitsRepairRequested = "update_units_repair_requested"
	EventUnitsRepairFailed    = "update_units_repair_failed"
)

// Codes of the refusals of the repair endpoint (hub.error.<code>).
const (
	codeUnitsUnavailable   = "units_unavailable"
	codeUnitsOffline       = "units_offline"
	codeUnitsUpdateOnly    = "units_update_only"
	codeUnitsNotReported   = "units_not_reported"
	codeUnitsNotRepairable = "units_not_repairable"
	codeUnitsHub           = "units_hub_server"
	codeUnitsTooOld        = "units_agent_too_old"
	codeUnitsFailed        = "units_failed"
	codeUnitsNoItems       = "units_no_items"
)

func unitsCodes() []string {
	return []string{
		codeUnitsUnavailable, codeUnitsOffline, codeUnitsUpdateOnly, codeUnitsNotReported, codeUnitsNotRepairable,
		codeUnitsHub, codeUnitsTooOld, codeUnitsFailed, codeUnitsNoItems,
	}
}

// Limits on what an agent may make the hub keep.
const (
	maxUnitItems  = 64
	maxUnitString = 256
	maxUnitLines  = 32
)

// UnitItem is one unit the agent checked.
type UnitItem struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Fixable bool   `json:"fixable"`
	Feature string `json:"feature,omitempty"`
}

// Problem reports whether the item needs attention. The hub does not know every
// status a newer agent may send, so everything but "ok" is one.
func (i UnitItem) Problem() bool { return i.Status != hostsync.StatusOK }

// UnitsRepair is the last repair the agent's update helper reported.
type UnitsRepair struct {
	State   string    `json:"state"`
	Changes []string  `json:"changes,omitempty"`
	Error   string    `json:"error,omitempty"`
	At      time.Time `json:"at"`
}

// UnitsReport is what an agent said about its units in its last heartbeat that
// carried it.
type UnitsReport struct {
	// Managed is false for a machine that does not install its agent updates
	// through systemd: there is nothing to compare with.
	Managed bool
	Items   []UnitItem
	Repair  *UnitsRepair
	// At is when the hub received it.
	At time.Time
}

// unitsJSON is the JSON form of the report in the node API: the counts, and the
// items that are not ok only, so a server where everything is ok lists nothing.
type unitsJSON struct {
	Managed bool `json:"managed"`
	// Total is how many units the agent checked.
	Total    int        `json:"total"`
	Problems []UnitItem `json:"problems"`
	// Repair is the last repair the agent's update helper reported.
	Repair *UnitsRepair `json:"repair,omitempty"`
	At     time.Time    `json:"at"`
}

func (u *UnitsReport) toJSON() *unitsJSON {
	if u == nil {
		return nil
	}
	out := &unitsJSON{Managed: u.Managed, Total: len(u.Items), Problems: []UnitItem{}, Repair: u.Repair, At: u.At.UTC()}
	for _, it := range u.Items {
		if it.Problem() {
			out.Problems = append(out.Problems, it)
		}
	}
	return out
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// noteUnits keeps what an agent said about its units. The strings are cut and
// the list is bounded: a peer cannot make the hub keep more than a few KiB.
func (s *agentServer) noteUnits(sess *session, u *agentv1.UnitsState, now time.Time) {
	if u == nil || sess.info.UpdateOnly {
		return
	}
	rep := &UnitsReport{Managed: u.GetManaged(), At: now}
	for i, it := range u.GetItems() {
		if i >= maxUnitItems {
			break
		}
		rep.Items = append(rep.Items, UnitItem{
			ID: cut(it.GetId(), maxUnitString), Kind: cut(it.GetKind(), 32), Name: cut(it.GetName(), maxUnitString),
			Status: cut(it.GetStatus(), 32), Fixable: it.GetFixable(), Feature: cut(it.GetFeature(), 32),
		})
	}
	if r := u.GetRepair(); r != nil && r.GetState() != "" {
		rr := &UnitsRepair{State: cut(r.GetState(), 32), Error: cut(r.GetError(), 1024)}
		for i, c := range r.GetChanges() {
			if i >= maxUnitLines {
				break
			}
			rr.Changes = append(rr.Changes, cut(c, 512))
		}
		if r.GetAt() != nil {
			rr.At = r.GetAt().AsTime().UTC()
		}
		rep.Repair = rr
	}
	s.mu.Lock()
	sess.info.Units = rep
	s.mu.Unlock()
}

// UnitsRefusal is a repair the hub did not send, with the code to show.
type UnitsRefusal struct {
	Status int
	Code   string
	Msg    string
}

func (e *UnitsRefusal) Error() string { return e.Msg }

// UnitsControl is what the repair endpoint needs from the hub.
type UnitsControl interface {
	// RepairUnits asks the agent of node to repair the units with these ids.
	RepairUnits(ctx context.Context, user, node string, ids []string) error
}

// RepairUnits implements UnitsControl. The ids must be units the agent itself
// reported as a problem that a repair can fix: the hub never names a path or a
// command, the agent checks again, and its helper checks once more as root.
func (h *Hub) RepairUnits(ctx context.Context, user, node string, ids []string) error {
	refuse := func(status int, code, msg string) error {
		h.auth.Record(ctx, user, EventUnitsRepairFailed, node, code)
		return &UnitsRefusal{Status: status, Code: code, Msg: msg}
	}
	if node == BuiltinAgentID {
		return refuse(http.StatusConflict, codeUnitsHub, "this is the hub's own server: its units are repaired from Updates, Installation check")
	}
	info, ok := h.agentInfo(node)
	if !ok {
		if !h.knownAgent(ctx, node) {
			return ErrAgentNotFound
		}
		return refuse(http.StatusConflict, codeUnitsOffline, "the server is not connected: nothing can receive the repair")
	}
	if info.UpdateOnly {
		return refuse(http.StatusConflict, codeUnitsUpdateOnly, "the agent of this server is too old and is connected only to be updated")
	}
	if len(ids) == 0 || len(ids) > maxUnitItems {
		return refuse(http.StatusBadRequest, codeUnitsNoItems, "choose at least one item to repair")
	}
	if info.Units == nil {
		return refuse(http.StatusConflict, codeUnitsNotReported, "this agent does not report its units: update it first")
	}
	for _, id := range ids {
		if !slices.ContainsFunc(info.Units.Items, func(i UnitItem) bool { return i.ID == id && i.Problem() && i.Fixable }) {
			return refuse(http.StatusConflict, codeUnitsNotRepairable, "this is not something the agent reports as missing and a repair can create")
		}
	}
	h.auth.Record(ctx, user, EventUnitsRepairRequested, node, strings.Join(ids, ","))
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := h.agents.sendCommand(cctx, node, &agentv1.Command{Kind: &agentv1.Command_HostRepair{HostRepair: &agentv1.HostRepair{Items: ids, RequestedBy: user}}})
	switch {
	case errors.Is(err, ErrAgentNotFound), errors.Is(err, ErrAgentDisconnected):
		return refuse(http.StatusConflict, codeUnitsOffline, "the server is not connected: nothing can receive the repair")
	case err != nil:
		return refuse(http.StatusBadGateway, codeUnitsFailed, err.Error())
	case !res.GetSuccess() && res.GetError() == "unsupported command":
		return refuse(http.StatusConflict, codeUnitsTooOld, "this agent is too old to repair its units from the hub: update it")
	case !res.GetSuccess():
		return refuse(http.StatusBadGateway, codeUnitsFailed, res.GetError())
	}
	return nil
}

// ---- HTTP ----

type unitsRoutes struct{ u UnitsControl }

type unitsRepairBody struct {
	Items []string `json:"items"`
}

// repair serves POST /api/agents/{id}/units/repair.
func (ur unitsRoutes) repair(w http.ResponseWriter, r *http.Request) {
	if ur.u == nil {
		writeJSONErrorCode(w, http.StatusNotFound, "repairing units is not available", codeUnitsUnavailable)
		return
	}
	var body unitsRepairBody
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeJSONErrorCode(w, http.StatusBadRequest, "the body is not valid JSON", codeInvalidJSON)
		return
	}
	user, _ := auth.UserFrom(r.Context())
	err := ur.u.RepairUnits(r.Context(), user.Username, r.PathValue("id"), body.Items)
	var refusal *UnitsRefusal
	switch {
	case errors.Is(err, ErrAgentNotFound):
		writeJSONErrorCode(w, http.StatusNotFound, "agent not found", codeAgentNotFound)
	case errors.As(err, &refusal):
		writeJSONErrorCode(w, refusal.Status, refusal.Msg, refusal.Code)
	case err != nil:
		writeInternal(w)
	default:
		writeJSONBody(w, http.StatusAccepted, map[string]any{"items": body.Items, "state": "queued"})
	}
}
