package inventory

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

func TestInventoryHelperOpsConsentAndMetadataOnly(t *testing.T) {
	root := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("etc/sudoers", "# comment\nroot ALL=(ALL:ALL) ALL\nalice ALL=(ALL) NOPASSWD: SUDOSECRET\n")
	mustWrite("etc/sudoers.d/extra", "bob ALL=(ALL) ALL\n")
	mustWrite("var/spool/cron/crontabs/alice", "# comment\n0 * * * * /usr/local/bin/job --token=CRONSECRET\n")
	mustWrite("etc/shadow", "root:$6$HASHSECRET:19000:0:99999:7:::\nalice:!$6$LOCKED:19000:0:99999:7:::\n")
	mustWrite("sys/class/dmi/id/product_serial", "PROD-123\n")
	mustWrite("sys/class/dmi/id/board_serial", "BOARD-456\n")
	mustWrite("etc/ufw/ufw.conf", "ENABLED=yes\n")
	mustWrite("proc/4242/comm", "sshd\n")
	if err := os.MkdirAll(filepath.Join(root, "proc/4242/fd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("socket:[999]", filepath.Join(root, "proc/4242/fd/3")); err != nil {
		t.Fatal(err)
	}

	allowed := false
	sock := filepath.Join(t.TempDir(), "helper.sock")
	srv := roothelper.NewServer(roothelper.Options{
		SocketPath:  sock,
		AllowedUIDs: []uint32{uint32(os.Getuid())},
		PeerUID:     func(*net.UnixConn) (uint32, error) { return uint32(os.Getuid()), nil },
	})
	RegisterHelperOps(srv, HelperConfig{
		Root:    root,
		Allowed: func() bool { return allowed },
		Run: func(_ context.Context, name string, _ ...string) ([]byte, error) {
			if name == "ufw" {
				return []byte("Status: active\nTo Action From\n-- ------ ----\n22/tcp ALLOW Anywhere\n"), nil
			}
			return nil, os.ErrNotExist
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.ListenAndServe(ctx) }()
	for range 50 {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	client := roothelper.NewClient(sock)

	// Without local opt-in (SEC-2), every operation must be refused.
	for _, op := range []string{OpSudoSummary, OpUserCrontabsSummary, OpFirewallSummary, OpAccountLocks, OpDMISerials, OpSocketOwners} {
		resp, err := client.Call(ctx, op, "", nil)
		if err != nil {
			t.Fatalf("%s call err: %v", op, err)
		}
		if resp.OK || resp.Code != roothelper.CodeRefused {
			t.Fatalf("%s without opt-in: got ok=%v code=%q, want helper_refused", op, resp.OK, resp.Code)
		}
	}

	// With local opt-in enabled, metadata & facts are returned without secrets/content (SEC-13).
	allowed = true

	resp, err := client.Call(ctx, OpSudoSummary, "", nil)
	if err != nil || !resp.OK {
		t.Fatalf("sudo_summary: %+v, %v", resp, err)
	}
	if strings.Contains(string(resp.Data), "SUDOSECRET") {
		t.Fatalf("sudo_summary leaked content: %s", resp.Data)
	}
	var sudo SudoSummary
	if err := json.Unmarshal(resp.Data, &sudo); err != nil || !sudo.Present || sudo.Files != 2 || sudo.Rules != 3 {
		t.Fatalf("unexpected sudo_summary: %+v (%v)", sudo, err)
	}

	resp, err = client.Call(ctx, OpUserCrontabsSummary, "", nil)
	if err != nil || !resp.OK {
		t.Fatalf("user_crontabs_summary: %+v, %v", resp, err)
	}
	if strings.Contains(string(resp.Data), "CRONSECRET") {
		t.Fatalf("user_crontabs_summary leaked content: %s", resp.Data)
	}
	var cron CrontabsSummary
	if err := json.Unmarshal(resp.Data, &cron); err != nil || !cron.Present || cron.Users != 1 || cron.Jobs != 1 {
		t.Fatalf("unexpected cron_summary: %+v (%v)", cron, err)
	}

	resp, err = client.Call(ctx, OpFirewallSummary, "", nil)
	if err != nil || !resp.OK {
		t.Fatalf("firewall_summary: %+v, %v", resp, err)
	}
	var fw FirewallSummary
	if err := json.Unmarshal(resp.Data, &fw); err != nil || !fw.Present || fw.Tool != "ufw" || fw.Rules != 1 {
		t.Fatalf("unexpected firewall_summary: %+v (%v)", fw, err)
	}

	resp, err = client.Call(ctx, OpAccountLocks, "", nil)
	if err != nil || !resp.OK {
		t.Fatalf("account_locks: %+v, %v", resp, err)
	}
	if strings.Contains(string(resp.Data), "HASHSECRET") {
		t.Fatalf("account_locks leaked shadow hash: %s", resp.Data)
	}
	var locks map[string]bool
	if err := json.Unmarshal(resp.Data, &locks); err != nil || locks["root"] || !locks["alice"] {
		t.Fatalf("unexpected account_locks: %+v (%v)", locks, err)
	}

	resp, err = client.Call(ctx, OpDMISerials, "", nil)
	if err != nil || !resp.OK {
		t.Fatalf("dmi_serials: %+v, %v", resp, err)
	}
	var dmi DMISerials
	if err := json.Unmarshal(resp.Data, &dmi); err != nil || dmi.ProductSerial != "PROD-123" || dmi.BoardSerial != "BOARD-456" {
		t.Fatalf("unexpected dmi_serials: %+v (%v)", dmi, err)
	}

	resp, err = client.Call(ctx, OpSocketOwners, "", nil)
	if err != nil || !resp.OK {
		t.Fatalf("socket_owners: %+v, %v", resp, err)
	}
	var owners []SocketOwner
	if err := json.Unmarshal(resp.Data, &owners); err != nil || len(owners) != 1 || owners[0].Inode != "999" || owners[0].Comm != "sshd" {
		t.Fatalf("unexpected socket_owners: %+v (%v)", owners, err)
	}
}
