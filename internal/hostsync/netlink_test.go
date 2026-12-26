package hostsync

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncNetlinkWritesDropInWhenUnitLacksNetlink(t *testing.T) {
	r := newRig(t)
	r.enabled[agentUpdateUnit] = true
	pkgDir := r.o.UnitDirs[1]
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldUnit := "[Service]\nRestrictAddressFamilies=AF_UNIX AF_INET AF_INET6\n"
	if err := os.WriteFile(filepath.Join(pkgDir, "regulus.service"), []byte(oldUnit), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "regulus-agent.service"), []byte(oldUnit), 0o644); err != nil {
		t.Fatal(err)
	}

	changes, err := Sync(context.Background(), r.o)
	if err != nil {
		t.Fatal(err)
	}

	for _, unit := range []string{"regulus.service", "regulus-agent.service"} {
		dropPath := filepath.Join(r.o.WriteDir, unit+".d", netlinkDropInFile)
		got, err := os.ReadFile(dropPath)
		if err != nil {
			t.Fatalf("%s drop-in missing: %v", unit, err)
		}
		if !strings.Contains(string(got), "RestrictAddressFamilies=AF_NETLINK") {
			t.Errorf("%s drop-in = %q, want AF_NETLINK", unit, string(got))
		}
	}
	if !r.called("systemctl daemon-reload") {
		t.Errorf("expected systemctl daemon-reload, got %v", r.calls)
	}
	if len(changes) == 0 {
		t.Errorf("expected changes to be reported")
	}
}

func TestSyncNetlinkRemovesObsoleteDropInWhenUnitHasNetlink(t *testing.T) {
	r := newRig(t)
	pkgDir := r.o.UnitDirs[1]
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	newUnit := "[Service]\nRestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK\n"
	if err := os.WriteFile(filepath.Join(pkgDir, "regulus.service"), []byte(newUnit), 0o644); err != nil {
		t.Fatal(err)
	}
	dropPath := filepath.Join(r.o.WriteDir, "regulus.service.d", netlinkDropInFile)
	if err := writeFile(dropPath, []byte(netlinkDropInBody), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Sync(context.Background(), r.o); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dropPath); !os.IsNotExist(err) {
		t.Errorf("expected obsolete drop-in to be removed, stat err = %v", err)
	}
}

func TestSyncNetlinkRespectsAdminDropIn(t *testing.T) {
	r := newRig(t)
	pkgDir := r.o.UnitDirs[1]
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldUnit := "[Service]\nRestrictAddressFamilies=AF_UNIX AF_INET AF_INET6\n"
	if err := os.WriteFile(filepath.Join(pkgDir, "regulus.service"), []byte(oldUnit), 0o644); err != nil {
		t.Fatal(err)
	}
	adminDrop := filepath.Join(r.o.WriteDir, "regulus.service.d", "99-custom.conf")
	if err := writeFile(adminDrop, []byte("[Service]\nRestrictAddressFamilies=AF_UNIX\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Sync(context.Background(), r.o); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.o.WriteDir, "regulus.service.d", netlinkDropInFile)); !os.IsNotExist(err) {
		t.Errorf("expected no drop-in when admin already set RestrictAddressFamilies")
	}
}
