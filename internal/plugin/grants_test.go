package plugin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/roothelper/roothelpertest"
)

func TestManifestLimitsAndFolderGrantsValidation(t *testing.T) {
	validYAML := `
id: backup-helper
version: 1.0.0
name: Backup Helper
api: 1
components:
  hub:
    command: bin/backup
limits:
  memory_max: 512M
  cpu_quota: 150%
  tasks_max: 32
  io_weight: 200
folder_grants:
  - name: media-ro
    path: /srv/media
    mode: ro
    reason:
      en: Read media files to back them up
      it: Legge i file multimediali per il backup
`
	m, err := ParseManifest(strings.NewReader(validYAML))
	if err != nil {
		t.Fatalf("ParseManifest valid: %v", err)
	}
	if m.Limits == nil || m.Limits.MemoryMax != "512M" || m.Limits.CPUQuota != "150%" || m.Limits.TasksMax != 32 || m.Limits.IOWeight != 200 {
		t.Fatalf("unexpected limits: %+v", m.Limits)
	}
	if len(m.FolderGrants) != 1 || m.FolderGrants[0].Name != "media-ro" || m.FolderGrants[0].Mode != "ro" {
		t.Fatalf("unexpected folder_grants: %+v", m.FolderGrants)
	}

	badPaths := []string{
		"/var/lib/regulus/db",
		"/etc/regulus/secret.key",
		"/proc/1",
		"/sys/kernel",
		"/dev/sda",
		"/boot/efi",
		"/run/docker.sock",
		"relative/path",
	}
	for _, bp := range badPaths {
		bad := strings.Replace(validYAML, "/srv/media", bp, 1)
		if _, err := ParseManifest(strings.NewReader(bad)); err == nil {
			t.Errorf("expected error for forbidden folder_grants path %q", bp)
		}
	}
}

func TestFolderGrantsApprovalAndHelperEnforcement(t *testing.T) {
	tmp := t.TempDir()
	pluginsDir := filepath.Join(tmp, "plugins")
	systemdDir := filepath.Join(tmp, "systemd")
	grantsDir := filepath.Join(tmp, "grants")
	recordsDir := filepath.Join(tmp, "records")
	runDir := filepath.Join(tmp, "run")

	pdir := filepath.Join(pluginsDir, "mira")
	if err := os.MkdirAll(filepath.Join(pdir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pdir, "bin", "mira"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifestYAML := `id: mira
version: 1.0.0
name: Mira
api: 1
components:
  hub:
    command: bin/mira
limits:
  memory_max: 256M
  cpu_quota: 80%
  tasks_max: 24
  io_weight: 150
folder_grants:
  - name: spool
    path: /var/spool/mail
    mode: ro
    reason:
      en: Read mail spool
`
	if err := os.WriteFile(filepath.Join(pdir, ManifestName), []byte(manifestYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	var cmds []string
	sock := filepath.Join(tmp, "helper.sock")
	srv := roothelper.NewServer(roothelper.Options{
		SocketPath:  sock,
		AllowedUIDs: []uint32{uint32(os.Getuid())},
	})
	RegisterHelperOps(srv, HelperConfig{
		PluginsDir: pluginsDir,
		SystemdDir: systemdDir,
		GrantsDir:  grantsDir,
		RecordsDir: recordsDir,
		RunDir:     runDir,
		HubGroup:   "regulus",
		Run: func(_ context.Context, name string, args ...string) error {
			cmds = append(cmds, name+" "+strings.Join(args, " "))
			return nil
		},
	})
	roothelpertest.Serve(t, srv, sock)
	c := roothelper.NewClient(sock)
	ctx := context.Background()

	// 1. Start without approval must be refused (#1127).
	resp, err := c.Call(ctx, OpPluginStart, "mira", nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.OK || resp.Code != roothelper.CodeRefused || !strings.Contains(resp.Message, "approval") {
		t.Fatalf("expected refused approval error, got %+v", resp)
	}

	// 2. Approve grants via root helper (reads manifest from disk, ARCH-4).
	resp, err = c.Call(ctx, OpPluginApproveGrants, "mira", approveGrantsArgs{Actor: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if !resp.OK {
		t.Fatalf("approve grants failed: %+v", resp)
	}

	// 3. Start now succeeds, writes drop-in with ReadOnlyPaths + limits, writes & starts .socket (#1130).
	cmds = nil
	resp, err = c.Call(ctx, OpPluginStart, "mira", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !resp.OK {
		t.Fatalf("start after approval failed: %+v", resp)
	}
	dropIn, err := os.ReadFile(filepath.Join(systemdDir, "regulus-plugin@mira.service.d", "override.conf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"ReadOnlyPaths=/var/spool/mail",
		"MemoryMax=256M",
		"CPUQuota=80%",
		"TasksMax=24",
		"IOWeight=150",
	} {
		if !strings.Contains(string(dropIn), want) {
			t.Errorf("drop-in missing %q:\n%s", want, string(dropIn))
		}
	}
	sockUnit, err := os.ReadFile(filepath.Join(systemdDir, "regulus-plugin@mira.socket"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sockUnit), "SocketUser="+PluginUser("mira")) || !strings.Contains(string(sockUnit), "SocketGroup=regulus") {
		t.Errorf("unexpected socket unit:\n%s", string(sockUnit))
	}
	if PluginUser("mira") == PluginUser("other-plugin") {
		t.Fatal("distinct plugins must have distinct users")
	}
	joinedCmds := strings.Join(cmds, "\n")
	if !strings.Contains(joinedCmds, "systemctl start regulus-plugin@mira.socket") || !strings.Contains(joinedCmds, "systemctl start regulus-plugin@mira.service") {
		t.Errorf("expected socket and service start commands, got:\n%s", joinedCmds)
	}

	// 4. New version asking for rw instead of ro must be refused until re-approved.
	expandedYAML := strings.Replace(manifestYAML, "mode: ro", "mode: rw", 1)
	expandedYAML = strings.Replace(expandedYAML, "version: 1.0.0", "version: 1.1.0", 1)
	if err := os.WriteFile(filepath.Join(pdir, ManifestName), []byte(expandedYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	resp, err = c.Call(ctx, OpPluginRestart, "mira", nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.OK || resp.Code != roothelper.CodeRefused {
		t.Fatalf("expected restart with expanded grant to be refused, got %+v", resp)
	}
	m, err := ParseManifest(strings.NewReader(expandedYAML))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := ReadApprovedGrants(grantsDir, "mira")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := EffectiveApprovedGrants(m, &rec, false); !errors.Is(err, ErrGrantsApprovalRequired) {
		t.Fatalf("expected ErrGrantsApprovalRequired, got %v", err)
	}

	// 5. Stop stops both service and socket.
	cmds = nil
	resp, err = c.Call(ctx, OpPluginStop, "mira", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !resp.OK {
		t.Fatalf("stop failed: %+v", resp)
	}
	joinedCmds = strings.Join(cmds, "\n")
	if !strings.Contains(joinedCmds, "systemctl stop regulus-plugin@mira.service") || !strings.Contains(joinedCmds, "systemctl stop regulus-plugin@mira.socket") {
		t.Errorf("expected service and socket stop commands, got:\n%s", joinedCmds)
	}
}
