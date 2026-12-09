package apps

import (
	"errors"
	"sync"
	"time"
)

// What the hub keeps about a runtime operation on a node (#796): the page that
// started an install, a reloaded page, a second browser and a second
// administrator must all see that it is still running and, afterwards, how it
// ended. The state is in memory, per node: a restart of the hub forgets it (the
// operation itself is the helper's, and the runtime state read afterwards is
// the truth).

// States of an OpState.
const (
	OpStateRunning = "running"
	OpStateDone    = "done"
	OpStateFailed  = "failed"
)

// Steps of a running runtime operation, for the dashboard to word.
const (
	// StepWaiting: the request is left and the helper has not taken it yet.
	StepWaiting = "waiting_for_helper"
	// StepWorking: the helper took it (it installs packages, which can take
	// minutes).
	StepWorking = "working"
)

// opKeep is how long a finished operation stays in the overview, so that a page
// opened soon after can say how it ended.
const opKeep = 10 * time.Minute

// OpState is a runtime operation as the overview gives it.
type OpState struct {
	// Op is the operation, always OpRuntimeInstall today.
	Op    string `json:"op"`
	State string `json:"state"`
	// Step says how far a running operation is; empty when it is not running.
	Step string `json:"step,omitempty"`
	// Code, Helper, Args and Message say why a failed one failed, with the
	// codes of an Error so that the dashboard words them in its language.
	Code       string            `json:"code,omitempty"`
	Helper     string            `json:"helper_code,omitempty"`
	Args       map[string]string `json:"args,omitempty"`
	Message    string            `json:"message,omitempty"`
	StartedAt  time.Time         `json:"started_at"`
	FinishedAt time.Time         `json:"finished_at,omitempty"`
}

func asError(err error, target **Error) bool { return errors.As(err, target) }

// Ops holds the last runtime operation of each node. The zero value is not
// ready: use NewOps. Every method is safe on a nil *Ops (it does nothing).
type Ops struct {
	mu   sync.Mutex
	now  func() time.Time
	node map[string]OpState
}

// NewOps returns an empty record.
func NewOps() *Ops { return &Ops{now: time.Now, node: map[string]OpState{}} }

// Begin records that op started on the node. It returns false, and changes
// nothing, when one is already running there.
func (o *Ops) Begin(node, op string) bool {
	if o == nil {
		return true
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if cur, ok := o.node[node]; ok && cur.State == OpStateRunning {
		return false
	}
	o.node[node] = OpState{Op: op, State: OpStateRunning, Step: StepWaiting, StartedAt: o.now().UTC()}
	return true
}

// Step says how far the running operation of the node is.
func (o *Ops) Step(node, step string) {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if cur, ok := o.node[node]; ok && cur.State == OpStateRunning {
		cur.Step = step
		o.node[node] = cur
	}
}

// End records how the running operation of the node ended: err is nil when it
// worked.
func (o *Ops) End(node string, err error) {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	cur, ok := o.node[node]
	if !ok {
		return
	}
	cur.Step, cur.FinishedAt = "", o.now().UTC()
	if err == nil {
		cur.State = OpStateDone
	} else {
		cur.State = OpStateFailed
		cur.Message = err.Error()
		var e *Error
		if asError(err, &e) {
			cur.Code, cur.Helper, cur.Message = e.Code, e.Helper, e.Msg
			if len(e.Args) > 0 {
				cur.Args = e.Args
			}
		}
	}
	o.node[node] = cur
}

// Get returns the last operation of the node, or nil when there is none, or
// when it ended more than opKeep ago.
func (o *Ops) Get(node string) *OpState {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	cur, ok := o.node[node]
	if !ok {
		return nil
	}
	if cur.State != OpStateRunning && o.now().Sub(cur.FinishedAt) > opKeep {
		delete(o.node, node)
		return nil
	}
	return &cur
}
