package hub

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/agent"
	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/fleet"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/managers"
)

func forgetBody(name string) map[string]string { return map[string]string{"confirm_name": name} }

func apiCode(t *testing.T, body []byte) string {
	t.Helper()
	var b struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(body, &b)
	return b.Code
}

func count(t *testing.T, h *Hub, query string, args ...any) int {
	t.Helper()
	var n int
	if err := h.db.QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Only a revoked server can be forgotten, only with its name typed, and only by
// who may manage servers (#652, SEC-4, SEC-10).
func TestForgetNeedsARevokedServerAndItsTypedName(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	path := "/api/agents/" + creds.AgentID + "/forget"

	if rec := admin.do("POST", path, forgetBody("web1")); rec.Code != http.StatusConflict || apiCode(t, rec.Body.Bytes()) != codeAgentNotRevoked {
		t.Fatalf("a server that is not revoked: status = %d, body = %s", rec.Code, rec.Body)
	}
	if rec := admin.do("DELETE", "/api/agents/"+creds.AgentID, struct{}{}); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Code, rec.Body)
	}
	for _, typed := range []string{"", "  ", "web2", creds.AgentID} {
		if rec := admin.do("POST", path, forgetBody(typed)); rec.Code != http.StatusBadRequest || apiCode(t, rec.Body.Bytes()) != codeForgetName {
			t.Errorf("typed %q: status = %d, body = %s", typed, rec.Code, rec.Body)
		}
	}
	// A client that sends no confirmation at all (an old script) is refused the
	// same way, and nothing is forgotten.
	if rec := admin.do("POST", path, struct{}{}); rec.Code != http.StatusBadRequest {
		t.Errorf("no confirmation: status = %d, want 400", rec.Code)
	}
	if rec := admin.do("POST", path, map[string]string{"confirm_name": "web1", "extra": "x"}); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown field: status = %d, want 400", rec.Code)
	}
	if rec := admin.do("POST", "/api/agents/agent-nope/forget", forgetBody("x")); rec.Code != http.StatusNotFound {
		t.Errorf("unknown server: status = %d, want 404", rec.Code)
	}
	if rec := admin.do("POST", "/api/agents/"+BuiltinAgentID+"/forget", forgetBody("local")); rec.Code != http.StatusNotFound {
		t.Errorf("the hub's own agent: status = %d, want 404", rec.Code)
	}
	if n := count(t, h, `SELECT COUNT(*) FROM agents WHERE id = ?`, creds.AgentID); n != 1 {
		t.Fatalf("the refusals changed the registry: %d rows", n)
	}

	// The name, as the page shows it, in any case.
	if rec := admin.do("POST", path, forgetBody(" WEB1 ")); rec.Code != http.StatusNoContent {
		t.Fatalf("forget: status = %d, body = %s", rec.Code, rec.Body)
	}
	if rec := admin.do("POST", path, forgetBody("web1")); rec.Code != http.StatusNotFound {
		t.Errorf("forgetting twice: status = %d, want 404", rec.Code)
	}
	if list, _ := h.fleet.Agents(context.Background()); len(list) != 0 {
		t.Fatalf("registry = %+v", list)
	}
}

func TestForgetNeedsServersForgetPermission(t *testing.T) {
	t.Parallel()
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator} {
		t.Run(string(role), func(t *testing.T) {
			h := startRemoteHub(t)
			user := newAPI(t, h, role)
			if rec := user.do("POST", "/api/agents/anything/forget", forgetBody("x")); rec.Code != http.StatusForbidden || apiCode(t, rec.Body.Bytes()) == auth.ReauthRequiredCode {
				t.Errorf("%s: status = %d, body = %s", role, rec.Code, rec.Body)
			}
		})
	}
}

func TestForgetNeedsARecentProofOfThePassword(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	if rec := admin.do("DELETE", "/api/agents/"+creds.AgentID, struct{}{}); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Code, rec.Body)
	}
	if _, err := h.db.ExecContext(context.Background(), `UPDATE sessions SET reauth_at = NULL`); err != nil {
		t.Fatal(err)
	}
	rec := admin.do("POST", "/api/agents/"+creds.AgentID+"/forget", forgetBody("web1"))
	if rec.Code != http.StatusForbidden || apiCode(t, rec.Body.Bytes()) != auth.ReauthRequiredCode {
		t.Fatalf("without a proof: status = %d, body = %s", rec.Code, rec.Body)
	}
	if n := count(t, h, `SELECT COUNT(*) FROM agents`); n != 1 {
		t.Fatalf("the server was forgotten without a proof")
	}
	if rec := admin.do("POST", "/api/account/reauth", map[string]string{"password": "correct horse battery"}); rec.Code != http.StatusOK {
		t.Fatal(rec.Code, rec.Body)
	}
	if rec := admin.do("POST", "/api/agents/"+creds.AgentID+"/forget", forgetBody("web1")); rec.Code != http.StatusNoContent {
		t.Fatalf("with a proof: status = %d, body = %s", rec.Code, rec.Body)
	}
}

// What the server owned goes, what is only about a disk stays and is detached
// (#652, #148). The audit entries that name the server are not touched, and the
// forget is itself audited, with no name.
func TestForgetDeletesTheServerAndDetachesItsDisks(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	ctx := context.Background()
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	other := enrollNew(t, h, "web2")
	id, otherID := creds.AgentID, other.AgentID
	detached := fleet.DetachedID(id)
	if !strings.HasPrefix(detached, "forgotten-") || strings.Contains(detached, id) || fleet.DetachedID(id) != detached || fleet.DetachedID(otherID) == detached {
		t.Fatalf("detached id = %q", detached)
	}

	t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	// web1 has two identifiable disks and one that cannot be identified;
	// web2 has one of its own. ZA1 moves from web1 to web2 before the forget,
	// ZA2 after.
	noID := &agentv1.PhysicalDisk{Device: "vda", Transport: "virtio", Virtual: true}
	recordDisks(t, h, id, t0, sata("sda", "ZA1"), sata("sdb", "ZA2"), noID)
	recordDisks(t, h, otherID, t0, sata("sda", "ZB1"))
	recordDisks(t, h, id, t0.Add(time.Minute), sata("sdb", "ZA2"), noID)
	recordDisks(t, h, otherID, t0.Add(2*time.Minute), sata("sda", "ZB1"), sata("sdc", "ZA1"))
	if n := count(t, h, `SELECT COUNT(*) FROM disk_moves WHERE from_agent = ?`, id); n != 1 {
		t.Fatalf("moves out of web1 before = %d", n)
	}
	for _, q := range []struct{ sql string }{
		{`INSERT INTO disk_usage_agents (agent_id, usage_version, reported_at) VALUES ('` + id + `', 1, 1)`},
		{`INSERT INTO disk_usage_agents (agent_id, usage_version, reported_at) VALUES ('` + otherID + `', 1, 1)`},
		{`INSERT INTO metric_buckets (agent_id, tier, start, samples, load1, mem_used, mem_total, swap_used, swap_total) VALUES ('` + id + `', 1, 60, 1, 0, 1, 2, 0, 0)`},
		{`INSERT INTO metric_buckets (agent_id, tier, start, samples, load1, mem_used, mem_total, swap_used, swap_total) VALUES ('` + otherID + `', 1, 60, 1, 0, 1, 2, 0, 0)`},
		{`INSERT INTO alerts (condition, subject, subject_name, agent_id, state, severity, opened_at, updated_at, last_notified_at) VALUES ('agent_offline', 'agent:` + id + `', 'web1', '` + id + `', 'resolved', 'warning', 'x', 'x', 'x')`},
		{`INSERT INTO alerts (condition, subject, subject_name, agent_id, state, severity, opened_at, updated_at, last_notified_at) VALUES ('agent_offline', 'agent:` + otherID + `', 'web2', '` + otherID + `', 'resolved', 'warning', 'x', 'x', 'x')`},
		{`INSERT INTO settings (key, value) VALUES ('` + settingAppsUpdatePolicy + `', '{"` + id + `/ntfy":true,"` + otherID + `/ntfy":false}')`},
	} {
		if _, err := h.db.ExecContext(ctx, q.sql); err != nil {
			t.Fatalf("%s: %v", q.sql, err)
		}
	}
	for _, a := range []string{id, otherID} {
		if _, err := h.agents.protection.Set(ctx, a, []managers.Report{{Manager: "malware", State: managers.StateAbsent}}, t0); err != nil {
			t.Fatal(err)
		}
	}
	diskKeys := map[string]string{}
	for _, a := range []string{id, otherID} {
		ds, _ := h.AgentDisks(ctx, a)
		for _, d := range ds {
			diskKeys[d.Serial+d.Device] = d.Key
		}
	}
	slotKey := "slot:" + id + ":vda"
	if n := count(t, h, `SELECT COUNT(*) FROM disks WHERE identity_key = ?`, slotKey); n != 1 {
		t.Fatalf("the disk without an identifier is not tracked as %s", slotKey)
	}
	auditBefore, _ := h.auth.AuditFiltered(ctx, auth.AuditFilter{}, 500)

	if rec := admin.do("DELETE", "/api/agents/"+id, struct{}{}); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Code, rec.Body)
	}
	if rec := admin.do("POST", "/api/agents/"+id+"/forget", forgetBody("web1")); rec.Code != http.StatusNoContent {
		t.Fatalf("forget: status = %d, body = %s", rec.Code, rec.Body)
	}

	// The record and what only made sense with it.
	for _, q := range []string{
		`SELECT COUNT(*) FROM agents WHERE id = ?`,
		`SELECT COUNT(*) FROM protection_states WHERE node_id = ?`,
		`SELECT COUNT(*) FROM disk_usage_agents WHERE agent_id = ?`,
		`SELECT COUNT(*) FROM metric_buckets WHERE agent_id = ?`,
		`SELECT COUNT(*) FROM alerts WHERE agent_id = ?`,
		`SELECT COUNT(*) FROM disks WHERE agent_id = ?`,
		`SELECT COUNT(*) FROM disk_events WHERE agent_id = ? OR from_agent = ? OR to_agent = ?`,
		`SELECT COUNT(*) FROM disk_moves WHERE from_agent = ? OR to_agent = ?`,
	} {
		args := make([]any, strings.Count(q, "?"))
		for i := range args {
			args[i] = id
		}
		if n := count(t, h, q, args...); n != 0 {
			t.Errorf("%s: %d rows still name the server", q, n)
		}
	}
	// The disk that cannot be identified went with the server.
	if n := count(t, h, `SELECT COUNT(*) FROM disks WHERE identity_key LIKE 'slot:' || ? || ':%'`, id); n != 0 {
		t.Errorf("%d disks without an identity still name the server", n)
	}
	// The other server is untouched.
	for _, q := range []string{
		`SELECT COUNT(*) FROM agents WHERE id = ?`,
		`SELECT COUNT(*) FROM protection_states WHERE node_id = ?`,
		`SELECT COUNT(*) FROM disk_usage_agents WHERE agent_id = ?`,
		`SELECT COUNT(*) FROM metric_buckets WHERE agent_id = ?`,
		`SELECT COUNT(*) FROM alerts WHERE agent_id = ?`,
	} {
		if n := count(t, h, q, otherID); n != 1 {
			t.Errorf("%s for the other server: %d, want 1", q, n)
		}
	}
	if n := count(t, h, `SELECT COUNT(*) FROM disks WHERE agent_id = ?`, otherID); n != 2 {
		t.Errorf("disks of the other server = %d, want 2", n)
	}
	// The apps policy loses the key of the forgotten server only.
	var policy string
	_ = h.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, settingAppsUpdatePolicy).Scan(&policy)
	if strings.Contains(policy, id) || !strings.Contains(policy, otherID+"/ntfy") {
		t.Errorf("apps update policy = %s", policy)
	}

	// The disk history is kept: a disk that moved is still explained.
	moves, err := h.DiskMoves(ctx, 10)
	if err != nil || len(moves) != 1 {
		t.Fatalf("moves = %v, %v", moves, err)
	}
	if m := moves[0]; m.Key != diskKeys["ZA1sdc"] || m.From != detached || m.To != otherID || m.Serial != "ZA1" {
		t.Errorf("move = %+v, want from %s to %s", m, detached, otherID)
	}
	var gone []struct{ key, agent string }
	rows, err := h.db.QueryContext(ctx, `SELECT identity_key, agent_id FROM disks WHERE agent_id = ?`, detached)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var k, a string
		_ = rows.Scan(&k, &a)
		gone = append(gone, struct{ key, agent string }{k, a})
	}
	_ = rows.Close()
	if len(gone) != 1 || gone[0].key != diskKeys["ZA2sdb"] {
		t.Fatalf("disks detached = %+v, want only ZA2", gone)
	}
	if n := count(t, h, `SELECT COUNT(*) FROM disks WHERE agent_id = ? AND present = 1`, detached); n != 0 {
		t.Error("a disk of a forgotten server is still shown as present")
	}
	if n := count(t, h, `SELECT COUNT(*) FROM disk_metadata WHERE identity_key = ? AND status = 'not_seen'`, diskKeys["ZA2sdb"]); n != 1 {
		t.Error("the disk of the forgotten server is not marked as not seen")
	}
	if n := count(t, h, `SELECT COUNT(*) FROM disk_events WHERE identity_key = ? AND agent_id = ? AND event = 'not_seen'`, diskKeys["ZA2sdb"], detached); n != 1 {
		t.Error("no not_seen event for the disk of the forgotten server")
	}
	// ZA2 is put in web2 later: the move out of the forgotten server is
	// recorded, with the detached id.
	recordDisks(t, h, otherID, t0.Add(time.Hour), sata("sda", "ZB1"), sata("sdc", "ZA1"), sata("sdd", "ZA2"))
	if n := count(t, h, `SELECT COUNT(*) FROM disk_moves WHERE from_agent = ? AND to_agent = ?`, detached, otherID); n != 2 {
		t.Errorf("moves out of the forgotten server = %d, want 2 (the one before and the one after)", n)
	}

	// The audit log: nothing rewritten, one entry for the forget, no name.
	auditAfter, _ := h.auth.AuditFiltered(ctx, auth.AuditFilter{}, 500)
	text := auditText(auditAfter)
	forgotten, _ := h.auth.AuditFiltered(ctx, auth.AuditFilter{Events: []string{fleet.EventAgentForgotten}}, 10)
	if len(forgotten) != 1 || forgotten[0].Target != id || forgotten[0].Actor != "admin" || strings.Contains(forgotten[0].Detail, "web1") {
		t.Errorf("forget entries = %+v", forgotten)
	}
	if len(auditAfter) != len(auditBefore)+2 {
		t.Errorf("the audit log has %d entries, want %d: the revoke and the forget are new, nothing else", len(auditAfter), len(auditBefore)+2)
	}
	for _, e := range auditBefore {
		if !strings.Contains(text, e.Event+" "+e.Actor+" "+e.Target) {
			t.Errorf("the audit entry %s %s was rewritten or removed", e.Event, e.Target)
		}
	}
	for _, want := range []string{fleet.EventAgentEnrolled, fleet.EventAgentRevoked} {
		if !strings.Contains(text, want) {
			t.Errorf("the audit log lost %s", want)
		}
	}
}

func auditText(entries []auth.AuditEntry) string {
	var b strings.Builder
	for _, e := range entries {
		b.WriteString(e.Event + " " + e.Actor + " " + e.Target + " " + e.Detail + "\n")
	}
	return b.String()
}

// A forgotten server's agent is refused like a revoked one, and its name can be
// enrolled again: the list shows the new server only (#652).
func TestAForgottenServerIsRefusedAndTheSameNameCanBeEnrolledAgain(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	old := enrollNew(t, h, "web1")
	stop, result := runAgent(t, h, old)
	waitFor(t, "the agent to connect", func() bool { return len(h.Agents()) == 1 })

	if rec := admin.do("DELETE", "/api/agents/"+old.AgentID, struct{}{}); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Code, rec.Body)
	}
	var rejected *agent.RejectedError
	select {
	case err := <-result:
		if !errors.As(err, &rejected) {
			t.Fatalf("Run returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the revoked agent kept running")
	}
	if rec := admin.do("POST", "/api/agents/"+old.AgentID+"/forget", forgetBody("web1")); rec.Code != http.StatusNoContent {
		t.Fatalf("forget: %d %s", rec.Code, rec.Body)
	}
	stop()

	// The old agent, still holding its credentials, is not let in.
	_, result = runAgent(t, h, old)
	select {
	case err := <-result:
		if !errors.As(err, &rejected) {
			t.Fatalf("the forgotten agent: Run returned %v, want a RejectedError", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a forgotten agent was accepted")
	}

	fresh := enrollNew(t, h, "web1")
	if fresh.AgentID == old.AgentID {
		t.Fatal("the new server got the id of the forgotten one")
	}
	rec := admin.do("GET", "/api/agents?all=true", nil)
	var list []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != fresh.AgentID || list[0].Name != "web1" || list[0].Status == "revoked" {
		t.Fatalf("GET /api/agents?all=true = %s", rec.Body)
	}
}

// A revoked server that is not forgotten stays archived: the default (#652).
func TestARevokedServerStaysInTheListUntilItIsForgotten(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	if rec := admin.do("DELETE", "/api/agents/"+creds.AgentID, struct{}{}); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Code, rec.Body)
	}
	rec := admin.do("GET", "/api/agents?all=true", nil)
	if !strings.Contains(rec.Body.String(), `"status":"revoked"`) || !strings.Contains(rec.Body.String(), creds.AgentID) {
		t.Fatalf("the revoked server is not listed: %s", rec.Body)
	}
}

// A refusal is audited (SEC-4), with no typed text (SEC-12).
func TestAForgetThatIsRefusedIsAudited(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	admin.do("POST", "/api/agents/"+creds.AgentID+"/forget", forgetBody("a secret typed here"))
	admin.do("DELETE", "/api/agents/"+creds.AgentID, struct{}{})
	admin.do("POST", "/api/agents/"+creds.AgentID+"/forget", forgetBody("not the name, a secret"))
	entries, _ := h.auth.AuditFiltered(context.Background(), auth.AuditFilter{Events: []string{fleet.EventAgentForgetFailed}}, 10)
	if len(entries) != 2 {
		t.Fatalf("refusals audited = %d, want 2", len(entries))
	}
	for _, e := range entries {
		if strings.Contains(e.Detail+e.Target, "secret") || e.Target != creds.AgentID {
			t.Errorf("entry = %+v", e)
		}
	}
}
