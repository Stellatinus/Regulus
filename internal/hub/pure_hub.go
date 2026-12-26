package hub

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/plugin"
)

// Stable error codes for pure hub enforcement (UX-1, SEC-10, #1076).
const (
	CodePureHubWorkloadRefused  = "pure_hub_workload_refused"
	CodePureHubPluginNotAllowed = "pure_hub_plugin_not_allowed"
	CodeRoleHasWorkloads        = "role_has_workloads"
)

const pureHubPluginPrefix = "pure_hub.plugin."

// PureHubSwitchResult is returned by POST /api/hub/pure-hub.
type PureHubSwitchResult struct {
	PureHub     bool     `json:"pure_hub"`
	Workloads   []string `json:"workloads,omitempty"`
	TargetNodes []string `json:"target_nodes,omitempty"`
}

// PureHubPolicy enforces pure-hub rules in the hub router (SEC-10, NODE-1).
type PureHubPolicy interface {
	IsPureHub() bool
	CheckApp(node string) error
	CheckPlugin(ctx context.Context, id string, pureHubAllowed bool) error
	SetPureHub(ctx context.Context, pure bool) (PureHubSwitchResult, error)
	ApprovePureHubPlugin(ctx context.Context, id string, approved bool) error
}

// PureHubError is a refusal with a stable code and optional workload/node lists.
type PureHubError struct {
	Code        string   `json:"code"`
	Msg         string   `json:"error"`
	Workloads   []string `json:"workloads,omitempty"`
	TargetNodes []string `json:"target_nodes,omitempty"`
}

func (e *PureHubError) Error() string { return e.Msg }

func (h *Hub) IsPureHub() bool {
	if h == nil || h.cfg.DataDir == "" {
		return false
	}
	st, ok, err := noderole.NewStore(h.cfg.DataDir).Load()
	return err == nil && ok && noderole.IsHubRole(st.Role) && st.PureHub
}

func (h *Hub) CheckApp(node string) error {
	if !h.IsPureHub() {
		return nil
	}
	if node == "" || node == "hub" || node == BuiltinAgentID {
		return &PureHubError{
			Code: CodePureHubWorkloadRefused,
			Msg:  "a pure hub hosts no user workloads",
		}
	}
	return nil
}

func (h *Hub) IsPureHubPluginApproved(ctx context.Context, id string) bool {
	if h == nil || h.db == nil {
		return false
	}
	var val string
	err := h.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, pureHubPluginPrefix+id).Scan(&val)
	return err == nil && val == "true"
}

func (h *Hub) ApprovePureHubPlugin(ctx context.Context, id string, approved bool) error {
	if h == nil || h.db == nil {
		return errors.New("hub database unavailable")
	}
	val := "false"
	if approved {
		val = "true"
	}
	_, err := h.db.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		pureHubPluginPrefix+id, val,
	)
	return err
}

func (h *Hub) CheckPlugin(ctx context.Context, id string, pureHubAllowed bool) error {
	if !h.IsPureHub() {
		return nil
	}
	if !pureHubAllowed {
		return &PureHubError{
			Code: CodePureHubPluginNotAllowed,
			Msg:  "this plugin does not declare pure_hub_allowed",
		}
	}
	if !h.IsPureHubPluginApproved(ctx, id) {
		return &PureHubError{
			Code: CodePureHubPluginNotAllowed,
			Msg:  "this plugin is not approved for this pure hub",
		}
	}
	return nil
}

func (h *Hub) hubWorkloads(ctx context.Context) []string {
	var list []string
	if h.apps != nil {
		ov := h.apps.Overview(ctx)
		for _, a := range ov.Apps {
			list = append(list, "app:"+a.ID)
		}
	}
	if h.cfg.PluginsDir != "" {
		found, _, err := plugin.Discover(h.cfg.PluginsDir)
		if err == nil {
			for _, f := range found {
				if !f.Manifest.PureHubAllowed || !h.IsPureHubPluginApproved(ctx, f.Manifest.ID) {
					list = append(list, "plugin:"+f.Manifest.ID)
				}
			}
		}
	}
	return list
}

func (h *Hub) candidateTargetNodes() []string {
	var nodes []string
	for _, a := range h.Agents() {
		if a.UpdateOnly {
			continue
		}
		nodes = append(nodes, a.ID)
	}
	return nodes
}

func (h *Hub) SetPureHub(ctx context.Context, pure bool) (PureHubSwitchResult, error) {
	stStore := noderole.NewStore(h.cfg.DataDir)
	cur, ok, err := stStore.Load()
	if err != nil {
		return PureHubSwitchResult{}, err
	}
	if !ok || cur.Role == "" {
		// Keep what the record already holds, such as revocations (#1075).
		cur.Role = noderole.RoleHub
		cur.Term = max(cur.Term, 1)
	}
	var workloads, targets []string
	if pure {
		workloads = h.hubWorkloads(ctx)
		targets = h.candidateTargetNodes()
	}
	next, err := noderole.CheckTransition(cur, noderole.TransitionRequest{
		Transition:   noderole.T10,
		Term:         cur.Term,
		PureHub:      pure,
		HasWorkloads: len(workloads) > 0,
	})
	if err != nil {
		if errors.Is(err, noderole.ErrHasWorkloads) {
			res := PureHubSwitchResult{
				PureHub:     cur.PureHub,
				Workloads:   workloads,
				TargetNodes: targets,
			}
			return res, &PureHubError{
				Code:        CodeRoleHasWorkloads,
				Msg:         "cannot switch hub to pure while workloads exist",
				Workloads:   workloads,
				TargetNodes: targets,
			}
		}
		return PureHubSwitchResult{}, err
	}
	if _, err := stStore.ApplyHubState(next.Role, next.PureHub, next.Term, next.Hubs); err != nil {
		return PureHubSwitchResult{}, err
	}
	if h.cluster != nil {
		if err := h.SetNodeClusterRole(ctx, BuiltinAgentID, next.Role, next.PureHub); err != nil {
			return PureHubSwitchResult{}, err
		}
	}
	return PureHubSwitchResult{PureHub: next.PureHub}, nil
}

func writePureHubError(w http.ResponseWriter, err error) bool {
	var pe *PureHubError
	if !errors.As(err, &pe) {
		return false
	}
	status := http.StatusForbidden
	if pe.Code == CodeRoleHasWorkloads {
		status = http.StatusConflict
	}
	body := map[string]any{
		"error": pe.Msg,
		"code":  pe.Code,
	}
	if len(pe.Workloads) > 0 {
		body["workloads"] = pe.Workloads
	}
	if len(pe.TargetNodes) > 0 {
		body["target_nodes"] = pe.TargetNodes
	}
	writeJSONBody(w, status, body)
	return true
}

func pureHubSwitchHandler(p PureHubPolicy) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if p == nil {
			writeInternal(w)
			return
		}
		var body struct {
			PureHub bool `json:"pure_hub"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil {
			writeJSONErrorCode(w, http.StatusBadRequest, "invalid JSON body", codeInvalidJSON)
			return
		}
		res, err := p.SetPureHub(r.Context(), body.PureHub)
		if err != nil {
			if writePureHubError(w, err) {
				return
			}
			writeJSONErrorCode(w, http.StatusBadRequest, err.Error(), codeInvalidJSON)
			return
		}
		writeJSONBody(w, http.StatusOK, res)
	}
}

func pureHubPluginApprovalHandler(p PureHubPolicy) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if p == nil {
			writeInternal(w)
			return
		}
		id := r.PathValue("id")
		var body struct {
			Approved bool `json:"approved"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil {
			writeJSONErrorCode(w, http.StatusBadRequest, "invalid JSON body", codeInvalidJSON)
			return
		}
		if err := p.ApprovePureHubPlugin(r.Context(), id, body.Approved); err != nil {
			writeInternal(w)
			return
		}
		writeJSONBody(w, http.StatusOK, map[string]any{"id": id, "approved": body.Approved})
	}
}

func checkAppPureHub(w http.ResponseWriter, r *http.Request, p PureHubPolicy) bool {
	if p == nil {
		return true
	}
	if err := p.CheckApp(r.URL.Query().Get("node")); err != nil {
		writePureHubError(w, err)
		return false
	}
	return true
}

// pureHubAllowedFromCatalogue checks if a plugin in StoreSource declares pure_hub_allowed.
func pureHubAllowedFromCatalogue(ctx context.Context, src StoreSource, id string) bool {
	if src == nil {
		return false
	}
	cat := src.Catalogue(ctx)
	for _, p := range cat.Plugins {
		if p.ID == id {
			return p.PureHubAllowed
		}
	}
	return false
}

func withPureHubAppCheck(p PureHubPolicy, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !checkAppPureHub(w, r, p) {
			return
		}
		next(w, r)
	}
}

func withPureHubPluginCheck(p PureHubPolicy, src StoreSource, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if p != nil && p.IsPureHub() {
			id := r.PathValue("id")
			allowed := pureHubAllowedFromCatalogue(r.Context(), src, id)
			if err := p.CheckPlugin(r.Context(), id, allowed); err != nil {
				writePureHubError(w, err)
				return
			}
		}
		next(w, r)
	}
}

var _ = auth.PermCoreConfigure
