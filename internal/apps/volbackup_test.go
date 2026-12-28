package apps

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestBackupVerifyAndRestoreVolumes(t *testing.T) {
	tmp := t.TempDir()
	srcVol := filepath.Join(tmp, "src-data")
	if err := os.MkdirAll(srcVol, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcVol, "config.db"), []byte("hello-volume"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stopped, started bool
	manifest, archive, err := BackupVolumes(context.Background(), VolumeBackupOptions{
		AppID:       "immich",
		Consistency: "stop",
		Volumes:     map[string]string{"data": srcVol},
		Passphrase:  "correct-horse-battery-staple",
		WorkFactor:  4,
		StopApp:     func(context.Context, string) error { stopped = true; return nil },
		StartApp:    func(context.Context, string) error { started = true; return nil },
	})
	if err != nil {
		t.Fatalf("BackupVolumes failed: %v", err)
	}
	if !stopped || !started {
		t.Fatalf("expected stop/start lifecycle calls for stop consistency: stopped=%v started=%v", stopped, started)
	}
	if !manifest.Encrypted || len(manifest.Files) != 1 {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}

	// Wrong passphrase fails.
	if _, err := VerifyVolumeBackup(archive, "wrong-passphrase"); err == nil {
		t.Fatalf("expected error with wrong passphrase")
	}

	// Correct passphrase verifies.
	verified, err := VerifyVolumeBackup(archive, "correct-horse-battery-staple")
	if err != nil || verified.AppID != "immich" {
		t.Fatalf("VerifyVolumeBackup failed: %v", err)
	}

	// Restore to a new directory.
	dstVol := filepath.Join(tmp, "dst-data")
	var rStopped, rStarted bool
	_, err = RestoreVolumes(context.Background(), VolumeRestoreOptions{
		AppID:         "immich",
		TargetVolumes: map[string]string{"data": dstVol},
		Passphrase:    "correct-horse-battery-staple",
		StopApp:       func(context.Context, string) error { rStopped = true; return nil },
		StartApp:      func(context.Context, string) error { rStarted = true; return nil },
	}, archive)
	if err != nil {
		t.Fatalf("RestoreVolumes failed: %v", err)
	}
	if !rStopped || !rStarted {
		t.Fatalf("expected stop/start on restore")
	}
	got, err := os.ReadFile(filepath.Join(dstVol, "config.db"))
	if err != nil || string(got) != "hello-volume" {
		t.Fatalf("restored content = %q, err = %v", string(got), err)
	}
}
