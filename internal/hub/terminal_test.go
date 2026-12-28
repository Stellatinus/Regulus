package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/config"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/nodessh/nodesshtest"
)

// keyMarkers are pieces of the private key that must never be seen anywhere
// but in the stored, encrypted row.
func (r *termRig) keyMarkers() []string {
	body := strings.TrimSpace(string(r.user.PrivatePEM))
	lines := strings.Split(body, "\n")
	marks := []string{"PRIVATE KEY"}
	for _, l := range lines[1 : len(lines)-1] {
		if len(l) >= 20 {
			marks = append(marks, l[:20])
		}
	}
	return marks
}

func (r *termRig) assertNoKeyAnywhere() {
	r.t.Helper()
	marks := r.keyMarkers()
	check := func(where, text string) {
		for _, m := range marks {
			if strings.Contains(text, m) {
				r.t.Errorf("%s holds key material %q", where, m)
			}
		}
	}
	check("what the clients received", r.seenText())
	check("the log", r.logs.String())
	all, _ := r.h.auth.Audit(context.Background(), 500)
	b, _ := json.Marshal(all)
	check("the audit log", string(b))
	var raw string
	if err := r.h.db.QueryRow(`SELECT private_key_enc FROM node_ssh WHERE agent_id = ?`, r.id).Scan(&raw); err == nil {
		check("the stored row", raw)
	}
}

func TestTerminalEndToEnd(t *testing.T) {
	r := newTermRig(t, true)

	// The state, without any key.
	rec := r.admin.doLocal("GET", "/api/agents/"+r.id+"/ssh", nil)
	r.remember(rec.Body.Bytes())
	var st struct {
		State    string `json:"state"`
		Username string `json:"username"`
		Since    string `json:"since"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || rec.Code != http.StatusOK || st.State != "on" || st.Username != "regulus-ssh" || st.Since == "" {
		t.Fatalf("GET ssh: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "key") {
		t.Errorf("the state mentions a key: %s", rec.Body)
	}
	if e := r.waitAudit(auth.EventNodeSSHEnabled); e.Target != r.id || e.Code != auth.CodeNodeSSHEnabled {
		t.Errorf("node_ssh_enabled = %+v", e)
	}

	c := r.open(r.admin, 100, 30)
	c.waitFor("ready")
	if cols, rows, term := r.sshd.Size(); cols != 100 || rows != 30 || term != "xterm-256color" {
		t.Errorf("pty = %dx%d %q", cols, rows, term)
	}
	c.typeText("hello\r")
	c.waitFor("echo:hello")

	// A big output arrives whole, in frames of at most 32 KiB.
	c.typeText("big\r")
	c.waitFor("big done")

	c.resize(132, 43)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if cols, rows, _ := r.sshd.Size(); cols == 132 && rows == 43 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the resize did not reach the node")
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.typeText("size\r")
	c.waitFor("size 132x43")

	// A live session is in the registry.
	if n := r.h.term.count(); n != 1 {
		t.Errorf("live sessions = %d", n)
	}
	c.typeText("exit\r")
	if reason := c.readClosed(); reason != closeShellExit {
		t.Errorf("reason = %q, want %q", reason, closeShellExit)
	}
	waitFor(t, "the session to leave the registry", func() bool { return r.h.term.count() == 0 })

	opened := r.waitAudit(auth.EventTerminalOpened)
	if opened.Target != r.id || opened.Actor != "admin" {
		t.Errorf("terminal_opened = %+v", opened)
	}
	closed := r.waitAudit(auth.EventTerminalClosed)
	if closed.Args["reason"] != closeShellExit || closed.Args["bytes_in"] == "" || closed.Args["bytes_in"] == "0" || closed.Args["bytes_out"] == "0" || closed.Args["seconds"] == "" {
		t.Errorf("terminal_closed = %+v", closed)
	}
	// What was typed and shown is nowhere in the audit log.
	all, _ := json.Marshal(r.auditEvents(auth.EventTerminalClosed))
	if strings.Contains(string(all), "hello") {
		t.Error("the audit log holds what was typed")
	}
	// The hub never forwarded or requested anything else.
	for _, req := range r.sshd.Requests() {
		switch req {
		case "pty-req", "shell", "window-change", "exit-status":
		default:
			t.Errorf("the hub asked the node for %q", req)
		}
	}
	r.assertNoKeyAnywhere()
}

func TestTerminalOnTheBuiltInAgent(t *testing.T) {
	// The hub's own server has no certificate: it reaches the hub over the
	// in-process transport, and may claim only the tunnels issued to it.
	cfg := config.Default()
	cfg.BuiltinAgent = false
	h := startHubWithConfig(t, cfg)
	admin := newAPI(t, h, auth.RoleAdmin)

	r := &termRig{t: t, h: h, admin: admin, id: BuiltinAgentID, logs: &syncBuffer{}}
	r.srv = httptest.NewServer(admin.handler)
	t.Cleanup(r.srv.Close)
	r.user, r.host = nodesshtest.NewKeyPair(t), nodesshtest.NewKeyPair(t)
	r.sshd = nodesshtest.New(r.host.Signer, "regulus-ssh", r.user.Signer.PublicKey())
	addr := startSSHD(t, r.sshd)
	conn, err := h.AgentConn()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	r.node = startFakeNode(t, conn, BuiltinAgentID, addr)
	waitFor(t, "the built-in agent", func() bool { return h.agents.connected(BuiltinAgentID) })
	h.agents.sshGap.Store(0)
	r.enroll(r.host)

	c := r.open(admin, 80, 24)
	c.waitFor("ready")
	c.typeText("hi\r")
	c.waitFor("echo:hi")
	c.typeText("exit\r")
	if reason := c.readClosed(); reason != closeShellExit {
		t.Errorf("reason = %q", reason)
	}
}

func TestTheStateOfANode(t *testing.T) {
	r := newTermRig(t, false)
	// An agent that sends no SSH state is too old.
	r.node.setAccess(nil)
	r.waitState(SSHUnsupported)
	// A node that is off.
	r.node.setAccess(&agentv1.SshAccess{Enabled: false})
	r.waitState(SSHOff)
	// A node that says it is on, with no key at the hub yet.
	r.node.setAccess(&agentv1.SshAccess{Enabled: true, Username: "regulus-ssh"})
	r.waitState(SSHKeyMissing)
	// After the handover it is on.
	r.enroll(r.host)
	if r.state() != SSHOn {
		t.Fatalf("state = %s", r.state())
	}
	// An unknown node.
	rec := r.admin.doLocal("GET", "/api/agents/agent-nope/ssh", nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("unknown node: %d %s", rec.Code, rec.Body)
	}
	// A viewer may read the state (servers.read), and sees no key.
	viewer := r.secondUser("viewer1", auth.RoleViewer)
	if rec := viewer.doLocal("GET", "/api/agents/"+r.id+"/ssh", nil); rec.Code != http.StatusOK {
		t.Errorf("viewer: %d %s", rec.Code, rec.Body)
	}
}

func TestTicketsAreOneTimeExpireAndAreBound(t *testing.T) {
	r := newTermRig(t, true)

	// One time.
	tk := r.ticket(r.admin)
	c, _, err := r.dial(r.admin, tk, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	c.waitFor("ready")
	_, resp, err := r.dial(r.admin, tk, 80, 24)
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("a ticket worked twice: %v, %v", err, resp)
	}
	r.waitAuditDetail(auth.EventTerminalDenied, "ticket")

	// Not another user's: a second administrator cannot use the first one's.
	other := r.secondUser("boss2", auth.RoleAdmin)
	tk = r.ticket(r.admin)
	if _, resp, err := r.dial(other, tk, 80, 24); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Errorf("another user used the ticket: %v, %v", err, resp)
	}
	// ...and it is burnt: its owner cannot use it afterwards either.
	if _, resp, err := r.dial(r.admin, tk, 80, 24); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Errorf("a ticket survived a wrong use: %v, %v", err, resp)
	}

	// Not from another login session of the same user.
	tk = r.ticket(r.admin)
	_, session, _, err := r.h.auth.Login(context.Background(), "1.1.1.1", "admin", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	second := &api{t: t, handler: r.admin.handler, cookie: &http.Cookie{Name: auth.CookieName, Value: session}}
	if _, resp, err := r.dial(second, tk, 80, 24); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Errorf("another session used the ticket: %v, %v", err, resp)
	}

	// Not for another node.
	tk = r.ticket(r.admin)
	req, _ := http.NewRequest("GET", r.srv.URL+"/api/agents/"+BuiltinAgentID+"/terminal?ticket="+tk, nil)
	req.AddCookie(r.admin.cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("a ticket opened another node: %d", res.StatusCode)
	}

	// It expires.
	r.h.term.setLimits(func(l *terminalLimits) { l.TicketTTL = 30 * time.Millisecond })
	tk = r.ticket(r.admin)
	time.Sleep(80 * time.Millisecond)
	if _, resp, err := r.dial(r.admin, tk, 80, 24); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Errorf("an expired ticket worked: %v, %v", err, resp)
	}
	// No ticket, a made-up one.
	for _, bad := range []string{"", "nope"} {
		if _, resp, err := r.dial(r.admin, bad, 80, 24); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
			t.Errorf("ticket %q: %v, %v", bad, err, resp)
		}
	}
}

func (r *termRig) waitAuditDetail(event, detail string) {
	r.t.Helper()
	waitFor(r.t, "the audit event "+event+" "+detail, func() bool {
		for _, e := range r.auditEvents(event) {
			if e.Detail == detail {
				return true
			}
		}
		return false
	})
}

func TestTheTicketNeedsStepUpAndThePermission(t *testing.T) {
	r := newTermRig(t, true)
	path := "/api/agents/" + r.id + "/terminal/ticket"

	// Without a recent proof of the password.
	if _, err := r.h.db.ExecContext(context.Background(), `UPDATE sessions SET reauth_at = NULL`); err != nil {
		t.Fatal(err)
	}
	rec := r.admin.doLocal("POST", path, struct{}{})
	var body struct{ Code string }
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusForbidden || body.Code != auth.ReauthRequiredCode {
		t.Fatalf("without a proof: %d %s", rec.Code, rec.Body)
	}
	r.waitAuditDetail(auth.EventTerminalDenied, "step_up")
	if rec := r.admin.doLocal("POST", "/api/account/reauth", map[string]string{"password": "correct horse battery"}); rec.Code != http.StatusOK {
		t.Fatalf("reauth: %d %s", rec.Code, rec.Body)
	}
	if rec := r.admin.doLocal("POST", path, struct{}{}); rec.Code != http.StatusOK {
		t.Fatalf("with a proof: %d %s", rec.Code, rec.Body)
	}

	// Operator and viewer do not have terminal.open, not even to ask for a ticket.
	for _, role := range []auth.Role{auth.RoleOperator, auth.RoleViewer} {
		u := r.secondUser("u-"+string(role), role)
		if rec := u.doLocal("POST", path, struct{}{}); rec.Code != http.StatusForbidden {
			t.Errorf("%s: ticket status = %d", role, rec.Code)
		}
		if _, resp, err := r.dial(u, "x", 80, 24); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s: the WebSocket was not refused: %v, %v", role, err, resp)
		}
	}
	r.waitAuditDetail(auth.EventTerminalDenied, "permission")

	// A custom role can be given it.
	ctx := context.Background()
	admin, _ := r.h.auth.Users(ctx)
	var by auth.User
	for _, u := range admin {
		if u.Username == "admin" {
			by = u
		}
	}
	if _, err := r.h.auth.CreateRole(ctx, by, "shell", "", []string{auth.PermServersRead, auth.PermTerminalOpen}); err != nil {
		t.Fatal(err)
	}
	custom := r.secondUser("shelly", "shell")
	if rec := custom.doLocal("POST", path, struct{}{}); rec.Code != http.StatusOK {
		t.Errorf("custom role with terminal.open: %d %s", rec.Code, rec.Body)
	}
}

func TestTheTicketIsRefusedWhenTheStateIsNotOn(t *testing.T) {
	r := newTermRig(t, false)
	path := "/api/agents/" + r.id + "/terminal/ticket"
	cases := []struct {
		access *agentv1.SshAccess
		state  string
		code   string
	}{
		// First: the hub keeps the last report when a heartbeat carries none, so
		// "unsupported" is only seen before the node has reported anything.
		{nil, SSHUnsupported, codeTerminalUnsupported},
		{&agentv1.SshAccess{Enabled: false}, SSHOff, codeTerminalSSHOff},
		{&agentv1.SshAccess{Enabled: true}, SSHKeyMissing, codeTerminalKeyMissing},
	}
	for _, tc := range cases {
		r.node.setAccess(tc.access)
		r.waitState(tc.state)
		rec := r.admin.doLocal("POST", path, struct{}{})
		var body struct{ Code string }
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != http.StatusConflict || body.Code != tc.code {
			t.Errorf("%s: %d %s", tc.state, rec.Code, rec.Body)
		}
	}
	r.waitAuditDetail(auth.EventTerminalDenied, "ssh_off")

	// On, but the node is not connected.
	r.enroll(r.host)
	r.node.cancel()
	waitFor(t, "the node to leave", func() bool { return !r.h.agents.connected(r.id) })
	rec := r.admin.doLocal("POST", path, struct{}{})
	var body struct{ Code string }
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusConflict || body.Code != codeTerminalNodeOffline {
		t.Errorf("offline: %d %s", rec.Code, rec.Body)
	}
	if rec := r.admin.doLocal("GET", "/api/agents/"+r.id+"/ssh", nil); !strings.Contains(rec.Body.String(), `"on"`) {
		t.Errorf("a stored key of an offline node: %s", rec.Body)
	}
}

func TestAnotherHostKeyIsRefusedAndAudited(t *testing.T) {
	r := newTermRig(t, false)
	// The node handed over a host key that is not the one its sshd presents.
	r.enroll(nodesshtest.NewKeyPair(t))
	c := r.open(r.admin, 80, 24)
	if reason := c.readClosed(); reason != closeHostKey {
		t.Errorf("reason = %q, want %q", reason, closeHostKey)
	}
	r.waitAuditDetail(auth.EventTerminalDenied, "host_key_mismatch")
	if r.sshd.Logins() != 0 {
		t.Error("the hub logged in to a node with another host key")
	}
	if len(r.auditEvents(auth.EventTerminalOpened)) != 0 {
		t.Error("a refused session was recorded as opened")
	}
	waitFor(t, "the session to leave the registry", func() bool { return r.h.term.count() == 0 })
}

func TestPlainHTTPIsRefusedUnlessLoopback(t *testing.T) {
	r := newTermRig(t, true)
	path := "/api/agents/" + r.id + "/terminal/ticket"
	remote := "203.0.113.9:4000"

	rec := r.admin.doFrom(remote, false, "POST", path, struct{}{})
	var body struct{ Code string }
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusForbidden || body.Code != codeTerminalInsecure {
		t.Fatalf("ticket over plain HTTP: %d %s", rec.Code, rec.Body)
	}
	r.waitAuditDetail(auth.EventTerminalDenied, "insecure_transport")
	// The WebSocket route refuses too, before any upgrade.
	rec = r.admin.doFrom(remote, false, "GET", "/api/agents/"+r.id+"/terminal?ticket=x", nil)
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusForbidden || body.Code != codeTerminalInsecure {
		t.Errorf("WebSocket over plain HTTP: %d %s", rec.Code, rec.Body)
	}
	// Over TLS it is fine, from anywhere.
	if rec := r.admin.doFrom(remote, true, "POST", path, struct{}{}); rec.Code != http.StatusOK {
		t.Errorf("ticket over TLS: %d %s", rec.Code, rec.Body)
	}
	// An X-Forwarded-Proto from a client that is not a trusted proxy counts for nothing.
	req := httptest.NewRequest("POST", path, strings.NewReader("{}"))
	req.RemoteAddr = remote
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-Proto", "https")
	req.AddCookie(r.admin.cookie)
	out := httptest.NewRecorder()
	r.admin.handler.ServeHTTP(out, req)
	if out.Code != http.StatusForbidden {
		t.Errorf("a forged X-Forwarded-Proto was believed: %d", out.Code)
	}
}

// The SSH state tells the dashboard, before any click, that the terminal
// would be refused for this browser (#710).
func TestSSHStatusSaysWhenTheTerminalWouldBeRefusedAsPlainHTTP(t *testing.T) {
	r := newTermRig(t, true)
	path := "/api/agents/" + r.id + "/ssh"
	// The answer always carries the field, false too: a dashboard that does not
	// find it falls back to the page's own protocol and refuses a terminal that
	// the hub would open.
	insecure := func(remote string, tls bool) bool {
		t.Helper()
		rec := r.admin.doFrom(remote, tls, "GET", path, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("ssh state: %d %s", rec.Code, rec.Body)
		}
		var body struct {
			TerminalInsecure *bool `json:"terminal_insecure"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.TerminalInsecure == nil {
			t.Fatalf("the ssh state has no terminal_insecure: %s", rec.Body)
		}
		return *body.TerminalInsecure
	}
	remote := "203.0.113.9:4000"
	if !insecure(remote, false) {
		t.Error("plain HTTP from another machine was not flagged")
	}
	if insecure(remote, true) {
		t.Error("HTTPS was flagged")
	}
	if insecure("127.0.0.1:4000", false) {
		t.Error("the hub machine itself was flagged")
	}
	var admin auth.User
	if err := r.h.auth.SetTerminalOverHTTP(context.Background(), admin, true); err != nil {
		t.Fatal(err)
	}
	if insecure(remote, false) {
		t.Error("plain HTTP was flagged although an administrator allowed it")
	}
}

func TestPlainHTTPIsAllowedOnceAnAdministratorTurnsItOn(t *testing.T) {
	r := newTermRig(t, true)
	path := "/api/agents/" + r.id + "/terminal/ticket"
	remote := "203.0.113.9:4000"

	if rec := r.admin.doFrom(remote, false, "POST", path, struct{}{}); rec.Code != http.StatusForbidden {
		t.Fatalf("by default: %d %s", rec.Code, rec.Body)
	}
	var admin auth.User
	if err := r.h.auth.SetTerminalOverHTTP(context.Background(), admin, true); err != nil {
		t.Fatal(err)
	}
	if rec := r.admin.doFrom(remote, false, "POST", path, struct{}{}); rec.Code != http.StatusOK {
		t.Errorf("after turning it on: %d %s", rec.Code, rec.Body)
	}
	if err := r.h.auth.SetTerminalOverHTTP(context.Background(), admin, false); err != nil {
		t.Fatal(err)
	}
	if rec := r.admin.doFrom(remote, false, "POST", path, struct{}{}); rec.Code != http.StatusForbidden {
		t.Errorf("after turning it off again: %d %s", rec.Code, rec.Body)
	}
}

func TestTheNodeTurningItOffDeletesTheKeyAndEndsTheSessions(t *testing.T) {
	r := newTermRig(t, true)
	c := r.open(r.admin, 80, 24)
	c.waitFor("ready")

	r.node.setAccess(&agentv1.SshAccess{Enabled: false})
	if reason := c.readClosed(); reason != closeSSHDisabled {
		t.Errorf("reason = %q, want %q", reason, closeSSHDisabled)
	}
	r.waitState(SSHOff)
	if _, err := r.h.nodessh.Info(context.Background(), r.id); err == nil {
		t.Error("the key is still stored")
	}
	if e := r.waitAudit(auth.EventNodeSSHDisabled); e.Target != r.id {
		t.Errorf("node_ssh_disabled = %+v", e)
	}
	// Enrolling again brings it back.
	r.enroll(r.host)
}

func TestARevokedNodeLosesItsKeyAndItsTerminals(t *testing.T) {
	r := newTermRig(t, true)
	c := r.open(r.admin, 80, 24)
	c.waitFor("ready")
	if err := r.h.RevokeAgent(context.Background(), "admin", r.id); err != nil {
		t.Fatal(err)
	}
	if reason := c.readClosed(); reason != closeNodeRevoked {
		t.Errorf("reason = %q, want %q", reason, closeNodeRevoked)
	}
	if _, err := r.h.nodessh.Info(context.Background(), r.id); err == nil {
		t.Error("the key of a revoked node is still stored")
	}
}

func TestANodeThatDisconnectsEndsTheSession(t *testing.T) {
	r := newTermRig(t, true)
	c := r.open(r.admin, 80, 24)
	c.waitFor("ready")
	r.node.cancel()
	if reason := c.readClosed(); reason != closeNodeGone {
		t.Errorf("reason = %q, want %q", reason, closeNodeGone)
	}
}

func TestASessionEndsWhenTheUserIsDisabled(t *testing.T) {
	// The 30-second recheck is the backstop; the event itself must close it.
	old := sessionRecheck
	sessionRecheck = time.Hour
	t.Cleanup(func() { sessionRecheck = old })
	r := newTermRig(t, true)
	bob := r.secondUser("bob", auth.RoleAdmin)
	c := r.open(bob, 80, 24)
	c.waitFor("ready")
	ctx := context.Background()
	users, _ := r.h.auth.Users(ctx)
	var by auth.User
	for _, u := range users {
		if u.Username == "admin" {
			by = u
		}
	}
	disabled := true
	if _, err := r.h.auth.UpdateUser(ctx, by, "bob", auth.UserChange{Disabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	if reason := c.readClosed(); reason != closeSessionEnded {
		t.Errorf("reason = %q, want %q", reason, closeSessionEnded)
	}
}

func TestASessionEndsWhenTheRoleLosesThePermission(t *testing.T) {
	old := sessionRecheck
	sessionRecheck = time.Hour
	t.Cleanup(func() { sessionRecheck = old })
	r := newTermRig(t, true)
	ctx := context.Background()
	users, _ := r.h.auth.Users(ctx)
	var by auth.User
	for _, u := range users {
		if u.Username == "admin" {
			by = u
		}
	}
	if _, err := r.h.auth.CreateRole(ctx, by, "shell", "", []string{auth.PermServersRead, auth.PermTerminalOpen}); err != nil {
		t.Fatal(err)
	}
	u := r.secondUser("shelly", "shell")
	c := r.open(u, 80, 24)
	c.waitFor("ready")
	none := []string{auth.PermServersRead}
	if _, err := r.h.auth.UpdateRole(ctx, by, "shell", auth.RoleChange{Permissions: &none}); err != nil {
		t.Fatal(err)
	}
	if reason := c.readClosed(); reason != closeSessionEnded {
		t.Errorf("reason = %q, want %q", reason, closeSessionEnded)
	}
}

func TestASessionEndsWhenTheUserLogsOut(t *testing.T) {
	old := sessionRecheck
	sessionRecheck = time.Hour
	t.Cleanup(func() { sessionRecheck = old })
	r := newTermRig(t, true)
	c := r.open(r.admin, 80, 24)
	c.waitFor("ready")
	if err := r.h.auth.Logout(context.Background(), r.admin.cookie.Value); err != nil {
		t.Fatal(err)
	}
	if reason := c.readClosed(); reason != closeSessionEnded {
		t.Errorf("reason = %q, want %q", reason, closeSessionEnded)
	}
}

func TestIdleAndMaxDuration(t *testing.T) {
	r := newTermRig(t, true)
	r.h.term.setLimits(func(l *terminalLimits) { l.Idle = 300 * time.Millisecond })
	c := r.open(r.admin, 80, 24)
	c.waitFor("ready")
	if reason := c.readClosed(); reason != closeIdle {
		t.Errorf("reason = %q, want %q", reason, closeIdle)
	}

	// Typing keeps it alive past the idle time.
	r.h.term.setLimits(func(l *terminalLimits) { l.Idle = 400 * time.Millisecond })
	c = r.open(r.admin, 80, 24)
	c.waitFor("ready")
	for range 6 {
		c.typeText("x")
		time.Sleep(100 * time.Millisecond)
	}
	if n := r.h.term.count(); n != 1 {
		t.Errorf("a session that kept typing was closed (live = %d)", n)
	}
	_ = c.ws.Close(websocket.StatusNormalClosure, "")

	r.h.term.setLimits(func(l *terminalLimits) { l.Idle, l.MaxDuration = time.Hour, 300*time.Millisecond })
	c = r.open(r.admin, 80, 24)
	c.waitFor("ready")
	if reason := c.readClosed(); reason != closeMaxDuration {
		t.Errorf("reason = %q, want %q", reason, closeMaxDuration)
	}
}

func TestTheLimitsOfTerminals(t *testing.T) {
	r := newTermRig(t, true)
	setMax := func(user, node, total int) {
		r.h.term.setLimits(func(l *terminalLimits) { l.PerUser, l.PerNode, l.Total = user, node, total })
	}
	path := "/api/agents/" + r.id + "/terminal/ticket"
	refused := func(a *api, code string) {
		t.Helper()
		rec := a.doLocal("POST", path, struct{}{})
		var body struct{ Code string }
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != http.StatusTooManyRequests || body.Code != code || rec.Header().Get("Retry-After") == "" {
			t.Errorf("want %s: %d %s", code, rec.Code, rec.Body)
		}
	}

	// Per user.
	setMax(2, 10, 10)
	a, b := r.open(r.admin, 80, 24), r.open(r.admin, 80, 24)
	a.waitFor("ready")
	b.waitFor("ready")
	refused(r.admin, codeTerminalLimitUser)
	// The ticket was asked before the limit: a ticket made earlier does not get round it.
	setMax(10, 10, 10)
	tk := r.ticket(r.admin)
	setMax(2, 10, 10)
	if _, resp, err := r.dial(r.admin, tk, 80, 24); err == nil || resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("a ticket got round the user limit: %v, %v", err, resp)
	}
	// Closing one frees a place.
	_ = a.ws.Close(websocket.StatusNormalClosure, "")
	waitFor(t, "a place to be free", func() bool { return r.h.term.count() == 1 })
	c := r.open(r.admin, 80, 24)
	c.waitFor("ready")
	_ = b.ws.Close(websocket.StatusNormalClosure, "")
	_ = c.ws.Close(websocket.StatusNormalClosure, "")
	waitFor(t, "all closed", func() bool { return r.h.term.count() == 0 })

	// Per node, across users.
	setMax(10, 2, 10)
	other := r.secondUser("boss2", auth.RoleAdmin)
	r.open(r.admin, 80, 24).waitFor("ready")
	r.open(other, 80, 24).waitFor("ready")
	refused(r.admin, codeTerminalLimitNode)
	r.h.term.closeAll(closeHubShutdown)
	waitFor(t, "all closed", func() bool { return r.h.term.count() == 0 })

	// On the hub.
	setMax(10, 10, 1)
	r.open(r.admin, 80, 24).waitFor("ready")
	refused(other, codeTerminalLimitHub)
	r.waitAuditDetail(auth.EventTerminalDenied, "limit")
}

func TestAFrameOverTheLimitEndsTheSession(t *testing.T) {
	r := newTermRig(t, true)
	c := r.open(r.admin, 80, 24)
	c.waitFor("ready")
	big := make([]byte, terminalFrameMax+1)
	_ = c.ws.Write(c.ctx, websocket.MessageBinary, big)
	for {
		_, _, err := c.ws.Read(c.ctx)
		if err != nil {
			if websocket.CloseStatus(err) != websocket.StatusMessageTooBig {
				t.Errorf("close status = %v (%v)", websocket.CloseStatus(err), err)
			}
			break
		}
	}
	waitFor(t, "the session to end", func() bool { return r.h.term.count() == 0 })
	e := r.waitAudit(auth.EventTerminalClosed)
	if e.Args["reason"] != closeBadFrame {
		t.Errorf("closed = %+v", e)
	}
}

func TestEnrollmentIsOnlyForTheAgentInTheConnectionAndIsChecked(t *testing.T) {
	r := newTermRig(t, false)
	ctx := context.Background()
	r.node.setAccess(&agentv1.SshAccess{Enabled: true, Username: "regulus-ssh"})

	// Wrong account, wrong key pair: refused, nothing stored, nothing confirmed.
	bad := sshEnrollment(r.user, r.host, 22)
	bad.Username = "root"
	other := nodesshtest.NewKeyPair(t)
	mismatch := sshEnrollment(r.user, r.host, 22)
	mismatch.PublicKey = other.PublicLine
	for _, e := range []*agentv1.SshEnrolled{bad, mismatch} {
		r.node.send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_SshEnrolled{SshEnrolled: e}})
	}
	select {
	case pub := <-r.node.acks:
		t.Fatalf("a bad handover was confirmed: %s", pub)
	case <-time.After(300 * time.Millisecond):
	}
	if _, err := r.h.nodessh.Info(ctx, r.id); err == nil {
		t.Fatal("a bad handover was stored")
	}
	if len(r.auditEvents(auth.EventNodeSSHEnabled)) != 0 {
		t.Error("a bad handover was recorded as enabled")
	}

	// A good one is stored for this node only.
	r.enroll(r.host)
	rows := 0
	_ = r.h.db.QueryRow(`SELECT COUNT(*) FROM node_ssh`).Scan(&rows)
	if rows != 1 {
		t.Errorf("rows = %d", rows)
	}
	// A new enrollment replaces the key.
	first, _ := r.h.nodessh.Get(ctx, r.id)
	r.user = nodesshtest.NewKeyPair(t)
	r.sshd = nodesshtest.New(r.host.Signer, "regulus-ssh", r.user.Signer.PublicKey())
	r.node.sshAddr = startSSHD(t, r.sshd)
	r.enroll(r.host)
	second, err := r.h.nodessh.Get(ctx, r.id)
	if err != nil || second.PublicKey == first.PublicKey {
		t.Fatalf("the key was not replaced: %v", err)
	}
	// And the terminal logs in with the new one.
	c := r.open(r.admin, 80, 24)
	c.waitFor("ready")
}

func TestHandoverFromTooOldHubStateCannotBeAbused(t *testing.T) {
	// Two handovers close together from one connection: the second is ignored.
	r := newTermRig(t, false)
	r.h.agents.sshGap.Store(int64(5 * time.Second))
	r.node.setAccess(&agentv1.SshAccess{Enabled: true, Username: "regulus-ssh"})
	r.node.send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_SshEnrolled{SshEnrolled: sshEnrollment(r.user, r.host, 22)}})
	<-r.node.acks
	other := nodesshtest.NewKeyPair(t)
	r.node.send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_SshEnrolled{SshEnrolled: sshEnrollment(other, r.host, 22)}})
	select {
	case <-r.node.acks:
		t.Fatal("a second handover within the gap was confirmed")
	case <-time.After(300 * time.Millisecond):
	}
	k, _ := r.h.nodessh.Get(context.Background(), r.id)
	if k.PublicKey != r.user.PublicLine {
		t.Error("the second handover replaced the key")
	}
}

func TestConnectionFailuresAreReportedToTheBrowser(t *testing.T) {
	r := newTermRig(t, true)

	// An agent too old for tunnels.
	r.node.unsupported.Store(true)
	c := r.open(r.admin, 80, 24)
	if reason := c.readClosed(); reason != closeUnsupported {
		t.Errorf("unsupported: reason = %q", reason)
	}
	// An agent that cannot dial its sshd.
	r.node.unsupported.Store(false)
	r.node.refuse.Store(true)
	c = r.open(r.admin, 80, 24)
	if reason := c.readClosed(); reason != closeConnect {
		t.Errorf("refused: reason = %q", reason)
	}
	r.node.refuse.Store(false)
	// An sshd that refuses the key: the node's authorized key is another one.
	r.node.sshAddr = startSSHD(t, nodesshtest.New(r.host.Signer, "regulus-ssh", nodesshtest.NewKeyPair(t).Signer.PublicKey()))
	c = r.open(r.admin, 80, 24)
	if reason := c.readClosed(); reason != closeSSHRefused {
		t.Errorf("key refused: reason = %q", reason)
	}
	r.waitAuditDetail(auth.EventTerminalDenied, "ssh_refused")
	// And an sshd that is not there.
	r.node.sshAddr = "127.0.0.1:1"
	c = r.open(r.admin, 80, 24)
	if reason := c.readClosed(); reason != closeConnect {
		t.Errorf("no sshd: reason = %q", reason)
	}
}

// A state-changing request that is not JSON is refused with 415, the ticket
// request included: the dashboard must send Content-Type (#699).
func TestTheTicketRequestWithoutJSONIsRefused(t *testing.T) {
	r := newTermRig(t, true)
	path := "/api/agents/" + r.id + "/terminal/ticket"
	rec := r.admin.raw("POST", path, "", "")
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("no Content-Type: %d %s", rec.Code, rec.Body)
	}
	// The same request with an empty JSON body (what the dashboard sends) passes
	// the content check and is judged on its merits.
	if rec := r.admin.doLocal("POST", path, struct{}{}); rec.Code != http.StatusOK {
		t.Fatalf("an empty JSON body: %d %s", rec.Code, rec.Body)
	}
}

// The state of the node's sshd that an agent reports reaches the API while the
// state is not on, and an unknown word is dropped (#697).
func TestTheSSHStatusCarriesWhatTheNodeSaysAboutSshd(t *testing.T) {
	r := newTermRig(t, false)
	path := "/api/agents/" + r.id + "/ssh"
	for _, tc := range []struct{ sent, want string }{{"missing", "missing"}, {"stopped", "stopped"}, {"bogus", ""}, {"", ""}} {
		r.node.setAccess(&agentv1.SshAccess{Enabled: false, Sshd: tc.sent})
		r.waitState(SSHOff)
		waitFor(t, "the sshd state to be noted", func() bool {
			rec := r.admin.doLocal("GET", path, nil)
			var body struct{ Sshd string }
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			return body.Sshd == tc.want
		})
	}
}

// Reconnecting while a terminal session is live (or within the brief reconnect
// grace window) does not ask for step-up again (#702).
func TestLiveTerminalReconnectSkipsStepUp(t *testing.T) {
	r := newTermRig(t, true)
	path := "/api/agents/" + r.id + "/terminal/ticket"

	// Open a live terminal while step-up is valid.
	_ = r.open(r.admin, 80, 24)

	// Expire the session's step-up proof.
	if _, err := r.h.db.ExecContext(context.Background(), `UPDATE sessions SET reauth_at = NULL, reauth_until = NULL`); err != nil {
		t.Fatal(err)
	}

	// While the terminal is live, requesting a new ticket on the same node
	// succeeds without repeating step-up.
	if rec := r.admin.doLocal("POST", path, struct{}{}); rec.Code != http.StatusOK {
		t.Fatalf("ticket while terminal live: %d %s", rec.Code, rec.Body)
	}

	// Another user without a live terminal still needs step-up.
	other := r.secondUser("other-admin", auth.RoleAdmin)
	if _, err := r.h.db.ExecContext(context.Background(), `UPDATE sessions SET reauth_at = NULL, reauth_until = NULL`); err != nil {
		t.Fatal(err)
	}
	if rec := other.doLocal("POST", path, struct{}{}); rec.Code != http.StatusForbidden {
		t.Fatalf("other user without live terminal: %d %s, want 403", rec.Code, rec.Body)
	}
}
