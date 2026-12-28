package plugin

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeUserManager struct {
	users   map[string][2]int
	nextUID int
	create  bool
	removed []string
	failAt  string
}

func newFakeUserManager() *fakeUserManager {
	return &fakeUserManager{
		users:   make(map[string][2]int),
		nextUID: 900,
	}
}

func (f *fakeUserManager) LookupUser(name string) (int, int, bool, error) {
	ids, ok := f.users[name]
	return ids[0], ids[1], ok, nil
}

func (f *fakeUserManager) CreateSystemUser(name, _, _ string) (int, int, error) {
	if f.failAt == "create" {
		return 0, 0, errors.New("simulated create failure")
	}
	f.nextUID++
	f.users[name] = [2]int{f.nextUID, f.nextUID}
	f.create = true
	return f.nextUID, f.nextUID, nil
}

func (f *fakeUserManager) RemoveSystemUser(name string) error {
	if f.failAt == "remove" {
		return errors.New("simulated remove failure")
	}
	delete(f.users, name)
	f.removed = append(f.removed, name)
	return nil
}

func TestEnsurePluginUserWritesRecordBeforeChanges(t *testing.T) {
	root := t.TempDir()
	recordsDir := filepath.Join(root, "records")
	sysusersDir := filepath.Join(root, "sysusers.d")
	progDir := filepath.Join(root, "plugins", "mira")
	stateDir := filepath.Join(root, "state", "mira")

	um := newFakeUserManager()
	um.failAt = "create"

	_, err := EnsurePluginUser(recordsDir, sysusersDir, "mira", progDir, stateDir, um)
	if err == nil {
		t.Fatal("expected error on simulated user creation failure")
	}

	// ENG-5: Install record must already exist on disk in "installing" state.
	rec, rerr := ReadInstallRecord(recordsDir, "mira")
	if rerr != nil {
		t.Fatalf("expected install record written before changes: %v", rerr)
	}
	if rec.State != RecordStateInstalling {
		t.Errorf("record state = %q, want %q", rec.State, RecordStateInstalling)
	}
	if rec.CreatedUser {
		t.Error("CreatedUser should be false after failed creation")
	}

	// Interrupted install can now be cleaned up from the record.
	if err := CleanRemoveFromRecord(recordsDir, "mira", false, um); err != nil {
		t.Fatalf("CleanRemoveFromRecord after interrupted install: %v", err)
	}
	if _, err := ReadInstallRecord(recordsDir, "mira"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected install record removed, got err=%v", err)
	}
}

func TestEnsurePluginUserRefusesPreExistingUser(t *testing.T) {
	root := t.TempDir()
	recordsDir := filepath.Join(root, "records")
	sysusersDir := filepath.Join(root, "sysusers.d")
	um := newFakeUserManager()
	um.users[PluginUser("mira")] = [2]int{500, 500} // pre-existing, not created by Regulus

	_, err := EnsurePluginUser(recordsDir, sysusersDir, "mira", "/p/mira", "/s/mira", um)
	if err == nil || !strings.Contains(err.Error(), "not created by Regulus") {
		t.Fatalf("expected refusal for pre-existing user, got %v", err)
	}

	// CleanRemoveFromRecord must NEVER remove a pre-existing user.
	if err := CleanRemoveFromRecord(recordsDir, "mira", false, um); err != nil {
		t.Fatalf("CleanRemoveFromRecord: %v", err)
	}
	if _, _, exists, _ := um.LookupUser(PluginUser("mira")); !exists {
		t.Error("pre-existing user was deleted")
	}
}

func TestCleanRemoveFromRecordKeepsStateByDefaultAndDeletesOnRequest(t *testing.T) {
	root := t.TempDir()
	recordsDir := filepath.Join(root, "records")
	sysusersDir := filepath.Join(root, "sysusers.d")
	progDir := filepath.Join(root, "plugins", "mira")
	stateDir := filepath.Join(root, "state", "mira")
	if err := os.MkdirAll(progDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	stateFile := filepath.Join(stateDir, "data.db")
	if err := os.WriteFile(stateFile, []byte("keep-me"), 0o600); err != nil {
		t.Fatal(err)
	}

	um := newFakeUserManager()
	rec, err := EnsurePluginUser(recordsDir, sysusersDir, "mira", progDir, stateDir, um)
	if err != nil {
		t.Fatalf("EnsurePluginUser: %v", err)
	}
	if !rec.CreatedUser || rec.UID == 0 {
		t.Fatalf("unexpected record: %+v", rec)
	}
	if _, err := os.Stat(rec.SysusersFile); err != nil {
		t.Fatalf("sysusers file missing: %v", err)
	}

	// Interrupted removal: simulate failure during user removal, then retry.
	um.failAt = "remove"
	if err := CleanRemoveFromRecord(recordsDir, "mira", false, um); err == nil {
		t.Fatal("expected simulated remove error")
	}
	// Record should still exist in removing state so retry can finish it.
	rec, err = ReadInstallRecord(recordsDir, "mira")
	if err != nil || rec.State != RecordStateRemoving {
		t.Fatalf("expected record in removing state, got %+v, err=%v", rec, err)
	}

	um.failAt = ""
	if err := CleanRemoveFromRecord(recordsDir, "mira", false, um); err != nil {
		t.Fatalf("retry CleanRemoveFromRecord: %v", err)
	}
	// State dir must be kept by default (ECO-5).
	if _, err := os.Stat(stateFile); err != nil {
		t.Errorf("expected state file to be kept by default: %v", err)
	}
	if _, err := os.Stat(progDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected program dir removed, err=%v", err)
	}
	if _, _, exists, _ := um.LookupUser(PluginUser("mira")); exists {
		t.Error("expected Regulus-created user to be removed")
	}

	// Now test deleteData=true removes stateDir as well.
	if err := os.MkdirAll(progDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsurePluginUser(recordsDir, sysusersDir, "mira", progDir, stateDir, um); err != nil {
		t.Fatal(err)
	}
	if err := CleanRemoveFromRecord(recordsDir, "mira", true, um); err != nil {
		t.Fatalf("CleanRemoveFromRecord deleteData=true: %v", err)
	}
	if _, err := os.Stat(stateDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected state dir removed when deleteData=true, err=%v", err)
	}
}
