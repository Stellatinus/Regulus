package agent

import (
	"bytes"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/inproc"
	"github.com/CodexCircle/Regulus/internal/nodeaccess"
)

// sshHub is a hub that records what the agent sends on Connect, sends the
// commands a test queues, and serves Tunnel with a handler of the test's.
type sshHub struct {
	agentv1.UnimplementedAgentServiceServer

	got    chan *agentv1.AgentMessage // everything the agent sent on Connect
	cmds   chan *agentv1.Command      // commands to send to the agent
	conns  chan struct{}              // one value for each connection
	tunnel func(s grpc.BidiStreamingServer[agentv1.TunnelRequest, agentv1.TunnelResponse]) error
	// dropAfterFirst ends a connection after this many messages when > 0 (the
	// first connection only).
	dropFirstAfter int
	mu             sync.Mutex
	n              int
}

func (h *sshHub) Connect(s grpc.BidiStreamingServer[agentv1.AgentMessage, agentv1.HubMessage]) error {
	h.mu.Lock()
	h.n++
	n := h.n
	h.mu.Unlock()
	if _, err := s.Recv(); err != nil { // Hello
		return err
	}
	if err := s.Send(welcome("a1", 20*time.Millisecond, time.Hour)); err != nil {
		return err
	}
	h.conns <- struct{}{}
	msgs := make(chan *agentv1.AgentMessage)
	go func() {
		for {
			m, err := s.Recv()
			if err != nil {
				close(msgs)
				return
			}
			msgs <- m
		}
	}()
	count := 0
	for {
		select {
		case m, ok := <-msgs:
			if !ok {
				return nil
			}
			h.got <- m
			count++
			if n == 1 && h.dropFirstAfter > 0 && count >= h.dropFirstAfter {
				return nil
			}
		case c := <-h.cmds:
			if err := s.Send(&agentv1.HubMessage{Payload: &agentv1.HubMessage_Command{Command: c}}); err != nil {
				return err
			}
		case <-s.Context().Done():
			return nil
		}
	}
}

func (h *sshHub) Tunnel(s grpc.BidiStreamingServer[agentv1.TunnelRequest, agentv1.TunnelResponse]) error {
	if h.tunnel == nil {
		return io.EOF
	}
	return h.tunnel(s)
}

func newSSHHub(t *testing.T) (*sshHub, *grpc.ClientConn) {
	t.Helper()
	h := &sshHub{
		got:   make(chan *agentv1.AgentMessage, 1024),
		cmds:  make(chan *agentv1.Command, 16),
		conns: make(chan struct{}, 16),
	}
	tr := inproc.New()
	srv := grpc.NewServer()
	agentv1.RegisterAgentServiceServer(srv, h)
	go func() { _ = srv.Serve(tr.Listener()) }()
	t.Cleanup(srv.Stop)
	conn, err := tr.Dial()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return h, conn
}

// next waits for a message of the agent that satisfies pick.
func (h *sshHub) next(t *testing.T, what string, pick func(*agentv1.AgentMessage) bool) *agentv1.AgentMessage {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case m := <-h.got:
			if pick(m) {
				return m
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func isResult(id string) func(*agentv1.AgentMessage) bool {
	return func(m *agentv1.AgentMessage) bool { return m.GetCommandResult().GetCommandId() == id }
}

// sshOptions is an agent with its SSH files in a temporary directory.
func sshOptions(t *testing.T) (Options, string, string) {
	t.Helper()
	dir := t.TempDir()
	keys := filepath.Join(dir, "authorized_keys")
	o := opts()
	o.SSHHandoffDir = dir
	o.SSHAuthorizedKeys = keys
	return o, dir, keys
}

func TestHeartbeatReportsSSHAccess(t *testing.T) {
	h, conn := newSSHHub(t)
	o, _, keys := sshOptions(t)
	runAgent(t, conn, o)

	heartbeat := func(m *agentv1.AgentMessage) bool { return m.GetHeartbeat() != nil }
	hb := h.next(t, "a heartbeat", heartbeat).GetHeartbeat()
	if hb.GetSshAccess() == nil || hb.GetSshAccess().GetEnabled() || hb.GetSshAccess().GetUsername() != "regulus-ssh" {
		t.Fatalf("ssh_access = %v, want disabled for regulus-ssh", hb.GetSshAccess())
	}

	// An empty key file is not "on".
	if err := os.WriteFile(keys, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keys, []byte("restrict,pty ssh-ed25519 AAAA x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(5 * time.Second)
	for {
		hb := h.next(t, "a heartbeat", heartbeat).GetHeartbeat()
		if hb.GetSshAccess().GetEnabled() {
			return
		}
		select {
		case <-deadline:
			t.Fatal("the heartbeat never reported SSH access on")
		default:
		}
	}
}

func writeHandoff(t *testing.T, dir, pub string) {
	t.Helper()
	data := `{"username":"regulus-ssh","public_key":"` + pub + `","private_key":"-----BEGIN OPENSSH PRIVATE KEY-----\nSECRET\n-----END OPENSSH PRIVATE KEY-----\n","host_key":"ssh-ed25519 HOST","port":2222}`
	if err := os.WriteFile(filepath.Join(dir, nodeaccess.HandoffFile), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func isEnrolled(m *agentv1.AgentMessage) bool { return m.GetSshEnrolled() != nil }

func TestHandoffIsSentAndDeletedWhenTheHubConfirms(t *testing.T) {
	h, conn := newSSHHub(t)
	o, dir, _ := sshOptions(t)
	writeHandoff(t, dir, "ssh-ed25519 PUB")
	runAgent(t, conn, o)

	e := h.next(t, "ssh_enrolled", isEnrolled).GetSshEnrolled()
	if e.GetUsername() != "regulus-ssh" || e.GetPublicKey() != "ssh-ed25519 PUB" || e.GetHostKey() != "ssh-ed25519 HOST" || e.GetPort() != 2222 || !bytes.Contains(e.GetPrivateKey(), []byte("SECRET")) {
		t.Fatalf("ssh_enrolled = %v", e)
	}

	// A confirmation for another key changes nothing.
	h.cmds <- &agentv1.Command{Id: "c1", Kind: &agentv1.Command_SshEnrolledAck{SshEnrolledAck: &agentv1.SshEnrolledAck{PublicKey: "ssh-ed25519 OTHER"}}}
	if res := h.next(t, "result c1", isResult("c1")).GetCommandResult(); res.GetSuccess() || res.GetError() == "" {
		t.Fatalf("a wrong key must be refused: %v", res)
	}
	if _, ok, _ := nodeaccess.ReadHandoff(dir); !ok {
		t.Fatal("the file was deleted by a confirmation of another key")
	}

	h.cmds <- &agentv1.Command{Id: "c2", Kind: &agentv1.Command_SshEnrolledAck{SshEnrolledAck: &agentv1.SshEnrolledAck{PublicKey: "ssh-ed25519 PUB"}}}
	if res := h.next(t, "result c2", isResult("c2")).GetCommandResult(); !res.GetSuccess() {
		t.Fatalf("the matching key must be accepted: %v", res)
	}
	if _, err := os.Stat(filepath.Join(dir, nodeaccess.HandoffFile)); !os.IsNotExist(err) {
		t.Fatalf("the handoff file is still there: %v", err)
	}
}

func TestHandoffIsSentOnceNotEveryHeartbeat(t *testing.T) {
	h, conn := newSSHHub(t)
	o, dir, _ := sshOptions(t)
	writeHandoff(t, dir, "ssh-ed25519 PUB")
	runAgent(t, conn, o)

	h.next(t, "ssh_enrolled", isEnrolled)
	// Several heartbeats later (20 ms apart) it has not been sent again.
	deadline := time.After(300 * time.Millisecond)
	for {
		select {
		case m := <-h.got:
			if isEnrolled(m) {
				t.Fatal("the handoff was sent twice on one connection")
			}
		case <-deadline:
			return
		}
	}
}

func TestHandoffIsSentAgainOnTheNextConnectionIfNeverConfirmed(t *testing.T) {
	h, conn := newSSHHub(t)
	h.dropFirstAfter = 2 // the first connection ends after the first heartbeat and the handoff
	o, dir, _ := sshOptions(t)
	writeHandoff(t, dir, "ssh-ed25519 PUB")
	runAgent(t, conn, o)

	h.next(t, "first ssh_enrolled", isEnrolled)
	<-h.conns
	<-h.conns // the second connection
	h.next(t, "second ssh_enrolled", isEnrolled)
	if _, ok, _ := nodeaccess.ReadHandoff(dir); !ok {
		t.Error("the file must stay until the hub confirms")
	}
}

func TestHandoffAppearingLaterIsSent(t *testing.T) {
	h, conn := newSSHHub(t)
	o, dir, _ := sshOptions(t)
	runAgent(t, conn, o)
	<-h.conns
	writeHandoff(t, dir, "ssh-ed25519 LATE")
	if e := h.next(t, "ssh_enrolled", isEnrolled).GetSshEnrolled(); e.GetPublicKey() != "ssh-ed25519 LATE" {
		t.Fatalf("ssh_enrolled = %v", e)
	}
}

func TestPrivateKeyIsNeverLogged(t *testing.T) {
	var logs lockedBuffer
	h, conn := newSSHHub(t)
	o, dir, _ := sshOptions(t)
	o.Log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	writeHandoff(t, dir, "ssh-ed25519 PUB")
	runAgent(t, conn, o)
	h.next(t, "ssh_enrolled", isEnrolled)
	h.cmds <- &agentv1.Command{Id: "c", Kind: &agentv1.Command_SshEnrolledAck{SshEnrolledAck: &agentv1.SshEnrolledAck{PublicKey: "ssh-ed25519 PUB"}}}
	h.next(t, "result", isResult("c"))
	if strings.Contains(logs.String(), "SECRET") || strings.Contains(logs.String(), "PRIVATE KEY") {
		t.Fatalf("the log has the private key:\n%s", logs.String())
	}
}

// lockedBuffer is a log destination the agent's goroutines can share.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// ---- tunnels ----

// fakeSSHD is a TCP listener standing in for sshd.
type fakeSSHD struct {
	ln    net.Listener
	conns chan net.Conn
}

func newFakeSSHD(t *testing.T) *fakeSSHD {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	s := &fakeSSHD{ln: ln, conns: make(chan net.Conn, 16)}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = c.Close() })
			s.conns <- c
		}
	}()
	return s
}

func (s *fakeSSHD) accept(t *testing.T) net.Conn {
	t.Helper()
	select {
	case c := <-s.conns:
		return c
	case <-time.After(5 * time.Second):
		t.Fatal("the agent never connected to sshd")
		return nil
	}
}

func tunnelOptions(t *testing.T, sshd *fakeSSHD) (Options, string) {
	o, dir, keys := sshOptions(t)
	if err := os.WriteFile(keys, []byte("restrict,pty ssh-ed25519 AAAA x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	o.SSHDialAddr = sshd.ln.Addr().String()
	return o, dir
}

func openTunnelCmd(id, tunnel string) *agentv1.Command {
	return &agentv1.Command{Id: id, Kind: &agentv1.Command_OpenTunnel{OpenTunnel: &agentv1.OpenTunnel{TunnelId: tunnel}}}
}

func TestTunnelRelaysBothWaysAndClosesBothSides(t *testing.T) {
	sshd := newFakeSSHD(t)
	h, conn := newSSHHub(t)
	opened := make(chan string, 1)
	fromAgent := make(chan []byte, 16)
	hubSend := make(chan *agentv1.TunnelResponse, 16)
	h.tunnel = func(s grpc.BidiStreamingServer[agentv1.TunnelRequest, agentv1.TunnelResponse]) error {
		first, err := s.Recv()
		if err != nil {
			return err
		}
		opened <- first.GetOpen().GetTunnelId()
		go func() {
			for r := range hubSend {
				if s.Send(r) != nil {
					return
				}
			}
		}()
		for {
			m, err := s.Recv()
			if err != nil {
				close(fromAgent)
				return nil
			}
			if d := m.GetData(); d != nil {
				if len(d) > 32*1024 {
					t.Errorf("a frame of %d bytes exceeds 32 KiB", len(d))
				}
				fromAgent <- append([]byte(nil), d...)
			}
			if _, ok := m.GetFrame().(*agentv1.TunnelRequest_Close); ok {
				close(fromAgent)
				return nil
			}
		}
	}
	o, _ := tunnelOptions(t, sshd)
	runAgent(t, conn, o)
	<-h.conns

	h.cmds <- openTunnelCmd("o1", "tun-1")
	node := sshd.accept(t) // the agent dials sshd ...
	if res := h.next(t, "result o1", isResult("o1")).GetCommandResult(); !res.GetSuccess() {
		t.Fatalf("open_tunnel failed: %v", res)
	}
	if id := <-opened; id != "tun-1" { // ... and names the tunnel
		t.Fatalf("tunnel id %q", id)
	}

	// hub -> sshd
	hubSend <- &agentv1.TunnelResponse{Frame: &agentv1.TunnelResponse_Data{Data: []byte("SSH-2.0-hub\r\n")}}
	buf := make([]byte, 13)
	_ = node.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadFull(node, buf); err != nil || string(buf) != "SSH-2.0-hub\r\n" {
		t.Fatalf("sshd got %q, %v", buf, err)
	}

	// sshd -> hub, more than one frame's worth
	big := bytes.Repeat([]byte("x"), 100*1024)
	go func() { _, _ = node.Write(big) }()
	var got []byte
	for len(got) < len(big) {
		select {
		case d := <-fromAgent:
			got = append(got, d...)
		case <-time.After(5 * time.Second):
			t.Fatalf("hub received only %d of %d bytes", len(got), len(big))
		}
	}
	if !bytes.Equal(got, big) {
		t.Fatal("the bytes changed on the way")
	}

	// The hub ends the session: sshd's connection is closed.
	hubSend <- &agentv1.TunnelResponse{Frame: &agentv1.TunnelResponse_Close{Close: "done"}}
	_ = node.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := node.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("sshd's side must be closed when the hub closes, got %v", err)
	}
}

func TestTunnelEndsWhenSshdCloses(t *testing.T) {
	sshd := newFakeSSHD(t)
	h, conn := newSSHHub(t)
	closed := make(chan string, 1)
	h.tunnel = func(s grpc.BidiStreamingServer[agentv1.TunnelRequest, agentv1.TunnelResponse]) error {
		for {
			m, err := s.Recv()
			if err != nil {
				return nil
			}
			if c, ok := m.GetFrame().(*agentv1.TunnelRequest_Close); ok {
				closed <- c.Close
				return nil // the hub ends its side on the close frame
			}
		}
	}
	o, _ := tunnelOptions(t, sshd)
	runAgent(t, conn, o)
	<-h.conns
	h.cmds <- openTunnelCmd("o1", "tun-1")
	node := sshd.accept(t)
	h.next(t, "result", isResult("o1"))
	_ = node.Close()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the hub never learned that sshd closed")
	}
}

func TestOpenTunnelRefusedWhenSSHAccessIsOff(t *testing.T) {
	sshd := newFakeSSHD(t)
	h, conn := newSSHHub(t)
	o, _, _ := sshOptions(t) // no key file
	o.SSHDialAddr = sshd.ln.Addr().String()
	runAgent(t, conn, o)
	<-h.conns
	h.cmds <- openTunnelCmd("o1", "tun-1")
	res := h.next(t, "result", isResult("o1")).GetCommandResult()
	if res.GetSuccess() || res.GetError() != "ssh access is not enabled on this node" {
		t.Fatalf("result = %v", res)
	}
	select {
	case <-sshd.conns:
		t.Fatal("the agent connected to sshd although access is off")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestOpenTunnelAnswersAnErrorWhenSshdIsNotThere(t *testing.T) {
	sshd := newFakeSSHD(t)
	h, conn := newSSHHub(t)
	tunnelCalled := make(chan struct{}, 1)
	h.tunnel = func(grpc.BidiStreamingServer[agentv1.TunnelRequest, agentv1.TunnelResponse]) error {
		tunnelCalled <- struct{}{}
		return nil
	}
	o, _ := tunnelOptions(t, sshd)
	_ = sshd.ln.Close() // nobody listens any more
	runAgent(t, conn, o)
	<-h.conns
	h.cmds <- openTunnelCmd("o1", "tun-1")
	res := h.next(t, "result", isResult("o1")).GetCommandResult()
	if res.GetSuccess() || !strings.Contains(res.GetError(), "cannot reach sshd") {
		t.Fatalf("result = %v", res)
	}
	select {
	case <-tunnelCalled:
		t.Fatal("the stream was opened although sshd cannot be reached")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestAtMostFourTunnelsAtOnce(t *testing.T) {
	sshd := newFakeSSHD(t)
	h, conn := newSSHHub(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	h.tunnel = func(s grpc.BidiStreamingServer[agentv1.TunnelRequest, agentv1.TunnelResponse]) error {
		if _, err := s.Recv(); err != nil {
			return err
		}
		select { // hold the tunnel open
		case <-release:
		case <-s.Context().Done():
		}
		return nil
	}
	o, _ := tunnelOptions(t, sshd)
	runAgent(t, conn, o)
	<-h.conns
	for i := range 4 {
		id := string(rune('a' + i))
		h.cmds <- openTunnelCmd(id, "t"+id)
		if res := h.next(t, "result "+id, isResult(id)).GetCommandResult(); !res.GetSuccess() {
			t.Fatalf("tunnel %s: %v", id, res)
		}
	}
	h.cmds <- openTunnelCmd("e", "te")
	res := h.next(t, "result e", isResult("e")).GetCommandResult()
	if res.GetSuccess() || !strings.Contains(res.GetError(), "too many tunnels") {
		t.Fatalf("the fifth tunnel must be refused: %v", res)
	}
}

func TestOpenTunnelNeedsAnId(t *testing.T) {
	sshd := newFakeSSHD(t)
	h, conn := newSSHHub(t)
	o, _ := tunnelOptions(t, sshd)
	runAgent(t, conn, o)
	<-h.conns
	h.cmds <- openTunnelCmd("o1", "")
	if res := h.next(t, "result", isResult("o1")).GetCommandResult(); res.GetSuccess() {
		t.Fatalf("result = %v", res)
	}
}

func TestHeartbeatReportsTheSshdStateOncePerMinute(t *testing.T) {
	reads := 0
	a := &agent{opts: Options{SSHDState: func() string { reads++; return "missing" }}}
	for range 5 {
		if got := a.sshAccess().GetSshd(); got != "missing" {
			t.Fatalf("sshd = %q, want missing", got)
		}
	}
	if reads != 1 {
		t.Errorf("the machine was read %d times, want 1", reads)
	}
}
