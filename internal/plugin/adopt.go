package plugin

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// AdoptExistingPlugins creates a dedicated user and InstallRecord for each
// plugin found in pluginsDir that does not yet have one (UPD-1, UPD-6, #1129).
// Already-recorded plugins are left untouched.
func AdoptExistingPlugins(pluginsDir, recordsDir, sysusersDir, stateBaseDir string, um UserManager) ([]string, error) {
	if pluginsDir == "" || recordsDir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(pluginsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var notes []string
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		id := ent.Name()
		if !ValidID(id) {
			continue
		}
		if _, err := ReadInstallRecord(recordsDir, id); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return notes, err
		}
		pdir := filepath.Join(pluginsDir, id)
		stateDir := ""
		if stateBaseDir != "" {
			stateDir = filepath.Join(stateBaseDir, id)
		}
		rec, err := EnsurePluginUser(recordsDir, sysusersDir, id, pdir, stateDir, um)
		if err != nil {
			return notes, fmt.Errorf("adopt plugin %s: %w", id, err)
		}
		rec.State = RecordStateInstalled
		if target, lerr := os.Readlink(filepath.Join(pdir, CurrentName)); lerr == nil && target != "" {
			rec.Versions = []string{target}
		}
		if err := WriteInstallRecord(recordsDir, rec); err != nil {
			return notes, fmt.Errorf("finalize adopted plugin record %s: %w", id, err)
		}
		notes = append(notes, fmt.Sprintf("adopted plugin %s (%s)", id, rec.User))
	}
	return notes, nil
}
