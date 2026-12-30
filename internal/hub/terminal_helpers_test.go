package hub

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/grpc"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/config"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/nodessh/nodesshtest"
	"github.com/CodexCircle/Regulus/internal/protocol"
)

// fakeNode is an agent that speaks the real gRPC contract and nothing else: it
// connects, sends heartbeats that carry its SSH state, hands its SSH access
// over, and answers OpenTunnel by calling Tunnel and relaying to an sshd (the
// in-process fake of nodesshtest).
type fakeNode struct {
	t      *testing.T
	id     string
	client agentv1.AgentServiceClient
	stream agentv1.AgentService_ConnectClient
	cancel context.CancelFunc
	// sshAddr is where the tunnel is relayed to: the node's "127.0.0.1:22".
	sshAddr string

	sendMu sync.Mutex
	mu     sync.Mutex
	access *agentv1.SshAccess // nil: an agent that predates SSH access

	acks    chan string // public keys the hub confirmed
	tunnels atomic.Int32
	refuse  atomic.Bool // answer OpenTunnel with a failure
	// silent accepts OpenTunnel and never calls Tunnel.
	silent atomic.Bool
	// results are the answers sent to the hub, by command kind (for tests).
	unsupported atomic.Bool // answer OpenTunnel "unsupported command"
}

// startFakeNode connects the node over conn as agent id. The node says its SSH
// access is off until a test says otherwise.
func startFakeNode(t *testing.T, conn *grpc.ClientConn, id, sshAddr string) *fakeNode {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	n := &fakeNode{
		t: t, id: id, client: agentv1.NewAgentServiceClient(conn), cancel: cancel, sshAddr: sshAddr,
		access: &agentv1.SshAccess{Enabled: false}, acks: make(chan string, 8),
	}
	t.Cleanup(cancel)
	stream, err := n.client.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	n.stream = stream
	n.send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Hello{Hello: &agentv1.Hello{
		ProtocolVersion: protocol.Version, MinProtocolVersion: protocol.MinSupported, AgentVersion: "9.9.9", AgentId: id,
		System: &agentv1.SystemInfo{Hostname: "fake", Os: "linux", Arch: "amd64"},
	}}})
	first, err := stream.Recv()
	if err != nil || first.GetWelcome() == nil {
		t.Fatalf("no Welcome: %v, %v", first, err)
	}
	go n.heartbeats(ctx)
	go n.receive(ctx)
	return n
}

func (n *fakeNode) send(m *agentv1.AgentMessage) {
	n.sendMu.Lock()
	defer n.sendMu.Unlock()
	_ = n.stream.Send(m)
}

func (n *fakeNode) setAccess(a *agentv1.SshAccess) {
	n.mu.Lock()
	n.access = a
	n.mu.Unlock()
}

func (n *fakeNode) heartbeats(ctx context.Context) {
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			n.mu.Lock()
			a := n.access
			n.mu.Unlock()
			n.send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Heartbeat{Heartbeat: &agentv1.Heartbeat{SshAccess: a}}})
		}
	}
}

func (n *fakeNode) receive(ctx context.Context) {
	for {
		msg, err := n.stream.Recv()
		if err != nil {
			return
		}
		cmd := msg.GetCommand()
		if cmd == nil {
			continue
		}
		res := &agentv1.CommandResult{CommandId: cmd.GetId(), Success: true}
		switch k := cmd.GetKind().(type) {
		case *agentv1.Command_OpenTunnel:
			switch {
			case n.unsupported.Load():
				res.Success, res.Error = false, "unsupported command"
			case n.refuse.Load():
				res.Success, res.Error = false, "cannot dial sshd"
			default:
				n.tunnels.Add(1)
				if !n.silent.Load() {
					go n.tunnel(ctx, k.OpenTunnel.GetTunnelId())
				}
			}
		case *agentv1.Command_SshEnrolledAck:
			select {
			case n.acks <- k.SshEnrolledAck.GetPublicKey():
			default:
			}
		}
		n.send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_CommandResult{CommandResult: res}})
	}
}

// tunnel is what the agent does after OpenTunnel: call Tunnel, name the id,
// and relay between the stream and the node's sshd.
func (n *fakeNode) tunnel(ctx context.Context, id string) {
	stream, err := n.client.Tunnel(ctx)
	if err != nil {
		return
	}
	if err := stream.Send(&agentv1.TunnelRequest{Frame: &agentv1.TunnelRequest_Open{Open: &agentv1.TunnelOpen{TunnelId: id}}}); err != nil {
		return
	}
	sshd, err := net.Dial("tcp", n.sshAddr)
	if err != nil {
		_ = stream.Send(&agentv1.TunnelRequest{Frame: &agentv1.TunnelRequest_Close{Close: "dial: " + err.Error()}})
		return
	}
	defer func() { _ = sshd.Close() }()
	go func() {
		buf := make([]byte, 32<<10)
		for {
			k, err := sshd.Read(buf)
			if k > 0 {
				if stream.Send(&agentv1.TunnelRequest{Frame: &agentv1.TunnelRequest_Data{Data: append([]byte(nil), buf[:k]...)}}) != nil {
					return
				}
			}
			if err != nil {
				_ = stream.Send(&agentv1.TunnelRequest{Frame: &agentv1.TunnelRequest_Close{}})
				_ = stream.CloseSend()
				return
			}
		}
	}()
	for {
		resp, err := stream.Recv()
		if err != nil {
			return
		}
		switch f := resp.GetFrame().(type) {
		case *agentv1.TunnelResponse_Data:
			if _, err := sshd.Write(f.Data); err != nil {
				return
			}
		case *agentv1.TunnelResponse_Close:
			return
		}
	}
}

// sshEnrollment is the handover of a key pair, with the host key the node's
// sshd really presents (or another one, when a test wants a mismatch).
func sshEnrollment(user, host nodesshtest.KeyPair, port uint32) *agentv1.SshEnrolled {
	return &agentv1.SshEnrolled{Username: "regulus-ssh", PublicKey: user.PublicLine + " regulus@node", PrivateKey: append([]byte(nil), user.PrivatePEM...), HostKey: host.PublicLine, Port: port}
}

// termRig is a hub with a remote agent whose sshd is the in-process fake, an
// administrator, and an HTTP server for the WebSocket.
type termRig struct {
	t     *testing.T
	h     *Hub
	logs  *syncBuffer
	admin *api
	srv   *httptest.Server

	id   string
	node *fakeNode
	sshd *nodesshtest.Server
	user nodesshtest.KeyPair
	host nodesshtest.KeyPair
	// seen collects everything sent to a browser or an API client, to look for
	// key material in it.
	seen   bytes.Buffer
	seenMu sync.Mutex
}

// startSSHD runs the fake sshd on a loopback port and returns its address.
func startSSHD(t *testing.T, srv *nodesshtest.Server) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go srv.Serve(ln)
	return ln.Addr().String()
}

// newTermRig builds the hub and the node; when enroll is true the node has
// handed its access over and the hub confirmed it.
func newTermRig(t *testing.T, enroll bool) *termRig {
	t.Helper()
	cfg := config.Default()
	cfg.BuiltinAgent = false
	cfg.AgentListen = "127.0.0.1:0"
	cfg.DataDir = t.TempDir()
	logs := &syncBuffer{}
	h := startHubLogged(t, cfg, logs)
	waitFor(t, "the agent listener", func() bool { return h.AgentAddr() != "" })
	h.agents.sshGap.Store(0)
	r := &termRig{t: t, h: h, logs: logs, admin: newAPI(t, h, auth.RoleAdmin)}
	r.srv = httptest.NewServer(r.admin.handler)
	t.Cleanup(r.srv.Close)

	creds := enrollNew(t, h, "web1")
	r.id = creds.AgentID
	r.user, r.host = nodesshtest.NewKeyPair(t), nodesshtest.NewKeyPair(t)
	r.sshd = nodesshtest.New(r.host.Signer, "regulus-ssh", r.user.Signer.PublicKey())
	addr := startSSHD(t, r.sshd)
	conn, err := creds.Dial(h.AgentAddr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	r.node = startFakeNode(t, conn, creds.AgentID, addr)
	waitFor(t, "the node to be connected", func() bool { return h.agents.connected(creds.AgentID) })
	if enroll {
		r.enroll(r.host)
	}
	return r
}

// enroll hands the node's access over, with hostKey as the host key to pin,
// and waits for the hub's confirmation and for the state to be on.
func (r *termRig) enroll(hostKey nodesshtest.KeyPair) {
	r.t.Helper()
	r.node.setAccess(&agentv1.SshAccess{Enabled: true, Username: "regulus-ssh"})
	r.node.send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_SshEnrolled{SshEnrolled: sshEnrollment(r.user, hostKey, 22)}})
	select {
	case pub := <-r.node.acks:
		if pub != r.user.PublicLine {
			r.t.Fatalf("the hub confirmed %q, want %q", pub, r.user.PublicLine)
		}
	case <-time.After(5 * time.Second):
		r.t.Fatal("the hub did not confirm the handover")
	}
	r.waitState(SSHOn)
}

func (r *termRig) state() string {
	st, err := r.h.SSHStatus(context.Background(), r.id)
	if err != nil {
		r.t.Fatal(err)
	}
	return st.State
}

func (r *termRig) waitState(want string) {
	r.t.Helper()
	waitFor(r.t, "the SSH state to be "+want, func() bool { return r.state() == want })
}

// remember keeps what a client received.
func (r *termRig) remember(b []byte) {
	r.seenMu.Lock()
	r.seen.Write(b)
	r.seenMu.Unlock()
}

func (r *termRig) seenText() string {
	r.seenMu.Lock()
	defer r.seenMu.Unlock()
	return r.seen.String()
}

// doLocal is api.do from the hub machine itself (a loopback address), which is
// where the terminal is allowed over plain HTTP.
func (a *api) doLocal(method, path string, body any) *httptest.ResponseRecorder {
	a.t.Helper()
	return a.doFrom("127.0.0.1:50000", false, method, path, body)
}

// doFrom sends a request as if it came from remote, over TLS or not.
func (a *api) doFrom(remote string, secure bool, method, path string, body any) *httptest.ResponseRecorder {
	a.t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req.RemoteAddr = remote
	if secure {
		req.TLS = &tls.ConnectionState{}
	}
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(a.cookie)
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, req)
	return rec
}

// ticket asks for a ticket as the api's user and returns it.
func (r *termRig) ticket(a *api) string {
	r.t.Helper()
	rec := a.doLocal("POST", "/api/agents/"+r.id+"/terminal/ticket", struct{}{})
	r.remember(rec.Body.Bytes())
	if rec.Code != http.StatusOK {
		r.t.Fatalf("ticket: status %d, body %s", rec.Code, rec.Body)
	}
	var out struct {
		Ticket string `json:"ticket"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Ticket == "" {
		r.t.Fatalf("ticket body = %s (%v)", rec.Body, err)
	}
	return out.Ticket
}

// termConn is the browser's end of a terminal.
type termConn struct {
	t    *testing.T
	ws   *websocket.Conn
	ctx  context.Context
	rig  *termRig
	text strings.Builder
}

// dial opens the WebSocket with a ticket; it returns the HTTP status and body
// when the hub refuses the upgrade.
func (r *termRig) dial(a *api, ticket string, cols, rows int) (*termConn, *http.Response, error) {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	r.t.Cleanup(cancel)
	url := "ws" + strings.TrimPrefix(r.srv.URL, "http") + "/api/agents/" + r.id + "/terminal?ticket=" + ticket +
		"&cols=" + itoa(int64(cols)) + "&rows=" + itoa(int64(rows))
	ws, resp, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {a.cookie.String()}}})
	if err != nil {
		return nil, resp, err
	}
	r.t.Cleanup(func() { _ = ws.CloseNow() })
	return &termConn{t: r.t, ws: ws, ctx: ctx, rig: r}, resp, nil
}

// open gets a ticket and dials.
func (r *termRig) open(a *api, cols, rows int) *termConn {
	r.t.Helper()
	c, resp, err := r.dial(a, r.ticket(a), cols, rows)
	if err != nil {
		r.t.Fatalf("dial: %v (%v)", err, resp)
	}
	return c
}

// waitFor reads until the output holds want, or fails. Text frames (the
// closed message) are returned by readClosed, not here.
func (c *termConn) waitFor(want string) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	for !strings.Contains(c.text.String(), want) {
		typ, data, err := c.ws.Read(ctx)
		if err != nil {
			c.t.Fatalf("waiting for %q: %v (got %q)", want, err, c.text.String())
		}
		c.rig.remember(data)
		if typ == websocket.MessageBinary {
			c.text.Write(data)
		}
	}
}

func (c *termConn) typeText(s string) {
	c.t.Helper()
	if err := c.ws.Write(c.ctx, websocket.MessageBinary, []byte(s)); err != nil {
		c.t.Fatal(err)
	}
}

func (c *termConn) resize(cols, rows int) {
	c.t.Helper()
	msg, _ := json.Marshal(map[string]any{"type": "resize", "cols": cols, "rows": rows})
	if err := c.ws.Write(c.ctx, websocket.MessageText, msg); err != nil {
		c.t.Fatal(err)
	}
}

// readClosed reads until the hub's {"type":"closed"} message and returns its
// reason, then checks that the socket is closed.
func (c *termConn) readClosed() string {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	reason := ""
	for {
		typ, data, err := c.ws.Read(ctx)
		if err != nil {
			if reason == "" {
				c.t.Fatalf("the socket closed without a closed message: %v", err)
			}
			return reason
		}
		c.rig.remember(data)
		if typ == websocket.MessageText {
			var m struct{ Type, Reason string }
			if json.Unmarshal(data, &m) == nil && m.Type == "closed" {
				reason = m.Reason
			}
		}
	}
}

// auditEvents lists the audit entries of an event, newest first.
func (r *termRig) auditEvents(event string) []auth.AuditEntry {
	r.t.Helper()
	all, err := r.h.auth.Audit(context.Background(), 500)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []auth.AuditEntry
	for _, e := range all {
		if e.Event == event {
			out = append(out, e)
		}
	}
	return out
}

func (r *termRig) waitAudit(event string) auth.AuditEntry {
	r.t.Helper()
	var got []auth.AuditEntry
	waitFor(r.t, "the audit event "+event, func() bool { got = r.auditEvents(event); return len(got) > 0 })
	return got[0]
}

// secondUser makes another account with the role and returns an api logged in
// as it.
func (r *termRig) secondUser(name string, role auth.Role) *api {
	r.t.Helper()
	ctx := context.Background()
	admin, err := r.h.auth.Users(ctx)
	if err != nil || len(admin) == 0 {
		r.t.Fatal(err)
	}
	var by auth.User
	for _, u := range admin {
		if u.Username == "admin" {
			by = u
		}
	}
	if _, err := r.h.auth.CreateUser(ctx, by, name, "correct horse battery", role); err != nil {
		r.t.Fatal(err)
	}
	_, session, _, err := r.h.auth.Login(ctx, "1.1.1.1", name, "correct horse battery")
	if err != nil {
		r.t.Fatal(err)
	}
	return &api{t: r.t, handler: r.admin.handler, cookie: &http.Cookie{Name: auth.CookieName, Value: session}}
}

// TestAHeartbeatAndItsSSHReportAppearTogether is the regression test for the
// flaky TestTheLimitsOfTerminals: the heartbeat time and the SSH report of the
// first heartbeat were stored under two locks, and between them the node read
// as "too old for SSH".
func TestAHeartbeatAndItsSSHReportAppearTogether(t *testing.T) {
	t.Parallel()
	for i := range 10 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			r := newTermRig(t, false)
			end := time.Now().Add(150 * time.Millisecond)
			for time.Now().Before(end) {
				rep, connected, beat := r.h.agents.sshReport(r.id)
				if connected && beat && !rep.Reported {
					t.Fatal("a heartbeat was seen before its SSH report")
				}
			}
		})
	}
}
