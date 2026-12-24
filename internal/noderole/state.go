package noderole

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// StateFileName is the name of the node state record inside a node's data
// directory (docs/decisions/redundancy/roles/0104-node-roles-and-state-machine.md).
const StateFileName = "node-state.json"

// StateSchemaVersion is the schema version written to new state records.
const StateSchemaVersion uint32 = 1

// maxStateFile bounds the size of the state record read from disk (ENG-6).
const maxStateFile = 64 << 10

// HubEndpoint is one entry in the ordered hub list sent by the hub. It carries
// only the hub's id and address, never a CA fingerprint (the agent pins the
// cluster root, #107).
type HubEndpoint struct {
	ID      string `json:"id"`
	Address string `json:"address"`
}

// Candidate holds a pending promotion request on an agent (T1).
type Candidate struct {
	TokenHash   string    `json:"token_hash"`
	RequestedAt time.Time `json:"requested_at"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// Step is the progress marker of an active transition journal (ENG-5).
type Step string

const (
	// StepPrepare is recorded before any visible state changes. A crash here
	// rolls back to the previous state.
	StepPrepare Step = "prepare"
	// StepCommit is recorded atomically together with the new role/term. A
	// crash at or after commit moves forward to announcement and completion.
	StepCommit Step = "commit"
	// StepAnnounce is recorded while idempotent announcements are retried.
	StepAnnounce Step = "announce"
)

// JournalEntry records an in-progress role transition so recovery on start
// leaves the node in either the old or the new state, never between (ENG-5).
type JournalEntry struct {
	Transition Transition `json:"transition"`
	From       Role       `json:"from"`
	To         Role       `json:"to"`
	PureHub    bool       `json:"pure_hub,omitempty"`
	ReadOnly   bool       `json:"read_only,omitempty"`
	Term       uint64     `json:"term"`
	Step       Step       `json:"step"`
	StartedAt  time.Time  `json:"started_at"`
}

// RevokedDelegation records a root-revoked hub-delegation intermediate serial (#1074).
type RevokedDelegation struct {
	SerialHex string `json:"serial_hex"`
	Term      uint64 `json:"term"`
	// Payload and Signature are the root-signed statement, kept by the hub
	// that signed it (#1075); empty where only the serial was recorded.
	Payload   []byte `json:"payload,omitempty"`
	Signature []byte `json:"signature,omitempty"`
}

// MaxRevokedDelegations bounds the number of revoked delegation serials kept by
// an agent (ENG-6). Over the cap, newcomers are refused rather than evicting
// existing entries.
const MaxRevokedDelegations = 64

var (
	// ErrRevocationCap is returned when adding a delegation revocation would
	// exceed MaxRevokedDelegations (ENG-6).
	ErrRevocationCap = errors.New("revocation list cap reached: refusing newcomer")
	// ErrTermConflict is returned when an announcement carries the same term as
	// the node's current term but names a different hub id (NODE-2).
	ErrTermConflict = errors.New("same term with a different hub id")
)

// State is the node's persisted state record. Unknown JSON fields are ignored
// on read (UPD-4) and missing fields take their zero value.
type State struct {
	SchemaVersion uint32 `json:"schema_version,omitempty"`
	Role          Role   `json:"role,omitempty"`
	PureHub       bool   `json:"pure_hub,omitempty"`
	ReadOnly      bool   `json:"read_only,omitempty"`
	Term          uint64 `json:"term,omitempty"`
	ActiveHubID   string `json:"active_hub_id,omitempty"`
	// SelfHubID is the id of this node as a hub, stable across role changes
	// (a redundant hub's is the agent id it was paired with). Add-only (UPD-4):
	// empty means not known, and failover stays disabled (#1088).
	SelfHubID          string              `json:"self_hub_id,omitempty"`
	Candidate          *Candidate          `json:"candidate,omitempty"`
	Hubs               []HubEndpoint       `json:"hubs,omitempty"`
	RevokedDelegations []RevokedDelegation `json:"revoked_delegations,omitempty"`
	Journal            *JournalEntry       `json:"journal,omitempty"`
}

// Clone returns a deep copy of s.
func (s State) Clone() State {
	out := s
	if s.Candidate != nil {
		c := *s.Candidate
		out.Candidate = &c
	}
	if s.Hubs != nil {
		out.Hubs = append([]HubEndpoint(nil), s.Hubs...)
	}
	if s.RevokedDelegations != nil {
		out.RevokedDelegations = append([]RevokedDelegation(nil), s.RevokedDelegations...)
	}
	if s.Journal != nil {
		j := *s.Journal
		out.Journal = &j
	}
	return out
}

// Store reads and atomically writes the node state record at Path.
type Store struct {
	Path string
}

// NewStore returns a Store for StateFileName inside dataDir.
func NewStore(dataDir string) *Store {
	return &Store{Path: filepath.Join(dataDir, StateFileName)}
}

// Load reads the state record. If the file does not exist yet, it returns an
// empty State with ok=false and err=nil (UPD-4: an installation without the file
// starts as before). Unknown fields are ignored.
func (s *Store) Load() (st State, ok bool, err error) {
	f, err := os.Open(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return State{}, false, nil
	}
	if err != nil {
		return State{}, false, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return State{}, false, err
	}
	if info.Size() > maxStateFile {
		return State{}, false, fmt.Errorf("state file exceeds %d bytes", maxStateFile)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxStateFile+1))
	if err != nil {
		return State{}, false, err
	}
	if len(data) > maxStateFile {
		return State{}, false, fmt.Errorf("state file exceeds %d bytes", maxStateFile)
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return State{}, false, fmt.Errorf("decode %s: %w", s.Path, err)
	}
	return st, true, nil
}

// Save writes st atomically: temp file in the same directory, fsync of the
// file, chmod 0o640, close, rename, fsync of the directory.
func (s *Store) Save(st State) error {
	if st.SchemaVersion == 0 {
		st.SchemaVersion = StateSchemaVersion
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeAtomic(s.Path, data, 0o640)
}

func writeAtomic(target string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".tmp-"+filepath.Base(target)+"-")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	cleanup = false
	return syncDir(dir)
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	err = d.Sync()
	closeErr := d.Close()
	if err != nil {
		return err
	}
	return closeErr
}

// TransitionHooks are optional callbacks executed during the three steps of a
// transition.
type TransitionHooks struct {
	// Prepare performs checks or staging that change nothing visible.
	Prepare func(cur, next State) error
	// Announce notifies peers; it must be idempotent because recovery retries it.
	Announce func(next State) error
}

// ApplyTransition executes a three-step journaled transition:
//  1. Validate req with CheckTransition and write journal step=prepare (old state untouched).
//  2. Commit the new state and journal step=commit in one atomic write.
//  3. Transition journal to step=announce, call hooks.Announce, then clear the journal.
//
// If Prepare fails, the journal is cleared and the old state is preserved. If
// Announce fails, the committed state stays active and the journal remains at
// step=announce so Recover retries it on next start.
func (s *Store) ApplyTransition(req TransitionRequest, hooks TransitionHooks) (State, error) {
	cur, ok, err := s.Load()
	if err != nil {
		return State{}, err
	}
	if !ok {
		return State{}, newErr("role_unknown", ErrUnknownRole, "state record not initialized")
	}
	next, err := CheckTransition(cur, req)
	if err != nil {
		return State{}, err
	}
	now := req.At
	if now.IsZero() {
		now = time.Now().UTC()
	}

	// Step 1: prepare (old role/term/pure_hub remain untouched).
	prepared := cur.Clone()
	prepared.Journal = &JournalEntry{
		Transition: req.Transition,
		From:       cur.Role,
		To:         next.Role,
		PureHub:    next.PureHub,
		ReadOnly:   next.ReadOnly,
		Term:       next.Term,
		Step:       StepPrepare,
		StartedAt:  now,
	}
	if err := s.Save(prepared); err != nil {
		return State{}, err
	}
	if hooks.Prepare != nil {
		if err := hooks.Prepare(cur, next); err != nil {
			// Undo: clear journal, leave old state intact.
			_ = s.Save(cur)
			return State{}, err
		}
	}

	// Step 2: commit (one atomic write of the new state and journal step=commit).
	committed := next.Clone()
	committed.Journal = &JournalEntry{
		Transition: req.Transition,
		From:       cur.Role,
		To:         next.Role,
		PureHub:    next.PureHub,
		ReadOnly:   next.ReadOnly,
		Term:       next.Term,
		Step:       StepCommit,
		StartedAt:  now,
	}
	if err := s.Save(committed); err != nil {
		return State{}, err
	}

	// Step 3: announce (idempotent; retryable by Recover if interrupted).
	announcing := committed.Clone()
	announcing.Journal.Step = StepAnnounce
	if err := s.Save(announcing); err != nil {
		return next, err
	}
	if hooks.Announce != nil {
		if err := hooks.Announce(next); err != nil {
			return next, err
		}
	}
	final := next.Clone()
	final.Journal = nil
	if err := s.Save(final); err != nil {
		return next, err
	}
	return final, nil
}

// RecoveryAction reports what Recover did on startup.
type RecoveryAction string

const (
	// RecoveryNone means no journal was present (or the file does not exist yet).
	RecoveryNone RecoveryAction = "none"
	// RecoveryRolledBack means a prepare-stage journal was cleared, keeping the old state.
	RecoveryRolledBack RecoveryAction = "rolled_back"
	// RecoveryCompleted means a commit/announce-stage journal was moved forward and cleared.
	RecoveryCompleted RecoveryAction = "completed"
)

// Recover inspects the persisted journal on startup (ENG-5):
//   - step=prepare: rolls back by clearing the journal, leaving the old state untouched.
//   - step=commit or step=announce: moves forward, calling announce if provided,
//     and clears the journal once announce succeeds.
func (s *Store) Recover(announce func(State) error) (State, RecoveryAction, error) {
	st, ok, err := s.Load()
	if err != nil || !ok || st.Journal == nil {
		return st, RecoveryNone, err
	}
	switch st.Journal.Step {
	case StepPrepare:
		clean := st.Clone()
		clean.Journal = nil
		if err := s.Save(clean); err != nil {
			return st, RecoveryNone, err
		}
		return clean, RecoveryRolledBack, nil

	case StepCommit, StepAnnounce:
		if announce != nil {
			if err := announce(st); err != nil {
				return st, RecoveryNone, err
			}
		}
		clean := st.Clone()
		clean.Journal = nil
		if err := s.Save(clean); err != nil {
			return st, RecoveryNone, err
		}
		return clean, RecoveryCompleted, nil

	default:
		// Unknown step: treat defensively as before-commit so we never invent state.
		return st, RecoveryNone, fmt.Errorf("unknown journal step %q", st.Journal.Step)
	}
}

// EnsureStateFile creates an empty state record inside dataDir when missing
// (for regulus host-sync, UPD-1) and leaves an existing file untouched (UPD-6).
// Returns created=true only when it wrote a new file.
func EnsureStateFile(dataDir string) (created bool, err error) {
	target := filepath.Join(dataDir, StateFileName)
	if _, err := os.Stat(target); err == nil {
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return false, err
	}
	if err := NewStore(dataDir).Save(State{SchemaVersion: StateSchemaVersion}); err != nil {
		return false, err
	}
	return true, nil
}

// ApplyHubState persists the role, pure_hub, term, and ordered hub list
// received from the hub in Welcome or Command.UpdateClusterState (#1071).
// A stale term (term < current term) is refused (NODE-2).
func (s *Store) ApplyHubState(role Role, pureHub bool, term uint64, hubs []HubEndpoint) (State, error) {
	if role == "" {
		return State{}, errors.New("role is required")
	}
	if !role.Known() {
		return State{}, fmt.Errorf("%w: %q", ErrUnknownRole, role)
	}
	if pureHub && !IsHubRole(role) {
		return State{}, ErrPureHubNotAllowed
	}
	cur, _, err := s.Load()
	if err != nil {
		return State{}, err
	}
	if cur.Term > 0 && term < cur.Term {
		return State{}, fmt.Errorf("%w: got %d, have %d", ErrStaleTerm, term, cur.Term)
	}
	next := cur.Clone()
	next.Role = role
	next.PureHub = pureHub
	if term > next.Term {
		next.Term = term
	}
	if hubs != nil {
		next.Hubs = append([]HubEndpoint(nil), hubs...)
	}
	if err := s.Save(next); err != nil {
		return State{}, err
	}
	return next, nil
}

// IsDelegationRevoked reports whether serialHex is in the persisted revocation list.
func (s *Store) IsDelegationRevoked(serialHex string) bool {
	if serialHex == "" {
		return false
	}
	st, ok, err := s.Load()
	if err != nil || !ok {
		return false
	}
	for _, r := range st.RevokedDelegations {
		if r.SerialHex == serialHex {
			return true
		}
	}
	return false
}

// ApplyRevocations adds any new revocation entries to the bounded list and
// persists atomically. Over MaxRevokedDelegations, newcomers are refused with
// ErrRevocationCap (ENG-6).
func (s *Store) ApplyRevocations(revs []RevokedDelegation) (int, error) {
	if len(revs) == 0 {
		return 0, nil
	}
	cur, _, err := s.Load()
	if err != nil {
		return 0, err
	}
	next := cur.Clone()
	seen := make(map[string]bool, len(next.RevokedDelegations))
	for _, r := range next.RevokedDelegations {
		seen[r.SerialHex] = true
	}
	added := 0
	for _, r := range revs {
		if r.SerialHex == "" || seen[r.SerialHex] {
			continue
		}
		if len(next.RevokedDelegations) >= MaxRevokedDelegations {
			if added > 0 {
				if err := s.Save(next); err != nil {
					return added, err
				}
			}
			return added, ErrRevocationCap
		}
		next.RevokedDelegations = append(next.RevokedDelegations, r)
		seen[r.SerialHex] = true
		added++
	}
	if added == 0 {
		return 0, nil
	}
	if err := s.Save(next); err != nil {
		return 0, err
	}
	return added, nil
}

// ApplyHubAnnouncement validates the term check on a verified hub announcement
// and persists the new term, active hub id, and ordered hub list atomically
// (#1074, NODE-2). Replayed or lower-term announcements are refused (ErrStaleTerm);
// an equal-term announcement naming a different hub id is refused (ErrTermConflict).
func (s *Store) ApplyHubAnnouncement(term uint64, hubID string, addresses []string) (State, error) {
	if term == 0 || hubID == "" || len(addresses) == 0 {
		return State{}, errors.New("term, hub_id, and addresses are required")
	}
	cur, _, err := s.Load()
	if err != nil {
		return State{}, err
	}
	if term == cur.Term && cur.ActiveHubID != "" && cur.ActiveHubID != hubID {
		return State{}, fmt.Errorf("%w: term %d has hub %q, got %q", ErrTermConflict, term, cur.ActiveHubID, hubID)
	}
	if term <= cur.Term {
		return State{}, fmt.Errorf("%w: got %d, highest seen %d", ErrStaleTerm, term, cur.Term)
	}
	next := cur.Clone()
	next.Term = term
	next.ActiveHubID = hubID
	updated := make([]HubEndpoint, 0, 1+len(cur.Hubs))
	updated = append(updated, HubEndpoint{ID: hubID, Address: addresses[0]})
	for _, ep := range cur.Hubs {
		if ep.ID != hubID {
			updated = append(updated, ep)
		}
	}
	next.Hubs = updated
	if err := s.Save(next); err != nil {
		return State{}, err
	}
	return next, nil
}
