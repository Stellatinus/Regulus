package agent

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/apps"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// AppsOptions turn on the apps of this node (docs/apps.md, "Apps on a remote
// node"). The zero value reports nothing and refuses AppRequest: the hub shows
// "this agent is too old for apps".
type AppsOptions struct {
	// Service is the node's own apps service: it reads the container runtime
	// and the status the root helper wrote, and leaves requests for the helper.
	// The agent decides nothing about apps: it carries the hub's request to the
	// helper, which validates it again.
	Service *apps.Service
	// Every is how often the state is read again (default 30 seconds): reading
	// it runs the docker program twice.
	Every time.Duration
}

// appsState caches what the node reports about its apps.
type appsState struct {
	mu       sync.Mutex
	json     string
	at       time.Time
	reported string
	resend   bool
	busy     bool
}

func (a *agent) appsEnabled() bool { return a.opts.Apps.Service != nil }

// appsSnapshot is the node's overview as JSON, read at most every Every.
func (a *agent) appsSnapshot(ctx context.Context) string {
	if !a.appsEnabled() {
		return ""
	}
	every := durOr(a.opts.Apps.Every, 30*time.Second)
	a.apps.mu.Lock()
	defer a.apps.mu.Unlock()
	if a.apps.json != "" && time.Since(a.apps.at) < every && !a.apps.resend {
		return a.apps.json
	}
	pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	b, err := json.Marshal(a.opts.Apps.Service.Overview(pctx))
	if err != nil {
		return a.apps.json
	}
	a.apps.json, a.apps.at = string(b), time.Now()
	return a.apps.json
}

// appsForHeartbeat returns the state to send, or nil when the hub already has
// it (it is sent when it changed and again after every connection).
func (a *agent) appsForHeartbeat(ctx context.Context) *agentv1.AppsState {
	cur := a.appsSnapshot(ctx)
	if cur == "" {
		return nil
	}
	a.apps.mu.Lock()
	defer a.apps.mu.Unlock()
	if cur == a.apps.reported && !a.apps.resend {
		return nil
	}
	return &agentv1.AppsState{OverviewJson: cur}
}

func (a *agent) appsSent(st *agentv1.AppsState) {
	a.apps.mu.Lock()
	a.apps.reported, a.apps.resend = st.GetOverviewJson(), false
	a.apps.mu.Unlock()
}

// startApps hands one request to the root helper in the background and delivers
// the helper's answer. Only one runs at a time on a node.
func (a *agent) startApps(ctx context.Context, id string, req *agentv1.AppRequest, results, appsResults chan<- *agentv1.CommandResult) {
	send := func(ch chan<- *agentv1.CommandResult, res *agentv1.CommandResult) {
		select {
		case ch <- res:
		case <-ctx.Done():
		}
	}
	if !a.appsEnabled() {
		send(results, &agentv1.CommandResult{CommandId: id, Error: "this agent is not set up for apps"})
		return
	}
	if !apps.ValidOp(req.GetOp()) {
		send(results, &agentv1.CommandResult{CommandId: id, Error: "unknown apps operation", Code: apps.ErrHelperFailed, Args: map[string]string{"helper_code": apps.CodeUnknownOp}})
		return
	}
	a.apps.mu.Lock()
	if a.apps.busy {
		a.apps.mu.Unlock()
		send(results, &agentv1.CommandResult{CommandId: id, Error: "another change of apps is running on this server", Code: apps.ErrBusy})
		return
	}
	a.apps.busy = true
	a.apps.mu.Unlock()
	go func() {
		released := false
		defer func() {
			if !released {
				a.apps.mu.Lock()
				a.apps.busy, a.apps.resend = false, true
				a.apps.mu.Unlock()
			}
		}()
		res := &agentv1.CommandResult{CommandId: id}
		_, err := a.opts.Apps.Service.Execute(ctx, "hub:"+req.GetRequestedBy(), apps.Request{
			Op:          req.GetOp(),
			App:         req.GetApp(),
			Instance:    req.GetInstance(),
			Manifest:    req.GetManifest(),
			Custom:      req.GetCustom(),
			DeleteData:  req.GetDeleteData(),
			Source:      req.GetSource(),
			Version:     req.GetVersion(),
			IndexJSON:   req.GetIndexJson(),
			IndexBundle: req.GetIndexBundle(),
			PackageTGZ:  req.GetPackageTgz(),
		})
		if err != nil {
			a.log.Warn("apps operation failed", "op", req.GetOp(), "err", err)
			res.Error, res.Code = err.Error(), apps.ErrHelperFailed
			var e *apps.Error
			if errors.As(err, &e) {
				res.Code, res.Output = e.Code, e.Output
				res.Args = map[string]string{}
				for k, v := range e.Args {
					res.Args[k] = v
				}
				if e.Helper != "" {
					res.Args["helper_code"] = e.Helper
				}
				if len(e.Missing) > 0 {
					res.Args["missing"] = e.Missing[0]
				}
			}
		} else {
			res.Success = true
		}
		// Mark resend before delivering the result so the immediate heartbeat
		// sent ahead of CommandResult reads the post-operation status (#896).
		a.apps.mu.Lock()
		a.apps.busy, a.apps.resend, released = false, true, true
		a.apps.mu.Unlock()
		send(appsResults, res)
	}()
}
