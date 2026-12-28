package managers

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

const confirmedFileName = "confirmed.json"

// ConfirmedStore persists administrator-confirmed manager backends on disk so
// the root helper keeps backend_changed enforcement across restarts (#1300).
type ConfirmedStore struct {
	mu  sync.Mutex
	dir string
}

// NewConfirmedStore creates a ConfirmedStore rooted at dir.
func NewConfirmedStore(dir string) *ConfirmedStore {
	return &ConfirmedStore{dir: dir}
}

func (s *ConfirmedStore) path() string {
	return filepath.Join(s.dir, confirmedFileName)
}

// Load returns all persisted manager -> backend confirmations. If no file
// exists yet, it returns an empty map and nil error.
func (s *ConfirmedStore) Load() (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" {
		return map[string]string{}, nil
	}
	b, err := os.ReadFile(s.path())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	out := map[string]string{}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Set persists the confirmed backend for managerID atomically.
func (s *ConfirmedStore) Set(managerID, backend string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" {
		return nil
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	cur := map[string]string{}
	if b, err := os.ReadFile(s.path()); err == nil {
		_ = json.Unmarshal(b, &cur)
	}
	cur[managerID] = backend
	data, err := json.MarshalIndent(cur, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, confirmedFileName+".tmp.*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, s.path())
}
