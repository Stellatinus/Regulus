// apps_nodes.go makes the Apps page work on every node, not only on the hub's
// machine (docs/apps.md, "Apps on a remote node"). A remote node reports its
// container runtime and its apps in its heartbeat (Heartbeat.apps); an
// operation goes to its agent as the command AppRequest, which the agent leaves
// for the root helper of the node. The hub validates a manifest first and the
// helper validates it again. Nothing here talks to a container runtime.

package hub

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/CodexCircle/Regulus/internal/apps"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/store"
)

// AppsNodes gives the Apps manager of a node. *Hub implements it.
type AppsNodes interface {
	// AppsRuntimes is the container runtime of every connected node, as each
	// last reported it, in one answer (#795). It asks no helper.
	AppsRuntimes(ctx context.Context) []AppsNodeRuntime
	// AppsFor returns the manager of the node (BuiltinAgentID is the hub's own
	// machine, "" means the same) or ErrAgentNotFound when no such node exists.
	AppsFor(ctx context.Context, node string) (AppsManager, error)
}

// maxAppsReport bounds what a node may say about its apps.
const (
	maxAppsReport = 1 << 20
	maxAppsListed = 200
	// appsRemoteWait is how long the hub waits for a node's helper (an image can
	// be large).
	appsRemoteWait = 12 * time.Minute
)

// noteApps takes what an agent said about its apps in a heartbeat. It is read as
// data: a report that is too large or not an overview is dropped.
func (s *agentServer) noteApps(sess *session, st *agentv1.AppsState, now time.Time) {
	if st == nil || sess.info.UpdateOnly || len(st.GetOverviewJson()) > maxAppsReport {
		return
	}
	var ov apps.Overview
	if err := json.Unmarshal([]byte(st.GetOverviewJson()), &ov); err != nil {
		return
	}
	if len(ov.Apps) > maxAppsListed {
		ov.Apps = ov.Apps[:maxAppsListed]
	}
	if ov.Apps == nil {
		ov.Apps = []apps.AppStatus{}
	}
	if ov.Runtime.Missing == nil {
		ov.Runtime.Missing = []string{}
	}
	s.mu.Lock()
	sess.info.Apps, sess.info.AppsAt = &ov, now
	s.mu.Unlock()
}

// AppsFor implements AppsNodes.
func (h *Hub) AppsFor(ctx context.Context, node string) (AppsManager, error) {
	if node == "" || node == BuiltinAgentID {
		if h.apps == nil {
			return nil, nil
		}
		return h.apps, nil
	}
	if !h.knownAgent(ctx, node) {
		return nil, ErrAgentNotFound
	}
	return &apps.Service{
		Read: func(context.Context) apps.Overview { return h.remoteAppsOverview(node) },
		Send: func(ctx context.Context, by string, req apps.Request) (apps.Result, error) {
			return h.sendApps(ctx, node, by, req)
		},
		Audit: func(ctx context.Context, actor, event, target, detail string) {
			// The node is part of the target, so the log says where it happened.
			h.auth.Record(ctx, actor, event, node+"/"+target, detail)
		},
		// What the node reported already says whether its helper exists.
		Wait: appsRemoteWait,
		Ops:  h.appsOps,
		Node: node,
	}, nil
}

// AppsNodeRuntime is the container runtime of one node for GET
// /api/apps/runtimes: what the node last reported, never a question to its
// helper. Known is false when the node has not said (its agent is too old, or
// it has not sent its first report): then nothing else is meaningful.
type AppsNodeRuntime struct {
	ID      string       `json:"id"`
	Known   bool         `json:"known"`
	Helper  string       `json:"helper,omitempty"`
	Runtime apps.Runtime `json:"runtime"`
	// ReportedAt is when the hub received the report; zero for the hub's own
	// machine, which it reads itself.
	ReportedAt *time.Time `json:"reported_at,omitempty"`
	// RuntimeOp is an install of the runtime running there or just ended.
	RuntimeOp *apps.OpState `json:"runtime_op,omitempty"`
}

// AppsRuntimes implements AppsNodes: the hub's own machine and every connected
// node, from what each reported. A node that is not connected is not listed:
// the dashboard says it is unknown, not that Docker is missing.
func (h *Hub) AppsRuntimes(ctx context.Context) []AppsNodeRuntime {
	out := []AppsNodeRuntime{}
	if h.apps != nil {
		ov := h.apps.Overview(ctx)
		out = append(out, AppsNodeRuntime{ID: BuiltinAgentID, Known: true, Helper: ov.Helper, Runtime: ov.Runtime, RuntimeOp: ov.RuntimeOp})
	}
	for _, a := range h.agents.agents() {
		if a.ID == BuiltinAgentID {
			continue
		}
		n := AppsNodeRuntime{ID: a.ID, Runtime: apps.Runtime{Missing: []string{}}}
		if a.UpdateOnly || a.Apps == nil {
			n.Helper = apps.ErrNodeTooOld
		} else {
			ov := *a.Apps
			ov.Runtime.Finish()
			at := a.AppsAt
			n.Known, n.Helper, n.Runtime, n.ReportedAt = true, ov.Helper, ov.Runtime, &at
			n.RuntimeOp = h.appsOps.Get(a.ID)
		}
		out = append(out, n)
	}
	return out
}

// remoteAppsOverview is the overview of a node as it last reported, or one that
// says why there is none: the node is offline, or its agent does not know apps.
func (h *Hub) remoteAppsOverview(node string) apps.Overview {
	h.agents.mu.Lock()
	sess := h.agents.sessions[node]
	var info AgentInfo
	if sess != nil {
		info = sess.info
	}
	h.agents.mu.Unlock()
	empty := apps.Overview{Apps: []apps.AppStatus{}, Runtime: apps.Runtime{Missing: []string{}}}
	switch {
	case sess == nil:
		empty.Helper = apps.ErrNodeOffline
	case info.UpdateOnly || info.Apps == nil:
		empty.Helper = apps.ErrNodeTooOld
	default:
		ov := *info.Apps
		ov.Address = info.RemoteAddr
		ov.Runtime.Finish()
		return ov
	}
	return empty
}

// sendApps carries one request to a node's agent and turns its answer into the
// helper's Result or an apps.Error with the helper's codes.
func (h *Hub) sendApps(ctx context.Context, node, by string, req apps.Request) (apps.Result, error) {
	h.agents.mu.Lock()
	sess := h.agents.sessions[node]
	var info AgentInfo
	if sess != nil {
		info = sess.info
	}
	h.agents.mu.Unlock()
	switch {
	case sess == nil:
		return apps.Result{}, &apps.Error{Code: apps.ErrNodeOffline, Msg: "this server is not connected"}
	case info.UpdateOnly || info.Apps == nil:
		return apps.Result{}, &apps.Error{Code: apps.ErrNodeTooOld, Msg: "the agent of this server is too old for apps: update it"}
	case req.Op == apps.OpRollback && !info.SupportsAppRollback:
		return apps.Result{}, &apps.Error{Code: apps.ErrNodeTooOld, Msg: "the agent of this server is too old to roll an app back: update it"}
	case info.Apps.Helper != "ready" && req.Op != apps.OpRefresh:
		return apps.Result{}, &apps.Error{Code: apps.ErrHelperMissing, Msg: "the helper of the apps is not on this server: run `sudo regulus host-sync` there"}
	// AppRequest does not carry an instance name: the node would install, or
	// worse update, the app called like the catalog entry instead.
	case req.Instance != "" && req.Instance != req.App:
		return apps.Result{}, &apps.Error{Code: apps.ErrInstanceNodeUnsupported, Msg: "a second instance of a store app can be installed only on the hub's own server for now"}
	}
	cctx, cancel := context.WithTimeout(ctx, appsRemoteWait)
	defer cancel()
	cmd := &agentv1.Command{Kind: &agentv1.Command_AppRequest{AppRequest: &agentv1.AppRequest{
		Op:          req.Op,
		App:         req.App,
		Manifest:    req.Manifest,
		Custom:      req.Custom,
		DeleteData:  req.DeleteData,
		RequestedBy: by,
		Source:      req.Source,
		Version:     req.Version,
		IndexJson:   req.IndexJSON,
		IndexBundle: req.IndexBundle,
		PackageTgz:  req.PackageTGZ,
	}}}
	res, err := h.agents.sendCommand(cctx, node, cmd)
	switch {
	case errors.Is(err, ErrAgentNotFound), errors.Is(err, ErrAgentDisconnected):
		return apps.Result{}, &apps.Error{Code: apps.ErrNodeOffline, Msg: "the connection with this server ended before it answered"}
	case errors.Is(err, context.DeadlineExceeded):
		return apps.Result{}, &apps.Error{Code: apps.ErrHelperTimeout, Msg: "the server did not answer in time"}
	case err != nil:
		return apps.Result{}, &apps.Error{Code: apps.ErrHelperFailed, Msg: err.Error()}
	case !res.GetSuccess() && res.GetError() == "unsupported command":
		return apps.Result{}, &apps.Error{Code: apps.ErrNodeTooOld, Msg: "the agent of this server is too old for apps: update it"}
	case !res.GetSuccess():
		e := &apps.Error{Code: res.GetCode(), Msg: res.GetError(), Output: res.GetOutput(), Args: map[string]string{}}
		if e.Code == "" {
			e.Code = apps.ErrHelperFailed
		}
		for k, v := range res.GetArgs() {
			switch k {
			case "helper_code":
				e.Helper = v
			case "missing":
				e.Missing = []string{v}
			default:
				e.Args[k] = v
			}
		}
		if e.Code == apps.ErrHelperFailed && e.Helper == apps.CodeUnknownOp && req.Op == apps.OpUpdate {
			e.Code = apps.ErrNodeTooOld
			e.Msg = "the agent of this server is too old for app updates: update it"
		}
		return apps.Result{}, e
	}
	return apps.Result{Op: req.Op, App: req.App, Outcome: apps.OutcomeDone}, nil
}

// AppsInstallSummary summarizes where apps are installed across the hub and
// every connected server for GET /api/store (#892, #845).
func (h *Hub) AppsInstallSummary(ctx context.Context) store.AppInstallSummary {
	sum := store.AppInstallSummary{
		ByApp:        map[string][]store.InstalledAppNode{},
		UnknownNodes: []string{},
	}
	names := map[string]string{}
	if h.fleet != nil {
		if list, err := h.fleet.Agents(ctx); err == nil {
			for _, ag := range list {
				if ag.Revoked {
					continue
				}
				name := ag.Name
				if name == "" {
					name = ag.Hostname
				}
				if name == "" {
					name = ag.ID
				}
				names[ag.ID] = name
			}
		}
	}
	var cat StoreAppCatalog
	if h.pluginStore != nil {
		cat = h.pluginStore
	}
	nodeLabel := func(id, hostname string) string {
		if n := names[id]; n != "" {
			return n
		}
		if hostname != "" {
			return hostname
		}
		return id
	}
	recordApp := func(nodeID, name string, isHub bool, a apps.AppStatus) {
		var confirm bool
		if !a.Custom {
			confirm, _ = resolveUpdateConfirm(ctx, h, cat, nodeID, a.ID, "", a.Version)
		}
		sum.ByApp[a.ID] = append(sum.ByApp[a.ID], store.InstalledAppNode{
			Node:          nodeID,
			Name:          name,
			Hub:           isHub,
			Version:       a.Version,
			ConfirmUpdate: confirm,
		})
	}
	if h.apps != nil {
		ov := h.apps.Overview(ctx)
		if ov.Helper == "ready" && ov.Runtime.Ready {
			sum.ReadyNodes++
		}
		for _, a := range ov.Apps {
			recordApp(BuiltinAgentID, nodeLabel(BuiltinAgentID, BuiltinAgentID), true, a)
		}
	}
	seen := map[string]bool{BuiltinAgentID: true}
	for _, ag := range h.agents.agents() {
		if ag.ID == BuiltinAgentID {
			continue
		}
		seen[ag.ID] = true
		label := nodeLabel(ag.ID, ag.System.GetHostname())
		if ag.UpdateOnly || ag.Apps == nil {
			sum.UnknownNodes = append(sum.UnknownNodes, label)
			continue
		}
		ov := *ag.Apps
		ov.Runtime.Finish()
		if ov.Helper == "ready" && ov.Runtime.Ready {
			sum.ReadyNodes++
		}
		for _, a := range ov.Apps {
			recordApp(ag.ID, label, false, a)
		}
	}
	for id, name := range names {
		if !seen[id] {
			sum.UnknownNodes = append(sum.UnknownNodes, name)
		}
	}
	slices.Sort(sum.UnknownNodes)
	return sum
}

// appsNode is the node an Apps request is about: the query parameter node, the
// hub's own machine when there is none.
func appsNode(r *http.Request) string { return r.URL.Query().Get("node") }
