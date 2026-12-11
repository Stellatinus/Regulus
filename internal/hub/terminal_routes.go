package hub

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/CodexCircle/Regulus/internal/auth"
)

// terminalRoutes are the handlers of the terminal routes in apiRoutes; they
// answer 404 when the hub has no terminal.
type terminalRoutes struct{ t TerminalControl }

type reachedKey struct{}

func (tr terminalRoutes) unavailable(w http.ResponseWriter) {
	writeJSONErrorCode(w, http.StatusNotFound, "the terminal is not available", codeTerminalUnavailable)
}

func (tr terminalRoutes) ticket(w http.ResponseWriter, r *http.Request) {
	if tr.t == nil {
		tr.unavailable(w)
		return
	}
	if f, ok := r.Context().Value(reachedKey{}).(*atomic.Bool); ok {
		f.Store(true)
	}
	tr.t.Ticket(w, r)
}

func (tr terminalRoutes) serve(w http.ResponseWriter, r *http.Request) {
	if tr.t == nil {
		tr.unavailable(w)
		return
	}
	tr.t.Serve(w, r)
}

// stepUpUnlessLive applies stepUp unless this browser session already has a
// live (or briefly disconnected) terminal on the target node (#702). API
// tokens never bypass stepUp.
func (tr terminalRoutes) stepUpUnlessLive(stepUp func(http.Handler) http.Handler, next http.Handler) http.Handler {
	guarded := stepUp(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tr.t != nil && !auth.IsToken(r.Context()) {
			if sid, ok := auth.SessionID(r.Context()); ok && sid != "" && tr.t.HasLiveSession(sid, r.PathValue("id")) {
				next.ServeHTTP(w, r)
				return
			}
		}
		guarded.ServeHTTP(w, r)
	})
}

// audited records in the audit log a request for a ticket that the permission
// or the proof-of-password check refused before the handler ran
// (terminal_denied, reason "permission" or "step_up").
func (tr terminalRoutes) audited(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tr.t == nil {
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
		tr.t.Denied(r, reason)
	})
}

// refusalRecorder remembers the status and the start of the body of an answer.
type refusalRecorder struct {
	http.ResponseWriter
	status int
	head   string
}

func (r *refusalRecorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *refusalRecorder) Write(p []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	if room := 512 - len(r.head); room > 0 {
		r.head += string(p[:min(room, len(p))])
	}
	return r.ResponseWriter.Write(p)
}

func (r *refusalRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
