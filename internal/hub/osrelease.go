// osrelease.go keeps whether each agent can check for a newer release of its
// distribution, and asks it to (#911): POST /api/agents/{id}/os-release/check
// sends the agent the command OsReleaseCheck, which runs the distribution's own
// read-only "do-release-upgrade -c" and installs nothing. The command goes only
// to an agent that reported the capability (Heartbeat.os_release); an older
// agent shows as "not reported". The agent side is internal/agent/osrelease.go
// and internal/osrelease; see docs/updates.md, "A newer release of the system".

package hub

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// Codes of the refusals of the check (hub.error.<code>).
const (
	codeOsReleaseUnavailable = "os_release_unavailable"
	codeOsReleaseOffline     = "os_release_offline"
	codeOsReleaseUpdateOnly  = "os_release_update_only"
	codeOsReleaseNotReported = "os_release_not_reported"
	codeOsReleaseNoTool      = "os_release_no_tool"
	codeOsReleaseBusy        = "os_release_busy"
	codeOsReleaseTimeout     = "os_release_timeout"
	codeOsReleaseFailed      = "os_release_failed"
)

func osReleaseCodes() []string {
	return []string{
		codeOsReleaseUnavailable, codeOsReleaseOffline, codeOsReleaseUpdateOnly, codeOsReleaseNotReported,
		codeOsReleaseNoTool, codeOsReleaseBusy, codeOsReleaseTimeout, codeOsReleaseFailed,
	}
}

// osReleaseTimeout bounds the wait for the agent (the check itself is bounded
// to a minute on the node).
const osReleaseTimeout = 90 * time.Second

// OsReleaseReport is what an agent said about the check in its last heartbeat.
type OsReleaseReport struct {
	// Reported is false until a heartbeat carried it: an agent older than #911
	// never sends it.
	Reported  bool
	Supported bool
}

// osReleaseJSON is the JSON form in the node API.
type osReleaseJSON struct {
	Supported bool `json:"supported"`
}

func (o OsReleaseReport) toJSON() *osReleaseJSON {
	if !o.Reported {
		return nil
	}
	return &osReleaseJSON{Supported: o.Supported}
}

// noteOsRelease takes what an agent said about the check in a heartbeat.
func (s *agentServer) noteOsRelease(sess *session, p *agentv1.OsReleaseState) {
	if p == nil || sess.info.UpdateOnly {
		return
	}
	s.mu.Lock()
	sess.info.OsRelease = OsReleaseReport{Reported: true, Supported: p.GetSupported()}
	s.mu.Unlock()
}

// OsReleaseResult is the answer of a check: Newer says whether a newer release
// exists, Version names it, Current is the release the node runs.
type OsReleaseResult struct {
	Newer   bool   `json:"newer"`
	Current string `json:"current,omitempty"`
	Version string `json:"version,omitempty"`
}

// OsReleaseRefusal is a check the hub did not run or that did not answer, with
// the code to show.
type OsReleaseRefusal struct {
	Status int
	Code   string
	Msg    string
}

func (e *OsReleaseRefusal) Error() string { return e.Msg }

// OsReleaseControl is what the check endpoint needs from the hub.
type OsReleaseControl interface {
	CheckOsRelease(ctx context.Context, node string) (OsReleaseResult, error)
}

// osReleaseRuns holds the nodes with a check running, so that two clicks do not
// stack two checks on one node (ENG-6).
type osReleaseRuns struct {
	mu      sync.Mutex
	running map[string]bool
}

func (r *osReleaseRuns) start(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running[id] {
		return false
	}
	if r.running == nil {
		r.running = map[string]bool{}
	}
	r.running[id] = true
	return true
}

func (r *osReleaseRuns) end(id string) {
	r.mu.Lock()
	delete(r.running, id)
	r.mu.Unlock()
}

// CheckOsRelease implements OsReleaseControl. The command carries no argument:
// the agent runs a fixed read-only check.
func (h *Hub) CheckOsRelease(ctx context.Context, node string) (OsReleaseResult, error) {
	refuse := func(status int, code, msg string) (OsReleaseResult, error) {
		return OsReleaseResult{}, &OsReleaseRefusal{Status: status, Code: code, Msg: msg}
	}
	info, ok := h.agentInfo(node)
	if !ok {
		if !h.knownAgent(ctx, node) {
			return OsReleaseResult{}, ErrAgentNotFound
		}
		return refuse(http.StatusConflict, codeOsReleaseOffline, "the server is not connected: nothing can run the check")
	}
	switch {
	case info.UpdateOnly:
		return refuse(http.StatusConflict, codeOsReleaseUpdateOnly, "the agent of this server is too old and is connected only to be updated")
	case !info.OsRelease.Reported:
		return refuse(http.StatusConflict, codeOsReleaseNotReported, "this agent does not report the release check: update it first")
	case !info.OsRelease.Supported:
		return refuse(http.StatusConflict, codeOsReleaseNoTool, "this system has no do-release-upgrade: there is nothing to check")
	}
	if !h.osRelease.start(node) {
		return refuse(http.StatusConflict, codeOsReleaseBusy, "a check is already running on this server")
	}
	defer h.osRelease.end(node)
	cctx, cancel := context.WithTimeout(ctx, osReleaseTimeout)
	defer cancel()
	res, err := h.agents.sendCommand(cctx, node, &agentv1.Command{Kind: &agentv1.Command_OsReleaseCheck{OsReleaseCheck: &agentv1.OsReleaseCheck{}}})
	switch {
	case errors.Is(err, ErrAgentNotFound), errors.Is(err, ErrAgentDisconnected):
		return refuse(http.StatusConflict, codeOsReleaseOffline, "the server is not connected: nothing can run the check")
	case errors.Is(err, context.DeadlineExceeded):
		return refuse(http.StatusGatewayTimeout, codeOsReleaseTimeout, "the server did not answer the check in time")
	case err != nil:
		return OsReleaseResult{}, err
	case !res.GetSuccess() && res.GetError() == "unsupported command":
		return refuse(http.StatusConflict, codeOsReleaseNotReported, "this agent does not run the release check: update it")
	case !res.GetSuccess() && res.GetCode() == "unavailable":
		return refuse(http.StatusConflict, codeOsReleaseNoTool, "this system has no do-release-upgrade: there is nothing to check")
	case !res.GetSuccess():
		return refuse(http.StatusBadGateway, codeOsReleaseFailed, cut(res.GetError(), 256))
	}
	out := OsReleaseResult{Current: cut(res.GetArgs()["current"], 32)}
	if res.GetCode() == "available" {
		out.Newer, out.Version = true, cut(res.GetArgs()["version"], 64)
	}
	return out, nil
}

type osReleaseRoutes struct{ c OsReleaseControl }

// check serves POST /api/agents/{id}/os-release/check.
func (or osReleaseRoutes) check(w http.ResponseWriter, r *http.Request) {
	if or.c == nil {
		writeJSONErrorCode(w, http.StatusNotFound, "the release check is not available", codeOsReleaseUnavailable)
		return
	}
	res, err := or.c.CheckOsRelease(r.Context(), r.PathValue("id"))
	var refusal *OsReleaseRefusal
	switch {
	case errors.Is(err, ErrAgentNotFound):
		writeJSONErrorCode(w, http.StatusNotFound, "agent not found", codeAgentNotFound)
	case errors.As(err, &refusal):
		writeJSONErrorCode(w, refusal.Status, refusal.Msg, refusal.Code)
	case err != nil:
		writeInternal(w)
	default:
		writeJSONBody(w, http.StatusOK, res)
	}
}
