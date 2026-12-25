package managers

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// RevertPlan is the replayable on-disk representation of a pending
// commit-confirmed revert (#1299). It names a closed manager operation and
// structured parameters rather than a shell command or raw path (ARCH-4).
type RevertPlan struct {
	Manager   string          `json:"manager"`
	ChangeID  string          `json:"change_id"`
	Op        string          `json:"op"`
	Params    json.RawMessage `json:"params,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
	Deadline  time.Time       `json:"deadline"`
}

// PendingStore persists pending RevertPlan records atomically on disk so a
// restart of the agent or the root helper does not drop a commit-confirmed
// revert (#1299, ENG-5).
type PendingStore struct {
	mu  sync.Mutex
	dir string
}

// NewPendingStore returns a PendingStore backed by dir.
func NewPendingStore(dir string) *PendingStore {
	return &PendingStore{dir: dir}
}

func validManagerName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func (s *PendingStore) path(manager string) (string, error) {
	if s == nil || s.dir == "" {
		return "", errors.New("pending store directory is not configured")
	}
	if !validManagerName(manager) {
		return "", fmt.Errorf("invalid manager id %q", manager)
	}
	return filepath.Join(s.dir, manager+".json"), nil
}

// Save writes plan atomically to disk.
func (s *PendingStore) Save(plan RevertPlan) error {
	if plan.ChangeID == "" {
		return errors.New("change_id is required")
	}
	if plan.Op == "" {
		return errors.New("revert op is required")
	}
	target, err := s.path(plan.Manager)
	if err != nil {
		return err
	}
	data, err := json.Marshal(plan)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, ".tmp-"+plan.Manager+"-*.json")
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
	if err := tmp.Chmod(0o600); err != nil {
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
	// The rename itself must survive a power loss: the change it undoes may be
	// applied right after.
	return syncDir(s.dir)
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}

// Get loads the pending RevertPlan for manager, if one exists on disk.
func (s *PendingStore) Get(manager string) (RevertPlan, bool, error) {
	target, err := s.path(manager)
	if err != nil {
		return RevertPlan{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return RevertPlan{}, false, nil
		}
		return RevertPlan{}, false, err
	}
	var plan RevertPlan
	if err := json.Unmarshal(data, &plan); err != nil {
		return RevertPlan{}, false, fmt.Errorf("decode %s: %w", target, err)
	}
	return plan, true, nil
}

// Delete removes the pending RevertPlan for manager. When changeID is non-empty,
// it only removes the file if its recorded change_id matches.
func (s *PendingStore) Delete(manager, changeID string) error {
	target, err := s.path(manager)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if changeID != "" {
		data, err := os.ReadFile(target)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		var plan RevertPlan
		if err := json.Unmarshal(data, &plan); err == nil && plan.ChangeID != "" && plan.ChangeID != changeID {
			return nil
		}
	}
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// List returns all pending RevertPlans stored on disk. A record that cannot be
// read does not hide the others: they are returned together with its error.
func (s *PendingStore) List() ([]RevertPlan, error) {
	if s == nil || s.dir == "" {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []RevertPlan
	var bad []error
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") || strings.HasPrefix(e.Name(), ".tmp-") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dir, e.Name()))
		if err != nil {
			bad = append(bad, err)
			continue
		}
		var plan RevertPlan
		if err := json.Unmarshal(data, &plan); err != nil {
			bad = append(bad, fmt.Errorf("decode %s: %w", e.Name(), err))
			continue
		}
		if !validManagerName(plan.Manager) || e.Name() != plan.Manager+".json" {
			bad = append(bad, fmt.Errorf("%s: names manager %q", e.Name(), plan.Manager))
			continue
		}
		out = append(out, plan)
	}
	return out, errors.Join(bad...)
}
