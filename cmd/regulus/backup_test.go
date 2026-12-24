package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/pki"
	"github.com/CodexCircle/Regulus/internal/storage"
)

func TestBackupAndRestoreCommands(t *testing.T) {
	src := t.TempDir()
	db, err := storage.Open(context.Background(), storage.Config{DataDir: src})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users (username, password_hash, role, created_at) VALUES ('admin', 'h', 'admin', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	_ = os.WriteFile(filepath.Join(src, "secret.key"), []byte("k"), 0o600)

	pp := filepath.Join(t.TempDir(), "pp")
	_ = os.WriteFile(pp, []byte("a long passphrase\n"), 0o600)
	out := filepath.Join(t.TempDir(), "hub.rgb")
	noEnv := func(string) string { return "" }
	var so, se bytes.Buffer
	if code := backupCmd([]string{out, "--data-dir", src, "--passphrase-file", pp}, noEnv, nil, &so, &se, nil, "1.2.3"); code != 0 {
		t.Fatalf("backup: %d %s", code, se.String())
	}
	if info, err := os.Stat(out); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("file: %v %v", info, err)
	}
	// An existing file is never replaced.
	se.Reset()
	if code := backupCmd([]string{out, "--data-dir", src, "--passphrase-file", pp}, noEnv, nil, &so, &se, nil, "1.2.3"); code == 0 || !strings.Contains(se.String(), "exists") {
		t.Errorf("second backup: %d %s", code, se.String())
	}

	dst := t.TempDir()
	so.Reset()
	se.Reset()
	if code := restoreCmd([]string{out, "--data-dir", dst, "--passphrase-file", pp}, noEnv, nil, &so, &se, nil); code != 0 {
		t.Fatalf("restore: %d %s", code, se.String())
	}
	if !strings.Contains(so.String(), "Restored the backup") {
		t.Errorf("output = %s", so.String())
	}
	// Into a directory that has a hub: refused, nothing changed.
	se.Reset()
	if code := restoreCmd([]string{out, "--data-dir", dst, "--passphrase-file", pp}, noEnv, nil, &so, &se, nil); code == 0 || !strings.Contains(se.String(), "already holds") {
		t.Errorf("restore over a hub: %d %s", code, se.String())
	}
	// A wrong passphrase.
	bad := filepath.Join(t.TempDir(), "bad")
	_ = os.WriteFile(bad, []byte("nope\n"), 0o600)
	se.Reset()
	if code := restoreCmd([]string{out, "--data-dir", t.TempDir(), "--passphrase-file", bad}, noEnv, nil, &so, &se, nil); code == 0 || !strings.Contains(se.String(), "passphrase") {
		t.Errorf("wrong passphrase: %d %s", code, se.String())
	}
}

// --with-config adds config.yaml and regulus.env, and a restore puts them in
// data_dir/restored-config, never in /etc (#418).
func TestBackupWithConfigAndRestoreIntoARestoredConfigDirectory(t *testing.T) {
	src := t.TempDir()
	db, err := storage.Open(context.Background(), storage.Config{DataDir: src})
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	etc := t.TempDir()
	cfgFile := filepath.Join(etc, "config.yaml")
	_ = os.WriteFile(cfgFile, []byte("listen: 127.0.0.1:8080\n"), 0o640)
	_ = os.WriteFile(filepath.Join(etc, "regulus.env"), []byte("REGULUS_DATABASE_PASSWORD=hunter2\n"), 0o640)

	pp := filepath.Join(t.TempDir(), "pp")
	_ = os.WriteFile(pp, []byte("a long passphrase\n"), 0o600)
	out := filepath.Join(t.TempDir(), "hub.rgb")
	noEnv := func(string) string { return "" }
	var so, se bytes.Buffer
	args := []string{out, "--data-dir", src, "--config", cfgFile, "--passphrase-file", pp, "--with-config"}
	if code := backupCmd(args, noEnv, nil, &so, &se, nil, "1.2.3"); code != 0 {
		t.Fatalf("backup: %d %s", code, se.String())
	}
	if !strings.Contains(so.String(), "regulus.env") {
		t.Errorf("the output does not say the file holds the configuration: %s", so.String())
	}

	dst := t.TempDir()
	so.Reset()
	if code := restoreCmd([]string{out, "--data-dir", dst, "--passphrase-file", pp}, noEnv, nil, &so, &se, nil); code != 0 {
		t.Fatalf("restore: %d %s", code, se.String())
	}
	got, err := os.ReadFile(filepath.Join(dst, "restored-config", "regulus.env"))
	if err != nil || !strings.Contains(string(got), "hunter2") {
		t.Fatalf("regulus.env not restored: %v %q", err, got)
	}
	if info, _ := os.Stat(filepath.Join(dst, "restored-config", "regulus.env")); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", info.Mode().Perm())
	}
	if !strings.Contains(so.String(), "nothing was written to /etc") {
		t.Errorf("output = %s", so.String())
	}

	// Without the flag the configuration is not in the file.
	out2 := filepath.Join(t.TempDir(), "plain.rgb")
	if code := backupCmd([]string{out2, "--data-dir", src, "--passphrase-file", pp}, noEnv, nil, &so, &se, nil, "1.2.3"); code != 0 {
		t.Fatal(se.String())
	}
	dst2 := t.TempDir()
	if code := restoreCmd([]string{out2, "--data-dir", dst2, "--passphrase-file", pp}, noEnv, nil, &so, &se, nil); code != 0 {
		t.Fatal(se.String())
	}
	if _, err := os.Stat(filepath.Join(dst2, "restored-config")); !os.IsNotExist(err) {
		t.Errorf("a backup without --with-config has configuration: %v", err)
	}

	// A configuration that is not there is an error, not a silent omission.
	se.Reset()
	if code := backupCmd([]string{filepath.Join(t.TempDir(), "x.rgb"), "--data-dir", src, "--config", filepath.Join(etc, "nothing.yaml"), "--passphrase-file", pp, "--with-config"}, noEnv, nil, &so, &se, nil, "1.2.3"); code != 1 && code != 2 {
		t.Errorf("code %d: %s", code, se.String())
	}
}

// A restore names the root CA it brought back, and says so when there is none:
// the hub would make a new one, which no enrolled agent accepts (#1075).
func TestRestoreReportsTheRootCA(t *testing.T) {
	for name, withCA := range map[string]bool{"with a CA": true, "without a CA": false} {
		t.Run(name, func(t *testing.T) {
			src := t.TempDir()
			db, err := storage.Open(context.Background(), storage.Config{DataDir: src})
			if err != nil {
				t.Fatal(err)
			}
			_ = db.Close()
			_ = os.WriteFile(filepath.Join(src, "secret.key"), []byte("k"), 0o600)
			var fingerprint string
			if withCA {
				ca, err := pki.LoadOrCreate(filepath.Join(src, "pki"), time.Now())
				if err != nil {
					t.Fatal(err)
				}
				fingerprint = ca.Fingerprint()
			}
			pp := filepath.Join(t.TempDir(), "pp")
			_ = os.WriteFile(pp, []byte("a long passphrase\n"), 0o600)
			out := filepath.Join(t.TempDir(), "hub.rgb")
			noEnv := func(string) string { return "" }
			var so, se bytes.Buffer
			if code := backupCmd([]string{out, "--data-dir", src, "--passphrase-file", pp}, noEnv, nil, &so, &se, nil, "1.2.3"); code != 0 {
				t.Fatalf("backup: %d %s", code, se.String())
			}
			so.Reset()
			dst := t.TempDir()
			if code := restoreCmd([]string{out, "--data-dir", dst, "--passphrase-file", pp}, noEnv, nil, &so, &se, nil); code != 0 {
				t.Fatalf("restore: %d %s", code, se.String())
			}
			if withCA {
				if !strings.Contains(so.String(), "Root CA fingerprint: "+fingerprint) {
					t.Errorf("stdout = %q", so.String())
				}
				return
			}
			if !strings.Contains(se.String(), "WARNING: no usable root CA") || strings.Contains(so.String(), "Root CA fingerprint") {
				t.Errorf("stdout = %q, stderr = %q", so.String(), se.String())
			}
			if _, err := os.Stat(filepath.Join(dst, "pki", "ca.key")); err == nil {
				t.Error("the restore made a CA")
			}
		})
	}
}
