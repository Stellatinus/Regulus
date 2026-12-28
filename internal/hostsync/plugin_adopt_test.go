package hostsync

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CodexCircle/Regulus/packaging"
)

func TestHostSyncInstallsTemplateUnitAndCallsAdoptPlugins(t *testing.T) {
	dir := t.TempDir()
	writeDir := filepath.Join(dir, "systemd")
	pluginsDir := filepath.Join(dir, "plugins")
	envFile := filepath.Join(dir, "regulus.env")

	if err := os.MkdirAll(filepath.Join(pluginsDir, "mira", "1.0.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(envFile, []byte("REGULUS_PLUGINS_DIR="+pluginsDir+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	units := packaging.Units
	adopted := 0
	o := Options{
		UnitDirs:   []string{writeDir},
		WriteDir:   writeDir,
		PluginsDir: pluginsDir,
		AdoptPlugins: func(pd string) ([]string, error) {
			if pd != pluginsDir {
				t.Fatalf("unexpected pluginsDir %q", pd)
			}
			if adopted == 0 {
				adopted++
				return []string{"adopted plugin mira (regulus-p-12345678)"}, nil
			}
			return nil, nil
		},
		EnvFile:    envFile,
		ConfigFile: filepath.Join(dir, "config.yaml"),
		Units:      units,
		Run:        func(context.Context, string, ...string) error { return nil },
	}

	changes, err := Sync(context.Background(), o)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	joined := strings.Join(changes, "\n")
	if !strings.Contains(joined, "regulus-plugin@.service") {
		t.Errorf("expected template unit to be written, got:\n%s", joined)
	}
	if !strings.Contains(joined, "adopted plugin mira") {
		t.Errorf("expected plugin adoption note, got:\n%s", joined)
	}

	changes2, err := Sync(context.Background(), o)
	if err != nil {
		t.Fatalf("second Sync: %v", err)
	}
	if strings.Contains(strings.Join(changes2, "\n"), "adopted plugin mira") {
		t.Errorf("second Sync should be idempotent: %v", changes2)
	}
}
