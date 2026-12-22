// Package noderole holds the exclusive node role table, the capability flags
// for each role, the transition state machine (T1–T10 of #104), and the atomic
// node state record with its crash-safe transition journal (#1069).
//
// It does not talk to the network, read the hub database, or enforce
// permissions on HTTP routes: the hub registry remains the authority for a
// node's role (NODE-3), and the state file kept here caches what the hub last
// told the node alongside the highest term the node itself has seen (NODE-2).
package noderole

import (
	"errors"
	"fmt"
	"time"
)

// Role is the exclusive role of a node (NODE-1). Empty means the node has not
// received a role from its hub yet (UX-2: "not known", never a guessed default).
type Role string

const (
	// RoleAgent is a managed node that dials out to the active hub.
	RoleAgent Role = "agent"
	// RoleHub is the active hub for the current term.
	RoleHub Role = "hub"
	// RoleHubRedundant is a standby hub replicating from the active hub.
	RoleHubRedundant Role = "hub-redundant"
)

// StateCandidate is the transient state of an agent that requested promotion
// and is waiting for the administrator (#104, #105). It is not a fourth role.
const StateCandidate = "candidate"

// RoleCaps lists the capability flags for a role. Callers ask these flags
// rather than switching on role names so a future role is a new row in
// roleTable instead of scattered booleans.
type RoleCaps struct {
	// ServesAgents reports whether the node accepts agent connections.
	ServesAgents bool
	// WritesState reports whether the node may write cluster state.
	WritesState bool
	// ReplicatesFrom reports whether the node replicates state from an active hub.
	ReplicatesFrom bool
	// MayHostWorkloads reports whether the node may host user workloads.
	MayHostWorkloads bool
}

var roleTable = map[Role]RoleCaps{
	RoleAgent: {
		MayHostWorkloads: true,
	},
	RoleHub: {
		ServesAgents:     true,
		WritesState:      true,
		MayHostWorkloads: true,
	},
	RoleHubRedundant: {
		ReplicatesFrom:   true,
		MayHostWorkloads: true,
	},
}

// Known reports whether r is one of the defined exclusive roles.
func (r Role) Known() bool {
	_, ok := roleTable[r]
	return ok
}

// IsHubRole reports whether r is either hub role (hub or hub-redundant).
func IsHubRole(r Role) bool {
	return r == RoleHub || r == RoleHubRedundant
}

// Capabilities returns the baseline capability flags for role r.
func Capabilities(r Role) (RoleCaps, bool) {
	caps, ok := roleTable[r]
	return caps, ok
}

// EffectiveCaps returns the capability flags for role r after applying the
// pure_hub attribute (NODE-1: a pure hub hosts no user workloads).
func EffectiveCaps(r Role, pureHub bool) (RoleCaps, bool) {
	caps, ok := roleTable[r]
	if !ok {
		return RoleCaps{}, false
	}
	if pureHub && IsHubRole(r) {
		caps.MayHostWorkloads = false
	}
	return caps, true
}

// Transition identifies one row of the transition table in #104.
type Transition string

const (
	// T1 promotes an agent into the transient candidate state.
	T1 Transition = "T1"
	// T2 cancels or times out a pending candidate request back to agent.
	T2 Transition = "T2"
	// T3 promotes a candidate to hub-redundant (term unchanged).
	T3 Transition = "T3"
	// T4 promotes a candidate to active hub, raising the term.
	T4 Transition = "T4"
	// T5 transitions a replaced active hub to hub-redundant.
	T5 Transition = "T5"
	// T6 demotes or replaces an active hub back to agent (never the last hub).
	T6 Transition = "T6"
	// T7 promotes a hub-redundant to active hub, raising the term.
	T7 Transition = "T7"
	// T8 demotes a hub-redundant back to agent after replication is stopped.
	T8 Transition = "T8"
	// T9 moves an old active hub that learns a higher term into read-only mode.
	T9 Transition = "T9"
	// T10 toggles the pure_hub attribute on a hub role.
	T10 Transition = "T10"
)

// Error is a transition or role validation error with a stable code for the
// API, CLI and dashboard to word (UX-1).
type Error struct {
	Code string
	Err  error
}

func (e *Error) Error() string {
	if e.Err == nil {
		return e.Code
	}
	return fmt.Sprintf("%s: %v", e.Code, e.Err)
}

func (e *Error) Unwrap() error { return e.Err }

func newErr(code string, sentinel error, detail string) error {
	if detail == "" {
		return &Error{Code: code, Err: sentinel}
	}
	return &Error{Code: code, Err: fmt.Errorf("%w: %s", sentinel, detail)}
}

var (
	// ErrUnknownRole is returned for a role not in roleTable.
	ErrUnknownRole = errors.New("unknown role")
	// ErrUnknownTransition is returned for a transition id outside T1–T10.
	ErrUnknownTransition = errors.New("unknown transition")
	// ErrInvalidTransition is returned when the source role/state does not allow the transition.
	ErrInvalidTransition = errors.New("invalid role transition")
	// ErrStaleTerm is returned when a transition carries a term older than the node's highest seen term (NODE-2).
	ErrStaleTerm = errors.New("stale term")
	// ErrTermNotRaised is returned when a transition that must advance the term does not.
	ErrTermNotRaised = errors.New("term must be greater than current term")
	// ErrLastActiveHub is returned when attempting to demote the last active hub (T6 invariant).
	ErrLastActiveHub = errors.New("cannot demote the last active hub")
	// ErrPureHubMismatch is returned when a pure-hub invariant would be violated (NODE-1).
	ErrPureHubMismatch = errors.New("redundant hub of a pure hub must be a pure hub")
	// ErrPureHubNotAllowed is returned when setting pure_hub on a non-hub role (NODE-1).
	ErrPureHubNotAllowed = errors.New("pure_hub is only valid on hub roles")
	// ErrHasWorkloads is returned when enabling pure_hub while user workloads exist (T10).
	ErrHasWorkloads = errors.New("cannot enable pure_hub while workloads exist")
	// ErrCandidateNotAllowed is returned when candidate state is requested on a non-agent role.
	ErrCandidateNotAllowed = errors.New("candidate state is only valid for an agent")
	// ErrCandidatePending is returned when T1 is requested while a candidate request is already pending.
	ErrCandidatePending = errors.New("candidate request already pending")
	// ErrNoCandidatePending is returned when T2/T3/T4 is requested without a pending candidate request.
	ErrNoCandidatePending = errors.New("no pending candidate request")
	// ErrReplicationActive is returned when T8 is attempted before replication is stopped.
	ErrReplicationActive = errors.New("replication must be stopped before demoting redundant hub")
)

// TransitionRequest describes an attempted state change and the preconditions
// observed by the caller.
type TransitionRequest struct {
	Transition Transition
	Term       uint64
	// PureHub is the target pure_hub value for T3, T4, T5, T7, T10.
	PureHub bool
	// Candidate is set for T1.
	Candidate *Candidate
	// LastActiveHub reports whether this node is the group's only active hub (T6).
	LastActiveHub bool
	// PeerPureHub reports whether the active hub (for T3) or redundant hub (for T10)
	// is currently a pure hub.
	PeerPureHub bool
	// HasPeerHub reports whether there is a paired hub (active or redundant) whose
	// pure_hub attribute must match (T3, T10).
	HasPeerHub bool
	// HasWorkloads reports whether the node currently hosts user workloads (T10 off→on).
	HasWorkloads bool
	// ReplicationStopped reports whether replication has already been stopped (T8).
	ReplicationStopped bool
	// At is the timestamp recorded for candidate expiry checks (optional).
	At time.Time
}

// CheckTransition validates req against cur and returns the resulting State
// without mutating cur or writing anything (ENG-5).
func CheckTransition(cur State, req TransitionRequest) (State, error) {
	if !cur.Role.Known() {
		return State{}, newErr("role_unknown", ErrUnknownRole, string(cur.Role))
	}
	if req.Term < cur.Term {
		return State{}, newErr("role_stale_term", ErrStaleTerm, fmt.Sprintf("got %d, current %d", req.Term, cur.Term))
	}

	next := cur.Clone()

	switch req.Transition {
	case T1: // agent -> candidate
		if cur.Role != RoleAgent {
			return State{}, newErr("role_candidate_not_allowed", ErrCandidateNotAllowed, string(cur.Role))
		}
		if cur.Candidate != nil {
			return State{}, newErr("role_candidate_pending", ErrCandidatePending, "")
		}
		if req.Candidate == nil || req.Candidate.TokenHash == "" {
			return State{}, newErr("role_invalid_transition", ErrInvalidTransition, "T1 requires a candidate token hash")
		}
		c := *req.Candidate
		next.Candidate = &c
		next.Term = req.Term
		return next, nil

	case T2: // candidate -> agent
		if cur.Role != RoleAgent {
			return State{}, newErr("role_invalid_transition", ErrInvalidTransition, fmt.Sprintf("T2 from %s", cur.Role))
		}
		if cur.Candidate == nil {
			return State{}, newErr("role_no_candidate_pending", ErrNoCandidatePending, "")
		}
		next.Candidate = nil
		next.Term = req.Term
		return next, nil

	case T3: // candidate -> hub-redundant (term unchanged or equal)
		if cur.Role != RoleAgent {
			return State{}, newErr("role_invalid_transition", ErrInvalidTransition, fmt.Sprintf("T3 from %s", cur.Role))
		}
		if cur.Candidate == nil {
			return State{}, newErr("role_no_candidate_pending", ErrNoCandidatePending, "")
		}
		if req.HasPeerHub && req.PeerPureHub && !req.PureHub {
			return State{}, newErr("role_pure_hub_mismatch", ErrPureHubMismatch, "active hub is pure_hub")
		}
		next.Role = RoleHubRedundant
		next.PureHub = req.PureHub
		next.Candidate = nil
		next.ReadOnly = false
		next.Term = req.Term
		return next, nil

	case T4: // candidate -> hub (term raised)
		if cur.Role != RoleAgent {
			return State{}, newErr("role_invalid_transition", ErrInvalidTransition, fmt.Sprintf("T4 from %s", cur.Role))
		}
		if cur.Candidate == nil {
			return State{}, newErr("role_no_candidate_pending", ErrNoCandidatePending, "")
		}
		if req.Term <= cur.Term {
			return State{}, newErr("role_term_not_raised", ErrTermNotRaised, fmt.Sprintf("T4 got %d, current %d", req.Term, cur.Term))
		}
		next.Role = RoleHub
		next.PureHub = req.PureHub
		next.Candidate = nil
		next.ReadOnly = false
		next.Term = req.Term
		return next, nil

	case T5: // hub -> hub-redundant (replaced)
		if cur.Role != RoleHub {
			return State{}, newErr("role_invalid_transition", ErrInvalidTransition, fmt.Sprintf("T5 from %s", cur.Role))
		}
		if req.HasPeerHub && req.PeerPureHub && !req.PureHub {
			return State{}, newErr("role_pure_hub_mismatch", ErrPureHubMismatch, "new active hub is pure_hub")
		}
		next.Role = RoleHubRedundant
		next.PureHub = req.PureHub
		next.ReadOnly = false
		next.Term = req.Term
		return next, nil

	case T6: // hub -> agent (never the last active hub)
		if cur.Role != RoleHub {
			return State{}, newErr("role_invalid_transition", ErrInvalidTransition, fmt.Sprintf("T6 from %s", cur.Role))
		}
		if req.LastActiveHub {
			return State{}, newErr("role_last_active_hub", ErrLastActiveHub, "")
		}
		next.Role = RoleAgent
		next.PureHub = false
		next.ReadOnly = false
		next.Candidate = nil
		next.Term = req.Term
		return next, nil

	case T7: // hub-redundant -> hub (term raised)
		if cur.Role != RoleHubRedundant {
			return State{}, newErr("role_invalid_transition", ErrInvalidTransition, fmt.Sprintf("T7 from %s", cur.Role))
		}
		if req.Term <= cur.Term {
			return State{}, newErr("role_term_not_raised", ErrTermNotRaised, fmt.Sprintf("T7 got %d, current %d", req.Term, cur.Term))
		}
		next.Role = RoleHub
		next.PureHub = req.PureHub
		next.ReadOnly = false
		next.Term = req.Term
		return next, nil

	case T8: // hub-redundant -> agent (replication stopped first)
		if cur.Role != RoleHubRedundant {
			return State{}, newErr("role_invalid_transition", ErrInvalidTransition, fmt.Sprintf("T8 from %s", cur.Role))
		}
		if !req.ReplicationStopped {
			return State{}, newErr("role_replication_active", ErrReplicationActive, "")
		}
		next.Role = RoleAgent
		next.PureHub = false
		next.ReadOnly = false
		next.Candidate = nil
		next.Term = req.Term
		return next, nil

	case T9: // old hub returning with a higher term -> stop writing
		if cur.Role != RoleHub {
			return State{}, newErr("role_invalid_transition", ErrInvalidTransition, fmt.Sprintf("T9 from %s", cur.Role))
		}
		if req.Term <= cur.Term {
			return State{}, newErr("role_term_not_raised", ErrTermNotRaised, fmt.Sprintf("T9 got %d, current %d", req.Term, cur.Term))
		}
		next.ReadOnly = true
		next.Term = req.Term
		return next, nil

	case T10: // pure_hub on/off on hub roles
		if !IsHubRole(cur.Role) {
			return State{}, newErr("role_pure_hub_not_allowed", ErrPureHubNotAllowed, string(cur.Role))
		}
		if req.PureHub && !cur.PureHub {
			if req.HasWorkloads {
				return State{}, newErr("role_has_workloads", ErrHasWorkloads, "")
			}
			if cur.Role == RoleHub && req.HasPeerHub && !req.PeerPureHub {
				return State{}, newErr("role_pure_hub_mismatch", ErrPureHubMismatch, "redundant hub is not pure_hub")
			}
		}
		if !req.PureHub && cur.PureHub && cur.Role == RoleHubRedundant && req.HasPeerHub && req.PeerPureHub {
			return State{}, newErr("role_pure_hub_mismatch", ErrPureHubMismatch, "active hub is pure_hub")
		}
		next.PureHub = req.PureHub
		next.Term = req.Term
		return next, nil

	default:
		return State{}, newErr("role_unknown_transition", ErrUnknownTransition, string(req.Transition))
	}
}
