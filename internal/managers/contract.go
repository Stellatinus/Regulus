package managers

import (
	"context"
	"errors"
	"fmt"
	"sync"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// State is the detected runtime status of a system manager's backend.
type State string

const (
	StateAbsent   State = "absent"
	StateInactive State = "inactive"
	StateActive   State = "active"
)

// GuardLevel classifies the safety and confirmation level of a manager
// operation (docs/managers-and-apps.md, #287).
type GuardLevel int

const (
	// LevelRead is read-only observation (no confirmation).
	LevelRead GuardLevel = 0
	// LevelNormal is a reversible change (one confirmation).
	LevelNormal GuardLevel = 1
	// LevelCommitConfirmed can cut the administrator or agent off and
	// triggers an automatic revert unless confirmed within 60 seconds.
	LevelCommitConfirmed GuardLevel = 2
	// LevelDestructive destroys data or leaves irreversible effects (typed name).
	LevelDestructive GuardLevel = 3
)

// ErrBackendChanged is returned when the detected backend differs from the
// administrator-confirmed backend and no change may proceed until confirmed.
var ErrBackendChanged = errors.New("manager backend changed: confirmation required before making changes")

// ErrBackendUnconfirmed is returned when no confirmed backend is known for a
// manager; unknown confirmation state does not allow changes (#1300).
var ErrBackendUnconfirmed = errors.New("manager backend confirmation state is unknown")

// Report is the detected state of one system manager on a node.
type Report struct {
	Manager         string `json:"manager"`
	Backend         string `json:"backend"`
	Version         string `json:"version,omitempty"`
	State           State  `json:"state"`
	BackendChanged  bool   `json:"backend_changed,omitempty"`
	PreviousBackend string `json:"previous_backend,omitempty"`
	ObservationJSON string `json:"observation_json,omitempty"`
}

// ToProto converts Report into the add-only agent protocol ManagerState.
func (r Report) ToProto() *agentv1.ManagerState {
	return &agentv1.ManagerState{
		Manager:         r.Manager,
		Backend:         r.Backend,
		Version:         r.Version,
		State:           string(r.State),
		BackendChanged:  r.BackendChanged,
		PreviousBackend: r.PreviousBackend,
		ObservationJson: r.ObservationJSON,
	}
}

// FromProto converts an agent protocol ManagerState into Report.
func FromProto(m *agentv1.ManagerState) Report {
	if m == nil {
		return Report{}
	}
	return Report{
		Manager:         m.GetManager(),
		Backend:         m.GetBackend(),
		Version:         m.GetVersion(),
		State:           State(m.GetState()),
		BackendChanged:  m.GetBackendChanged(),
		PreviousBackend: m.GetPreviousBackend(),
		ObservationJSON: m.GetObservationJson(),
	}
}

// Detector probes one system manager on the local host without modifying it.
type Detector interface {
	ManagerID() string
	Detect(ctx context.Context) (Report, error)
}

// OperationSpec describes one closed operation of a system manager.
type OperationSpec struct {
	Manager string
	Op      string
	Level   GuardLevel
}

// Registry tracks detectors and confirmed backends per manager, enforcing the
// backend_changed rule (docs/managers-and-apps.md, #409).
type Registry struct {
	mu        sync.RWMutex
	detectors map[string]Detector
	confirmed map[string]string
}

// NewRegistry creates an empty manager Registry.
func NewRegistry() *Registry {
	return &Registry{
		detectors: map[string]Detector{},
		confirmed: map[string]string{},
	}
}

// Register adds a Detector for its ManagerID.
func (r *Registry) Register(d Detector) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.detectors[d.ManagerID()] = d
}

// SetConfirmed records the administrator-confirmed backend for managerID.
func (r *Registry) SetConfirmed(managerID, backend string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.confirmed[managerID] = backend
}

// Confirmed returns the confirmed backend for managerID, if any.
func (r *Registry) Confirmed(managerID string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.confirmed[managerID]
}

// DetectAll probes every registered detector and flags backend_changed when
// a detected backend differs from the confirmed backend.
func (r *Registry) DetectAll(ctx context.Context) ([]Report, error) {
	r.mu.RLock()
	dets := make([]Detector, 0, len(r.detectors))
	for _, d := range r.detectors {
		dets = append(dets, d)
	}
	r.mu.RUnlock()

	out := make([]Report, 0, len(dets))
	for _, d := range dets {
		rep, err := d.Detect(ctx)
		if err != nil {
			return nil, fmt.Errorf("detect %s: %w", d.ManagerID(), err)
		}
		if rep.Manager == "" {
			rep.Manager = d.ManagerID()
		}
		if rep.State == "" {
			rep.State = StateAbsent
		}
		prev := r.Confirmed(rep.Manager)
		if prev != "" && rep.Backend != "" && prev != rep.Backend {
			rep.BackendChanged = true
			rep.PreviousBackend = prev
		}
		out = append(out, rep)
	}
	return out, nil
}

// LoadConfirmed merges persisted confirmed backends into r.
func (r *Registry) LoadConfirmed(m map[string]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, v := range m {
		if k != "" && v != "" {
			r.confirmed[k] = v
		}
	}
}

// CheckAllowed verifies that managerID is registered, has a known confirmed
// backend (ErrBackendUnconfirmed), and has not had an unconfirmed backend
// change (ErrBackendChanged).
func (r *Registry) CheckAllowed(ctx context.Context, managerID string) (Report, error) {
	r.mu.RLock()
	d, ok := r.detectors[managerID]
	r.mu.RUnlock()
	if !ok {
		return Report{}, fmt.Errorf("unknown manager %q", managerID)
	}
	rep, err := d.Detect(ctx)
	if err != nil {
		return Report{}, err
	}
	if rep.Manager == "" {
		rep.Manager = managerID
	}
	prev := r.Confirmed(rep.Manager)
	if prev == "" {
		return rep, ErrBackendUnconfirmed
	}
	if rep.Backend != "" && prev != rep.Backend {
		rep.BackendChanged = true
		rep.PreviousBackend = prev
		return rep, ErrBackendChanged
	}
	return rep, nil
}
