package hub

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// power.go is the hub's side of restarting and shutting down a node from the
// node window (#705, docs/node-power.md): who may ask and in what order the
// checks run, the command sent to the agent, what the hub remembers about a
// stop it was asked for (so that the dashboard shows "Restarting…" and the
// alerts do not call it a lost node), and GET /api/agents/{id}/power. The root
// helper that does the work on the machine is internal/power; the agent side is
// internal/agent/power.go.

// Actions of a power request.
const (
	PowerRestart  = "restart"
	PowerShutdown = "shutdown"
)

// States of a node that was asked to stop, as GET /api/agents/{id}/power says
// them.
const (
	// PowerRestarting: the command was accepted and the node has not come back.
	PowerRestarting = "restarting"
	// PowerShuttingDown: the command was accepted and the node is still connected.
	PowerShuttingDown = "shutting_down"
	// PowerOff: the node was shut down from Regulus and has not connected again.
	PowerOff = "off"
	// PowerRestartTimeout: a restart did not bring the node back within
	// restartLimit; the alert for a lost node applies again.
	PowerRestartTimeout = "restart_timeout"
)

// restartLimit is how long a restart may take before the hub says it timed out.
const restartLimit = 10 * time.Minute

// Why a node cannot be restarted or shut down, as a code (also the `reason` of
// the answer of GET /api/agents/{id}/power). Empty means it can.
const (
	powerReasonOffline      = "offline"       // not connected: nothing can receive the command
	powerReasonUpdateOnly   = "update_only"   // connected only to be updated
	powerReasonTooOld       = "agent_too_old" // an agent that does not know the commands
	powerReasonNoHelper     = "no_helper"     // the root helper is not installed on the node
	powerReasonDisabled     = "disabled"      // the node does not manage itself from the hub
	powerReasonBusy         = "busy"          // a power command is already running on it
	powerReasonUpdate       = "update_running"
	powerReasonPlannedState = "stopping" // it is already restarting or shutting down
)

// Codes of the refusals of the endpoints, for the dashboard (hub.error.<code>).
const (
	codePowerUnavailable   = "power_unavailable"
	codePowerOffline       = "power_offline"
	codePowerUpdateOnly    = "power_update_only"
	codePowerTooOld        = "power_agent_too_old"
	codePowerNoHelper      = "power_no_helper"
	codePowerDisabled      = "power_disabled"
	codePowerBusy          = "power_busy"
	codePowerUpdateRunning = "power_update_running"
	codePowerName          = "power_name_mismatch"
	codePowerHubConfirm    = "power_hub_confirm_required"
	codePowerFailed        = "power_failed"
)

func powerCodes() []string {
	return []string{
		codePowerUnavailable, codePowerOffline, codePowerUpdateOnly, codePowerTooOld, codePowerNoHelper,
		codePowerDisabled, codePowerBusy, codePowerUpdateRunning, codePowerName, codePowerHubConfirm, codePowerFailed,
	}
}

// PowerReport is what an agent said about the power commands in its last
// heartbeat (Heartbeat.power).
type PowerReport struct {
	// Reported is false until a heartbeat carried it: an agent older than #705
	// never sends it.
	Reported  bool
	Available bool
	Reason    string
}

// PowerStatus is what the node window needs: whether the buttons work and why
// not, and the stop the hub was asked for, if any.
type PowerStatus struct {
	Available bool
	// Reason is why not, a code, when it is not available.
	Reason string
	// State is a stop that was asked for (restarting, shutting_down, off,
	// restart_timeout); empty for a node that was not.
	State string
	By    string
	At    time.Time
	// IsHub is true for the hub's own server: the dashboard goes away with it.
	IsHub bool
}

// PowerRequest is one restart or shutdown asked for.
type PowerRequest struct {
	Action string
	NodeID string
	User   string
	// ConfirmName is the name typed to confirm a shutdown.
	ConfirmName string
	// ConfirmHub is the second confirmation for the hub's own server.
	ConfirmHub bool
}

// PowerRefusal is a request the hub did not send, with the code to show.
type PowerRefusal struct {
	Status int
	Code   string
	Msg    string
	// Audit is the reason recorded in the audit log.
	Audit string
}

func (e *PowerRefusal) Error() string { return e.Msg }

// PowerControl is what the power endpoints need from the hub.
type PowerControl interface {
	// PowerStatus is the state of a node, or ErrAgentNotFound.
	PowerStatus(ctx context.Context, id string) (PowerStatus, error)
	// Power checks a request and sends the command, and returns when the node's
	// helper accepted it (or the connection went away after the command was sent).
	Power(ctx context.Context, req PowerRequest) error
	// PowerDenied records a request the permission or step-up check refused.
	PowerDenied(r *http.Request, reason string)
}

// plannedStop is a stop the hub was asked for.
type plannedStop struct {
	Action string
	By     string
	At     time.Time
	// Gone is true once the node was seen to disconnect after the command: a
	// restart ends when it connects again, and a shut down is "off".
	Gone bool
}

// powerState is what the hub remembers: the stops it was asked for, and the
// nodes with a command running. It is in memory: it ends with the hub, which
// is also the end of the hub's own server's restart (docs/node-power.md).
type powerState struct {
	mu      sync.Mutex
	planned map[string]*plannedStop
	busy    map[string]bool
}

func newPowerState() *powerState {
	return &powerState{planned: map[string]*plannedStop{}, busy: map[string]bool{}}
}

// stopFor is the planned stop of a node, as a copy.
func (p *powerState) stopFor(id string) (plannedStop, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.planned[id]
	if !ok {
		return plannedStop{}, false
	}
	return *s, true
}

// connChanged is called when a node connects or disconnects.
func (p *powerState) connChanged(id string, connected bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.planned[id]
	if !ok {
		return
	}
	if !connected {
		s.Gone = true
		return
	}
	if s.Gone {
		delete(p.planned, id)
	}
}

// plannedOf is the state a planned stop shows now.
func plannedState(s plannedStop, connected bool, now time.Time) string {
	if s.Action == PowerShutdown {
		if connected && !s.Gone {
			return PowerShuttingDown
		}
		return PowerOff
	}
	if now.Sub(s.At) > restartLimit && !connected {
		return PowerRestartTimeout
	}
	return PowerRestarting
}

// PlannedStopAt reports whether the node is in a stop somebody asked for, so
// that the alert for a lost node does not fire for it: a shut down node until
// it connects, a restarting node for restartLimit.
func (h *Hub) plannedStop(id string, now time.Time) bool {
	s, ok := h.power.stopFor(id)
	if !ok {
		return false
	}
	connected := h.agents.connected(id)
	if connected {
		return true
	}
	return plannedState(s, connected, now) != PowerRestartTimeout
}

// PlannedState implements plannedSource.
func (h *Hub) PlannedState(id string) (state, by string, at time.Time, ok bool) {
	s, found := h.power.stopFor(id)
	if !found {
		return "", "", time.Time{}, false
	}
	return plannedState(s, h.agents.connected(id), time.Now()), s.By, s.At, true
}

// PowerStatus implements PowerControl.
func (h *Hub) PowerStatus(ctx context.Context, id string) (PowerStatus, error) {
	if !h.knownAgent(ctx, id) {
		return PowerStatus{}, ErrAgentNotFound
	}
	now := time.Now()
	st := PowerStatus{IsHub: id == BuiltinAgentID}
	connected := h.agents.connected(id)
	if s, ok := h.power.stopFor(id); ok {
		st.State, st.By, st.At = plannedState(s, connected, now), s.By, s.At
	}
	st.Reason = h.powerReason(id)
	st.Available = st.Reason == ""
	return st, nil
}

// powerReason is why the buttons of a node do not work, or "" when they do.
func (h *Hub) powerReason(id string) string {
	h.agents.mu.Lock()
	sess := h.agents.sessions[id]
	var info AgentInfo
	if sess != nil {
		info = sess.info
	}
	h.agents.mu.Unlock()
	switch {
	case sess == nil:
		return powerReasonOffline
	case info.UpdateOnly:
		return powerReasonUpdateOnly
	case !info.Power.Reported:
		return powerReasonTooOld
	case !info.Power.Available && info.Power.Reason == "disabled":
		return powerReasonDisabled
	case !info.Power.Available:
		return powerReasonNoHelper
	}
	h.power.mu.Lock()
	busy := h.power.busy[id]
	_, planned := h.power.planned[id]
	h.power.mu.Unlock()
	switch {
	case busy:
		return powerReasonBusy
	case planned:
		return powerReasonPlannedState
	case id == BuiltinAgentID && (h.updateRunning(context.Background()) || h.rolloutRunning()):
		return powerReasonUpdate
	}
	return ""
}

func (h *Hub) updateRunning(ctx context.Context) bool {
	st, err := h.updates.Status(ctx)
	return err == nil && st.Applying
}

// Power implements PowerControl. The order is the order of the issue: the
// permission and the step-up were checked before this (middleware), then the
// node, then what the node can do, then the confirmations, then one command at
// a time per node.
func (h *Hub) Power(ctx context.Context, req PowerRequest) error {
	deny := func(r *PowerRefusal) error {
		h.auth.RecordCode(ctx, req.User, auth.EventNodePowerDenied, req.NodeID, r.Audit, auth.CodeNodePowerDenied, "reason", r.Audit)
		return r
	}
	if req.Action != PowerRestart && req.Action != PowerShutdown {
		return deny(&PowerRefusal{Status: http.StatusBadRequest, Code: codePowerUnavailable, Msg: "unknown power action", Audit: "action"})
	}
	if !h.knownAgent(ctx, req.NodeID) {
		return ErrAgentNotFound
	}
	if reason := h.powerReason(req.NodeID); reason != "" {
		return deny(powerRefusal(reason))
	}
	// A shut down asks for the name of the node, typed: a node switched off by
	// mistake may be in another building. The dashboard checks it too; the hub
	// does not take its word.
	if req.Action == PowerShutdown {
		if !h.nodeNameMatches(ctx, req.NodeID, req.ConfirmName) {
			return deny(&PowerRefusal{Status: http.StatusBadRequest, Code: codePowerName, Msg: "to shut a node down, send its name as confirm_name", Audit: "confirmation"})
		}
	}
	// The hub's own server takes the dashboard with it: a second confirmation.
	if req.NodeID == BuiltinAgentID && !req.ConfirmHub {
		return deny(&PowerRefusal{Status: http.StatusBadRequest, Code: codePowerHubConfirm, Msg: "this is the server that runs the hub: the dashboard goes away with it; send confirm_hub to go on", Audit: "confirmation"})
	}
	h.power.mu.Lock()
	if h.power.busy[req.NodeID] {
		h.power.mu.Unlock()
		return deny(powerRefusal(powerReasonBusy))
	}
	h.power.busy[req.NodeID] = true
	h.power.mu.Unlock()
	defer func() {
		h.power.mu.Lock()
		delete(h.power.busy, req.NodeID)
		h.power.mu.Unlock()
	}()

	event := auth.EventNodeRestartRequested
	cmd := &agentv1.Command{Kind: &agentv1.Command_PowerRestart{PowerRestart: &agentv1.PowerRestart{}}}
	if req.Action == PowerShutdown {
		event = auth.EventNodeShutdownRequested
		cmd = &agentv1.Command{Kind: &agentv1.Command_PowerShutdown{PowerShutdown: &agentv1.PowerShutdown{}}}
	}
	h.auth.RecordCode(ctx, req.User, event, req.NodeID, req.Action, auth.CodeNodePowerRequested, "action", req.Action)

	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	res, err := h.agents.sendCommand(cctx, req.NodeID, cmd)
	result := func(outcome, detail string) {
		h.auth.RecordCode(ctx, req.User, auth.EventNodePowerResult, req.NodeID, detail, auth.CodeNodePowerResult, "action", req.Action, "outcome", outcome)
	}
	switch {
	case errors.Is(err, ErrAgentDisconnected):
		// The command was sent and the connection went away: the machine started
		// going down before its answer could be delivered.
		h.markPlanned(req)
		result("connection_lost", "the connection ended after the command was sent")
		return nil
	case err != nil:
		result("failed", err.Error())
		return &PowerRefusal{Status: http.StatusBadGateway, Code: codePowerFailed, Msg: err.Error(), Audit: "failed"}
	case !res.GetSuccess() && res.GetError() == "unsupported command":
		result("failed", "the agent does not know the command")
		return &PowerRefusal{Status: http.StatusConflict, Code: codePowerTooOld, Msg: "this agent is too old to be restarted or shut down from the hub: update it", Audit: "agent_too_old"}
	case !res.GetSuccess():
		result("failed", res.GetError())
		return &PowerRefusal{Status: http.StatusBadGateway, Code: codePowerFailed, Msg: res.GetError(), Audit: "failed"}
	}
	h.markPlanned(req)
	result("accepted", "the node's root helper took the request")
	return nil
}

func (h *Hub) markPlanned(req PowerRequest) {
	h.power.mu.Lock()
	h.power.planned[req.NodeID] = &plannedStop{Action: req.Action, By: req.User, At: time.Now()}
	h.power.mu.Unlock()
	// The terminals on the node end with it.
	h.term.closeAgent(req.NodeID, closeNodeGone)
}

// nodeNameMatches reports whether typed is the name the dashboard shows for the
// node: the name an administrator gave it, else its host name, else its id.
func (h *Hub) nodeNameMatches(ctx context.Context, id, typed string) bool {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		return false
	}
	names := []string{id}
	if agents, err := h.fleet.Agents(ctx); err == nil {
		for _, a := range agents {
			if a.ID == id {
				names = append(names, a.Name, a.Hostname)
			}
		}
	}
	if info, ok := h.agentInfo(id); ok && info.System != nil {
		names = append(names, info.System.GetHostname())
	}
	for _, n := range names {
		if n != "" && strings.EqualFold(n, typed) {
			return true
		}
	}
	return false
}

func powerRefusal(reason string) *PowerRefusal {
	r := &PowerRefusal{Status: http.StatusConflict, Audit: reason}
	switch reason {
	case powerReasonOffline:
		r.Code, r.Msg = codePowerOffline, "the server is not connected: nothing can receive the command"
	case powerReasonUpdateOnly:
		r.Code, r.Msg = codePowerUpdateOnly, "the agent of this server is too old and is connected only to be updated"
	case powerReasonTooOld:
		r.Code, r.Msg = codePowerTooOld, "the agent of this server is too old to be restarted or shut down from the hub: update it"
	case powerReasonNoHelper:
		r.Code, r.Msg = codePowerNoHelper, "the root helper for power commands is not installed on this server: run `sudo regulus host-sync` on it, or install.sh once"
	case powerReasonDisabled:
		r.Code, r.Msg = codePowerDisabled, "this server is not set up to be restarted or shut down from the hub"
	case powerReasonBusy, powerReasonPlannedState:
		r.Code, r.Msg = codePowerBusy, "a restart or shut down of this server is already in progress"
	case powerReasonUpdate:
		r.Code, r.Msg = codePowerUpdateRunning, "an update is running: this is the server that runs the hub, wait until it ends"
	default:
		r.Code, r.Msg = codePowerUnavailable, "this server cannot be restarted or shut down"
	}
	return r
}

// PowerDenied implements PowerControl: the permission or step-up refusal that
// the wrappers made before the handler ran.
func (h *Hub) PowerDenied(r *http.Request, reason string) {
	user, _ := auth.UserFrom(r.Context())
	h.auth.RecordCode(r.Context(), user.Username, auth.EventNodePowerDenied, r.PathValue("id"), reason, auth.CodeNodePowerDenied, "reason", reason)
}

// ---- HTTP ----

type powerRoutes struct{ p PowerControl }

type powerJSON struct {
	Available bool       `json:"available"`
	Reason    string     `json:"reason,omitempty"`
	State     string     `json:"state,omitempty"`
	By        string     `json:"by,omitempty"`
	At        *time.Time `json:"at,omitempty"`
	IsHub     bool       `json:"is_hub,omitempty"`
}

func (pr powerRoutes) unavailable(w http.ResponseWriter) {
	writeJSONErrorCode(w, http.StatusNotFound, "power commands are not available", codePowerUnavailable)
}

// status serves GET /api/agents/{id}/power.
func (pr powerRoutes) status(w http.ResponseWriter, r *http.Request) {
	if pr.p == nil {
		pr.unavailable(w)
		return
	}
	st, err := pr.p.PowerStatus(r.Context(), r.PathValue("id"))
	switch {
	case errors.Is(err, ErrAgentNotFound):
		writeJSONErrorCode(w, http.StatusNotFound, "agent not found", codeAgentNotFound)
		return
	case err != nil:
		writeInternal(w)
		return
	}
	out := powerJSON{Available: st.Available, Reason: st.Reason, State: st.State, By: st.By, IsHub: st.IsHub}
	if !st.At.IsZero() {
		t := st.At.UTC()
		out.At = &t
	}
	writeJSONBody(w, http.StatusOK, out)
}

type powerBody struct {
	ConfirmName string `json:"confirm_name"`
	ConfirmHub  bool   `json:"confirm_hub"`
}

// do serves POST /api/agents/{id}/restart and /shutdown.
func (pr powerRoutes) do(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if pr.p == nil {
			pr.unavailable(w)
			return
		}
		if f, ok := r.Context().Value(reachedKey{}).(*atomic.Bool); ok {
			f.Store(true)
		}
		var body powerBody
		if !decodePowerBody(w, r, &body) {
			return
		}
		user, _ := auth.UserFrom(r.Context())
		err := pr.p.Power(r.Context(), PowerRequest{
			Action: action, NodeID: r.PathValue("id"), User: user.Username,
			ConfirmName: body.ConfirmName, ConfirmHub: body.ConfirmHub,
		})
		var refusal *PowerRefusal
		switch {
		case errors.Is(err, ErrAgentNotFound):
			writeJSONErrorCode(w, http.StatusNotFound, "agent not found", codeAgentNotFound)
		case errors.As(err, &refusal):
			writeJSONErrorCode(w, refusal.Status, refusal.Msg, refusal.Code)
		case err != nil:
			writeInternal(w)
		default:
			writeJSONBody(w, http.StatusAccepted, map[string]string{"action": action, "state": map[string]string{PowerRestart: PowerRestarting, PowerShutdown: PowerShuttingDown}[action]})
		}
	}
}

// audited records a request that the permission or the proof-of-password check
// refused before the handler ran (node_power_denied, reason "permission" or
// "step_up").
func (pr powerRoutes) audited(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if pr.p == nil {
			next.ServeHTTP(w, r)
			return
		}
		var reached atomic.Bool
		r = r.WithContext(context.WithValue(r.Context(), reachedKey{}, &reached))
		rec := &refusalRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if reached.Load() || rec.status != http.StatusForbidden {
			return
		}
		reason := "permission"
		if strings.Contains(rec.head, auth.ReauthRequiredCode) || strings.Contains(rec.head, auth.StepUpUnavailableCode) {
			reason = "step_up"
		}
		pr.p.PowerDenied(r, reason)
	})
}

// decodePowerBody reads the small JSON body of a power request; an empty body
// is {}. It answers 400 and returns false when it is not JSON.
func decodePowerBody(w http.ResponseWriter, r *http.Request, v *powerBody) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil && !errors.Is(err, io.EOF) {
		writeJSONErrorCode(w, http.StatusBadRequest, "the body is not valid JSON", codeInvalidJSON)
		return false
	}
	return true
}
