package hub

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/automation"
	"github.com/CodexCircle/Regulus/internal/config"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/nodessh"
	"github.com/CodexCircle/Regulus/internal/notify"
	"github.com/CodexCircle/Regulus/internal/storage"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

func TestReplicationEveryWritePathMatchesChecksums(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Now().UTC()

	cfg := config.Default()
	cfg.BuiltinAgent = false
	cfg.AgentListen = "127.0.0.1:0"
	cfg.DataDir = t.TempDir()

	// Pair the standby before starting the hub so every startup seed and
	// subsequent write is recorded in replication_log.
	preDB := storagetest.Open(t, cfg.DataDir)
	if err := storage.PairReplicationPeer(ctx, preDB, "hub-standby", now); err != nil {
		t.Fatal(err)
	}
	_ = preDB.Close()

	h := startHubIn(t, cfg)
	waitFor(t, "the agent listener", func() bool { return h.AgentAddr() != "" })
	dst := storagetest.Open(t, filepath.Join(t.TempDir(), "replica"))

	// 1. Settings
	if err := h.saveSetting(ctx, "test.key", "v1"); err != nil {
		t.Fatal(err)
	}
	if err := h.saveSetting(ctx, "test.del", "v2"); err != nil {
		t.Fatal(err)
	}
	if err := h.deleteSetting(ctx, "test.del"); err != nil {
		t.Fatal(err)
	}

	// 2. Users, sessions, profiles, roles, role_permissions, password_resets, api_tokens, audit_log
	admin, _, _, err := h.auth.Setup(ctx, h.auth.SetupToken(), "admin", "AdminPass123!")
	if err != nil {
		t.Fatal(err)
	}
	admin.Permissions = []string{auth.PermServersRead, auth.PermTokensCreate}
	u2, err := h.auth.CreateUser(ctx, admin, "alice", "AlicePass123!", auth.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.auth.CreateRole(ctx, admin, "ops", "Operations", []string{auth.PermServersRead}); err != nil {
		t.Fatal(err)
	}
	newRoleName := auth.Role("ops-team")
	newRoleDesc := "Ops Team"
	newRolePerms := []string{auth.PermServersRead, auth.PermServersManage}
	if _, err := h.auth.UpdateRole(ctx, admin, "ops", auth.RoleChange{
		Name: &newRoleName, Description: &newRoleDesc, Permissions: &newRolePerms,
	}); err != nil {
		t.Fatal(err)
	}
	if u2, err = h.auth.UpdateUser(ctx, admin, u2.Username, auth.UserChange{Role: &newRoleName}); err != nil {
		t.Fatal(err)
	}
	fn, ln, em := "Alice", "Smith", "alice@example.com"
	if _, err := h.auth.UpdateProfile(ctx, u2, u2, auth.ProfileChange{FirstName: &fn, LastName: &ln, Email: &em}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.auth.CreateReset(ctx, admin, u2.Username); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.auth.CreateToken(ctx, admin, auth.TokenRequest{
		Name: "ci-token", Note: "note", Permissions: []string{auth.PermServersRead},
	}); err != nil {
		t.Fatal(err)
	}

	// 3. Dashboard layouts & terminal quick commands
	if err := h.SetLayout(ctx, admin.ID, json.RawMessage(`{"cards":["cpu"]}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.SetQuickCommands(ctx, admin.ID, []QuickCommand{
		{ID: "qc1", Name: "Uptime", Steps: []QuickStep{{Command: "uptime"}}, StopOnError: true, ReportResult: true},
	}); err != nil {
		t.Fatal(err)
	}

	// 4. Notify channels
	ch, err := h.notifyStore.Create(ctx, notify.Channel{
		Name:     "ops-webhook",
		Kind:     notify.KindWebhook,
		Enabled:  true,
		Events:   []string{notify.EventAlerts},
		Language: "en",
		Webhook:  &notify.WebhookConfig{URL: "https://example.invalid/hook", Secret: "s3cr3t-signing-key-123456"},
	}, admin.Username)
	if err != nil {
		t.Fatal(err)
	}
	ch.Name = "ops-webhook-2"
	if err := h.notifyStore.Update(ctx, ch, admin.Username); err != nil {
		t.Fatal(err)
	}

	// 5. Fleet: enrollment_tokens, agents, node_ssh, agent_inventory, smart, disks
	_, _, err = h.fleet.CreateToken(ctx, admin.Username, "tmp-tok", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := h.fleet.PendingTokens(ctx)
	if err != nil || len(pending) == 0 {
		t.Fatalf("PendingTokens: len=%d err=%v", len(pending), err)
	}
	if err := h.fleet.RevokeToken(ctx, admin.Username, pending[0].ID); err != nil {
		t.Fatal(err)
	}
	creds1 := enrollNew(t, h, "node-1")
	creds2 := enrollNew(t, h, "node-2")

	if err := h.fleet.Seen(ctx, creds1.AgentID, "0.9.0", "node-1.local", "Ubuntu 24.04", now); err != nil {
		t.Fatal(err)
	}
	if err := h.fleet.Rename(ctx, admin.Username, creds1.AgentID, "web-01"); err != nil {
		t.Fatal(err)
	}

	if err := h.nodessh.Save(ctx, creds1.AgentID, nodessh.Checked{
		Username: "root", PublicKey: "ssh-ed25519 AAAA", PrivateKey: []byte("priv"), HostKey: "ssh-ed25519 BBBB", Port: 22,
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.nodessh.SetState(ctx, creds1.AgentID, nodessh.StateOff); err != nil {
		t.Fatal(err)
	}

	if err := h.storeInventory(ctx, creds1.AgentID, &agentv1.InventorySnapshot{
		InventoryVersion: 1,
		Fingerprint:      "fp-1",
		Trigger:          "start",
	}, now); err != nil {
		t.Fatal(err)
	}

	if err := h.recordSmart(ctx, creds1.AgentID, &agentv1.SmartReport{
		SmartVersion: 1,
		State:        "ok",
		Disks: []*agentv1.SmartDisk{{
			Disk:   &agentv1.PhysicalDisk{Device: "/dev/sda", Serial: "SER-1", Model: "ModelX", SizeBytes: 1 << 30},
			Status: "ok", Verdict: "passed", Protocol: "ata",
		}},
	}, now); err != nil {
		t.Fatal(err)
	}

	// Disks: first seen on node-1, then moved to node-2.
	pd := []*agentv1.PhysicalDisk{{Device: "/dev/sda", Serial: "SER-1", Model: "ModelX", SizeBytes: 1 << 30}}
	if err := h.recordDisks(ctx, creds1.AgentID, pd, now); err != nil {
		t.Fatal(err)
	}
	if err := h.recordDisks(ctx, creds2.AgentID, pd, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	// App tokens (#1103): issue, replace, revoke, and the ones that go with a
	// revoked or forgotten node.
	for _, k := range [][2]string{{"ntfy", creds1.AgentID}, {"radarr", creds1.AgentID}, {"ntfy", creds2.AgentID}, {"radarr", creds2.AgentID}} {
		if _, err := h.appTokens.Issue(ctx, k[0], k[1]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.appTokens.Issue(ctx, "ntfy", creds2.AgentID); err != nil {
		t.Fatal(err)
	}
	if err := h.appTokens.Revoke(ctx, "radarr", creds2.AgentID); err != nil {
		t.Fatal(err)
	}

	// Revoke & forget node-1
	if err := h.fleet.Revoke(ctx, admin.Username, creds1.AgentID); err != nil {
		t.Fatal(err)
	}
	if err := h.ForgetAgent(ctx, admin.Username, creds1.AgentID, "web-01"); err != nil {
		t.Fatal(err)
	}

	// 6. Automations: create, update, delete (#1167)
	def := automation.Definition{
		Version: 1, ID: "auto-1", Name: "n", Node: "all",
		Trigger:   automation.Trigger{Kind: "schedule.daily", Param: "03:00"},
		Condition: automation.Condition{Kind: "always"},
		Actions:   []automation.Action{{Kind: "notify", Detail: "d"}},
	}
	for _, id := range []string{"auto-1", "auto-2"} {
		def.ID = id
		if _, err := h.automations.Create(ctx, admin.Username, def); err != nil {
			t.Fatal(err)
		}
	}
	def.Name = "renamed"
	if _, _, err := h.automations.Update(ctx, admin.Username, def); err != nil {
		t.Fatal(err)
	}
	if err := h.automations.Delete(ctx, "auto-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.automations.SetEnabled(ctx, "auto-2", true); err != nil {
		t.Fatal(err)
	}
	if _, err := h.automations.ClaimScheduleSlot(ctx, "auto-2", "2026-12-24"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.automations.RecordRun(ctx, automation.Run{
		AutomationID: "auto-2", Version: 1, Owner: admin.Username,
		TriggerKind: "schedule.daily", Outcome: automation.OutcomeOK,
	}); err != nil {
		t.Fatal(err)
	}

	// Apply all recorded log entries to dst and verify checksums match.
	var afterSeq int64
	for {
		entries, err := storage.ReadReplicationLog(ctx, h.db, afterSeq, 500)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) == 0 {
			break
		}
		if err := storage.ApplyReplicationEntries(ctx, dst, entries); err != nil {
			t.Fatalf("apply entries: %v", err)
		}
		afterSeq = entries[len(entries)-1].Seq
	}

	var left int
	if err := dst.QueryRowContext(ctx, `SELECT COUNT(*) FROM app_tokens`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 2 {
		t.Errorf("app_tokens on the replica = %d rows, want the 2 of node-2", left)
	}

	typ := storage.TypeSQLite
	if storagetest.Postgres() {
		typ = storage.TypePostgres
	}
	srcSums, err := storage.ReplicatedTableSums(ctx, h.db, typ)
	if err != nil {
		t.Fatal(err)
	}
	dstSums, err := storage.ReplicatedTableSums(ctx, dst, typ)
	if err != nil {
		t.Fatal(err)
	}
	if len(srcSums) != len(dstSums) {
		t.Fatalf("table count mismatch: src=%d dst=%d", len(srcSums), len(dstSums))
	}
	for i := range srcSums {
		if err := storage.SameSum(srcSums[i], dstSums[i]); err != nil {
			t.Errorf("table %s mismatch: %v", srcSums[i].Name, err)
		}
	}
}
