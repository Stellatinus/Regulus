package update

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/CodexCircle/Regulus/internal/hostsync"
)

const unitsSnapshotDir = "units-snapshot"

type unitsManifest struct {
	Files []string `json:"files"`
}

func isRegulusUnitName(name string) bool {
	if !strings.HasPrefix(name, "regulus") {
		return false
	}
	return strings.HasSuffix(name, ".service") || strings.HasSuffix(name, ".path") || strings.HasSuffix(name, ".socket")
}

// snapshotUnits copies any existing regulus* unit files from unitDir into
// stateDir/units-snapshot before an update changes them (#1357, ENG-5).
func snapshotUnits(stateDir, unitDir string) error {
	if stateDir == "" || unitDir == "" {
		return nil
	}
	snapDir := filepath.Join(stateDir, unitsSnapshotDir)
	if err := os.RemoveAll(snapDir); err != nil {
		return err
	}
	if err := os.MkdirAll(snapDir, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(unitDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return writeUnitsManifest(snapDir, nil)
		}
		return err
	}
	var files []string
	for _, ent := range entries {
		name := ent.Name()
		if !isRegulusUnitName(name) {
			continue
		}
		src := filepath.Join(unitDir, name)
		info, err := os.Lstat(src)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(snapDir, name), data, 0o600); err != nil {
			return err
		}
		files = append(files, name)
	}
	return writeUnitsManifest(snapDir, files)
}

func writeUnitsManifest(snapDir string, files []string) error {
	data, err := json.Marshal(unitsManifest{Files: files})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(snapDir, "manifest.json"), data, 0o600)
}

// restoreUnits restores unitDir to its pre-update state from stateDir/units-snapshot
// and removes any new host-sync-managed unit files added during the failed update (#1357).
func restoreUnits(stateDir, unitDir string) error {
	if stateDir == "" || unitDir == "" {
		return nil
	}
	snapDir := filepath.Join(stateDir, unitsSnapshotDir)
	raw, err := os.ReadFile(filepath.Join(snapDir, "manifest.json"))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	var man unitsManifest
	if err := json.Unmarshal(raw, &man); err != nil {
		return fmt.Errorf("reading units snapshot manifest: %w", err)
	}
	kept := map[string]bool{}
	for _, name := range man.Files {
		if !isRegulusUnitName(name) {
			continue
		}
		kept[name] = true
		data, err := os.ReadFile(filepath.Join(snapDir, name))
		if err != nil {
			return err
		}
		if err := os.MkdirAll(unitDir, 0o755); err != nil {
			return err
		}
		dst := filepath.Join(unitDir, name)
		tmp := dst + ".rollback.tmp"
		if err := os.WriteFile(tmp, data, 0o644); err != nil {
			return err
		}
		if err := os.Chmod(tmp, 0o644); err != nil {
			_ = os.Remove(tmp)
			return err
		}
		if err := os.Rename(tmp, dst); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	entries, err := os.ReadDir(unitDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, ent := range entries {
		name := ent.Name()
		if kept[name] || !isRegulusUnitName(name) {
			continue
		}
		p := filepath.Join(unitDir, name)
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if _, ok := hostsync.ParseManagedUnit(data); ok {
			_ = os.Remove(p)
		}
	}
	return nil
}

func clearUnitsSnapshot(stateDir string) {
	if stateDir == "" {
		return
	}
	_ = os.RemoveAll(filepath.Join(stateDir, unitsSnapshotDir))
}
