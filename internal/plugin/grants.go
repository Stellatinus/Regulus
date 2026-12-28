package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The root helper's records live in a folder of its own that root owns: in the
// hub's data folder the hub could replace them, and the helper removes the
// folders an install record names (ARCH-4).
const (
	DefaultAdminDir   = "/var/lib/regulus-plugin-admin"
	DefaultRecordsDir = DefaultAdminDir + "/records"
	DefaultGrantsDir  = DefaultAdminDir + "/grants"
)

// readableDir creates dir readable by the hub whatever the helper's umask.
func readableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if parent := filepath.Dir(dir); parent == DefaultAdminDir {
		if err := os.Chmod(parent, 0o755); err != nil {
			return err
		}
	}
	return os.Chmod(dir, 0o755)
}

// Default systemd resource limits applied to isolated plugin units when the
// manifest omits them (#1127, #267).
const (
	DefaultMemoryMax = "256M"
	DefaultCPUQuota  = "100%"
	DefaultTasksMax  = 64
	DefaultIOWeight  = 100
)

// ErrGrantsApprovalRequired is returned when a plugin's manifest requests
// folder grants (or expanded grants on update) that an administrator has not
// yet approved (ECO-4, #1127).
var ErrGrantsApprovalRequired = errors.New("plugin folder grants require administrator approval")

// ApprovedGrant is one administrator-approved folder grant recorded by the
// root helper from the signed package manifest (ARCH-4).
type ApprovedGrant struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Mode string `json:"mode"` // "ro" or "rw"
}

// ApprovedGrantsRecord is the root-owned approval state for one plugin (#1127).
type ApprovedGrantsRecord struct {
	ID         string          `json:"id"`
	Version    string          `json:"version"`
	Grants     []ApprovedGrant `json:"grants,omitempty"`
	ApprovedBy string          `json:"approved_by,omitempty"`
	ApprovedAt time.Time       `json:"approved_at"`
}

// ApprovedGrantsPath returns the path to id's approved grants record under grantsDir.
func ApprovedGrantsPath(grantsDir, id string) (string, error) {
	if !ValidID(id) {
		return "", fmt.Errorf("invalid plugin id %q", id)
	}
	if grantsDir == "" {
		return "", errors.New("grantsDir is empty")
	}
	return filepath.Join(grantsDir, id+".json"), nil
}

// ReadApprovedGrants reads id's approved grants record from grantsDir.
func ReadApprovedGrants(grantsDir, id string) (ApprovedGrantsRecord, error) {
	path, err := ApprovedGrantsPath(grantsDir, id)
	if err != nil {
		return ApprovedGrantsRecord{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ApprovedGrantsRecord{}, err
	}
	var rec ApprovedGrantsRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return ApprovedGrantsRecord{}, fmt.Errorf("parse approved grants %s: %w", path, err)
	}
	return rec, nil
}

// WriteApprovedGrants atomically writes rec to grantsDir.
func WriteApprovedGrants(grantsDir string, rec ApprovedGrantsRecord) error {
	path, err := ApprovedGrantsPath(grantsDir, rec.ID)
	if err != nil {
		return err
	}
	if err := readableDir(grantsDir); err != nil {
		return err
	}
	if rec.ApprovedAt.IsZero() {
		rec.ApprovedAt = time.Now().UTC()
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(grantsDir, rec.ID+".grants.tmp.*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, path)
}

// RemoveApprovedGrants removes id's approved grants record from grantsDir.
func RemoveApprovedGrants(grantsDir, id string) error {
	path, err := ApprovedGrantsPath(grantsDir, id)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ApproveGrantsFromManifest records administrator approval for the requested
// folder grants in m (all grants if grantNames is empty). Paths are always
// taken from the manifest, never from a caller's request (ARCH-4).
func ApproveGrantsFromManifest(grantsDir string, m Manifest, actor string, grantNames []string) (ApprovedGrantsRecord, error) {
	if err := m.Validate(); err != nil {
		return ApprovedGrantsRecord{}, err
	}
	wantAll := len(grantNames) == 0
	var approved []ApprovedGrant
	for _, g := range m.FolderGrants {
		if wantAll || slices.Contains(grantNames, g.Name) {
			if err := ValidateGrantPath(g.Path); err != nil {
				return ApprovedGrantsRecord{}, err
			}
			approved = append(approved, ApprovedGrant{
				Name: g.Name,
				Path: filepath.Clean(g.Path),
				Mode: g.Mode,
			})
		}
	}
	rec := ApprovedGrantsRecord{
		ID:         m.ID,
		Version:    m.Version,
		Grants:     approved,
		ApprovedBy: actor,
		ApprovedAt: time.Now().UTC(),
	}
	if err := WriteApprovedGrants(grantsDir, rec); err != nil {
		return ApprovedGrantsRecord{}, err
	}
	return rec, nil
}

// MissingGrants returns the names of folder grants requested by m that are not
// covered by rec (new grant, changed path, or upgraded mode ro -> rw).
func MissingGrants(m Manifest, rec *ApprovedGrantsRecord) []string {
	if len(m.FolderGrants) == 0 {
		return nil
	}
	byName := map[string]ApprovedGrant{}
	if rec != nil {
		for _, ag := range rec.Grants {
			byName[ag.Name] = ag
		}
	}
	var missing []string
	for _, g := range m.FolderGrants {
		ag, ok := byName[g.Name]
		if !ok || filepath.Clean(ag.Path) != filepath.Clean(g.Path) {
			missing = append(missing, g.Name)
			continue
		}
		if g.Mode == "rw" && ag.Mode != "rw" {
			missing = append(missing, g.Name)
		}
	}
	return missing
}

// EffectiveApprovedGrants builds ApprovedGrants for systemd drop-in generation
// from m's limits (with defaults) and the administrator-approved folder grants.
// Returns ErrGrantsApprovalRequired if m requests any unapproved grant (#1127).
func EffectiveApprovedGrants(m Manifest, rec *ApprovedGrantsRecord, network bool) (ApprovedGrants, error) {
	if missing := MissingGrants(m, rec); len(missing) > 0 {
		return ApprovedGrants{}, fmt.Errorf("%w: %s", ErrGrantsApprovalRequired, strings.Join(missing, ", "))
	}

	out := ApprovedGrants{
		Network:   network,
		MemoryMax: DefaultMemoryMax,
		CPUQuota:  DefaultCPUQuota,
		TasksMax:  DefaultTasksMax,
		IOWeight:  DefaultIOWeight,
	}
	if m.MemoryLimit != "" {
		out.MemoryMax = m.MemoryLimit
	}
	if m.Limits != nil {
		if m.Limits.MemoryMax != "" {
			out.MemoryMax = m.Limits.MemoryMax
		}
		if m.Limits.CPUQuota != "" {
			out.CPUQuota = m.Limits.CPUQuota
		}
		if m.Limits.TasksMax > 0 {
			out.TasksMax = m.Limits.TasksMax
		}
		if m.Limits.IOWeight > 0 {
			out.IOWeight = m.Limits.IOWeight
		}
	}
	if rec != nil {
		for _, g := range m.FolderGrants {
			for _, ag := range rec.Grants {
				if ag.Name == g.Name {
					// Never more than the manifest of this version asks for.
					if ag.Mode == "rw" && g.Mode == "rw" {
						out.ReadWritePaths = append(out.ReadWritePaths, ag.Path)
					} else {
						out.ReadOnlyPaths = append(out.ReadOnlyPaths, ag.Path)
					}
					break
				}
			}
		}
	}
	return out, nil
}
