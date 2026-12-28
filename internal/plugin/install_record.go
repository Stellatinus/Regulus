package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// InstallRecord states.
const (
	RecordStateInstalling = "installing"
	RecordStateInstalled  = "installed"
	RecordStateRemoving   = "removing"
)

// InstallRecord tracks every host-level artefact created for an installed
// plugin (user, sysusers.d file, directories, systemd units) so an interrupted
// install or removal can be finished cleanly from the record (ENG-5) and
// removal never leaves orphan state or deletes pre-existing users (ECO-5).
type InstallRecord struct {
	ID             string    `json:"id"`
	Versions       []string  `json:"versions,omitempty"`
	User           string    `json:"user"`
	Group          string    `json:"group"`
	UID            int       `json:"uid,omitempty"`
	GID            int       `json:"gid,omitempty"`
	CreatedUser    bool      `json:"created_user"`
	SysusersFile   string    `json:"sysusers_file,omitempty"`
	ProgramDir     string    `json:"program_dir,omitempty"`
	StateDir       string    `json:"state_dir,omitempty"`
	DropInFile     string    `json:"drop_in_file,omitempty"`
	SocketUnit     string    `json:"socket_unit,omitempty"`
	ApprovedGrants []string  `json:"approved_grants,omitempty"`
	State          string    `json:"state"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// UserManager abstracts OS user/group lookup, creation, and removal so tests
// can exercise every branch without root privileges.
type UserManager interface {
	LookupUser(name string) (uid, gid int, exists bool, err error)
	CreateSystemUser(name, home, comment string) (uid, gid int, err error)
	RemoveSystemUser(name string) error
}

// OSUserManager implements UserManager using os/user and useradd/userdel.
type OSUserManager struct{}

// LookupUser checks whether name exists in the OS user database.
func (OSUserManager) LookupUser(name string) (int, int, bool, error) {
	u, err := user.Lookup(name)
	if err != nil {
		var unknown user.UnknownUserError
		if errors.As(err, &unknown) {
			return 0, 0, false, nil
		}
		return 0, 0, false, err
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	return uid, gid, true, nil
}

// CreateSystemUser creates a locked system user and matching primary group.
func (OSUserManager) CreateSystemUser(name, home, comment string) (int, int, error) {
	if home == "" {
		home = "/nonexistent"
	}
	cmd := exec.Command("useradd",
		"--system",
		"--user-group",
		"--no-create-home",
		"--home-dir", home,
		"--shell", "/usr/sbin/nologin",
		"--comment", comment,
		name,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return 0, 0, fmt.Errorf("useradd %s: %w (%s)", name, err, strings.TrimSpace(string(out)))
	}
	uid, gid, exists, err := (OSUserManager{}).LookupUser(name)
	if err != nil {
		return 0, 0, err
	}
	if !exists {
		return 0, 0, fmt.Errorf("useradd %s succeeded but user lookup failed", name)
	}
	return uid, gid, nil
}

// RemoveSystemUser removes a system user (and its primary group if empty).
func (OSUserManager) RemoveSystemUser(name string) error {
	_, _, exists, err := (OSUserManager{}).LookupUser(name)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	cmd := exec.Command("userdel", name)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("userdel %s: %w (%s)", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// InstallRecordPath returns the path to id's install record under recordsDir.
func InstallRecordPath(recordsDir, id string) (string, error) {
	if !ValidID(id) {
		return "", fmt.Errorf("invalid plugin id %q", id)
	}
	if recordsDir == "" {
		return "", errors.New("recordsDir is empty")
	}
	return filepath.Join(recordsDir, id+".json"), nil
}

// ReadInstallRecord reads id's install record from recordsDir.
func ReadInstallRecord(recordsDir, id string) (InstallRecord, error) {
	path, err := InstallRecordPath(recordsDir, id)
	if err != nil {
		return InstallRecord{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return InstallRecord{}, err
	}
	var rec InstallRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return InstallRecord{}, fmt.Errorf("parse install record %s: %w", path, err)
	}
	return rec, nil
}

// WriteInstallRecord atomically writes rec to recordsDir.
func WriteInstallRecord(recordsDir string, rec InstallRecord) error {
	path, err := InstallRecordPath(recordsDir, rec.ID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(recordsDir, 0o755); err != nil {
		return err
	}
	if rec.UpdatedAt.IsZero() {
		rec.UpdatedAt = time.Now().UTC()
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(recordsDir, rec.ID+".json.tmp.*")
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

// RemoveInstallRecord deletes id's install record from recordsDir.
func RemoveInstallRecord(recordsDir, id string) error {
	path, err := InstallRecordPath(recordsDir, id)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// SysusersContent returns the systemd-sysusers(5) configuration line for id.
func SysusersContent(id string) (string, error) {
	if !ValidID(id) {
		return "", fmt.Errorf("invalid plugin id %q", id)
	}
	userName := PluginUser(id)
	return fmt.Sprintf("u %s - \"Regulus plugin %s\" /var/lib/regulus-plugins/%s /usr/sbin/nologin\n",
		userName, id, id), nil
}

// WriteSysusers writes the systemd-sysusers drop-in for id under sysusersDir
// and returns the written file path.
func WriteSysusers(sysusersDir, id string) (string, error) {
	content, err := SysusersContent(id)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(sysusersDir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(sysusersDir, fmt.Sprintf("regulus-plugin-%s.conf", id))
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// EnsurePluginUser writes an initial install record before making host changes
// (ENG-5), ensures the plugin's dedicated system user exists (refusing any
// pre-existing user not created by Regulus), and updates the record.
func EnsurePluginUser(recordsDir, sysusersDir, id, programDir, stateDir string, um UserManager) (InstallRecord, error) {
	if !ValidID(id) {
		return InstallRecord{}, fmt.Errorf("invalid plugin id %q", id)
	}
	userName := PluginUser(id)

	rec, err := ReadInstallRecord(recordsDir, id)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return InstallRecord{}, err
	}
	if errors.Is(err, os.ErrNotExist) {
		rec = InstallRecord{
			ID:         id,
			User:       userName,
			Group:      userName,
			ProgramDir: programDir,
			StateDir:   stateDir,
			State:      RecordStateInstalling,
		}
		// Write record BEFORE creating any OS user or directory (ENG-5).
		if err := WriteInstallRecord(recordsDir, rec); err != nil {
			return InstallRecord{}, err
		}
	} else {
		rec.ProgramDir = programDir
		rec.StateDir = stateDir
		rec.State = RecordStateInstalling
		rec.UpdatedAt = time.Now().UTC()
		if err := WriteInstallRecord(recordsDir, rec); err != nil {
			return InstallRecord{}, err
		}
	}

	if um != nil {
		uid, gid, exists, err := um.LookupUser(userName)
		if err != nil {
			return rec, err
		}
		if exists {
			if !rec.CreatedUser {
				return rec, fmt.Errorf("system user %s already exists and was not created by Regulus", userName)
			}
			rec.UID = uid
			rec.GID = gid
		} else {
			uid, gid, err = um.CreateSystemUser(userName, stateDir, "Regulus plugin "+id)
			if err != nil {
				return rec, err
			}
			rec.CreatedUser = true
			rec.UID = uid
			rec.GID = gid
		}
	}

	if sysusersDir != "" {
		suPath, err := WriteSysusers(sysusersDir, id)
		if err != nil {
			return rec, err
		}
		rec.SysusersFile = suPath
	}

	rec.UpdatedAt = time.Now().UTC()
	if err := WriteInstallRecord(recordsDir, rec); err != nil {
		return rec, err
	}
	return rec, nil
}

// CleanRemoveFromRecord finishes removing a plugin (including an interrupted
// install or removal) using its InstallRecord. StateDir is kept unless
// deleteData is true (ECO-5). Pre-existing users (CreatedUser=false) are never
// deleted.
func CleanRemoveFromRecord(recordsDir, id string, deleteData bool, um UserManager) error {
	rec, err := ReadInstallRecord(recordsDir, id)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}

	rec.State = RecordStateRemoving
	rec.UpdatedAt = time.Now().UTC()
	if err := WriteInstallRecord(recordsDir, rec); err != nil {
		return err
	}

	if rec.DropInFile != "" {
		if err := os.Remove(rec.DropInFile); err != nil && !os.IsNotExist(err) {
			return err
		}
		// Remove the .d directory if empty.
		_ = os.Remove(filepath.Dir(rec.DropInFile))
	}
	if rec.SocketUnit != "" {
		if err := os.Remove(rec.SocketUnit); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if rec.SysusersFile != "" {
		if err := os.Remove(rec.SysusersFile); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if rec.ProgramDir != "" {
		if err := os.RemoveAll(rec.ProgramDir); err != nil {
			return err
		}
	}
	if deleteData && rec.StateDir != "" {
		if err := os.RemoveAll(rec.StateDir); err != nil {
			return err
		}
	}
	if rec.CreatedUser && rec.User != "" && um != nil {
		if err := um.RemoveSystemUser(rec.User); err != nil {
			return err
		}
	}
	return RemoveInstallRecord(recordsDir, id)
}
