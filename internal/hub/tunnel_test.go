package hub

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"

	"github.com/CodexCircle/Regulus/internal/config"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/pki"
)

func TestByteQueueIsBoundedAndHonoursDeadlinesAndClose(t *testing.T) {
	t.Parallel()
	q := newByteQueue(8)
	if n, err := q.write([]byte("abcdefgh"), nil); n != 8 || err != nil {
		t.Fatalf("write = %d, %v", n, err)
	}
	// Full: a writer waits, and its deadline ends the wait.
	d := makePipeDeadline()
	d.set(time.Now().Add(30 * time.Millisecond))
	start := time.Now()
	n, err := q.write([]byte("ij"), d.wait())
	if n != 0 || !errors.Is(err, os.ErrDeadlineExceeded) || time.Since(start) < 20*time.Millisecond {
		t.Errorf("write on a full queue = %d, %v", n, err)
	}
	// A reader makes room, and a waiting writer goes on.
	done := make(chan int, 1)
	go func() { n, _ := q.write([]byte("ijkl"), nil); done <- n }()
	buf := make([]byte, 4)
	if n, _ := q.read(buf, nil); n != 4 || string(buf) != "abcd" {
		t.Fatalf("read = %d %q", n, buf)
	}
	select {
	case n := <-done:
		if n != 4 {
			t.Errorf("the waiting write wrote %d", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the writer did not go on")
	}
	// An empty queue: a read waits, its deadline ends it.
	e := newByteQueue(8)
	d2 := makePipeDeadline()
	d2.set(time.Now().Add(20 * time.Millisecond))
	if _, err := e.read(buf, d2.wait()); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("read on an empty queue: %v", err)
	}
	// Closing the write side: what is queued is read, then the error.
	q.closeWrite(io.EOF)
	var got []byte
	for {
		n, err := q.read(buf, nil)
		got = append(got, buf[:n]...)
		if err != nil {
			if !errors.Is(err, io.EOF) {
				t.Errorf("end of reads: %v", err)
			}
			break
		}
	}
	if string(got) != "efghijkl" {
		t.Errorf("drained %q", got)
	}
	if _, err := q.write([]byte("x"), nil); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("write after closeWrite: %v", err)
	}
	// Closing the read side: writers fail, and the buffer is dropped.
	r := newByteQueue(8)
	_, _ = r.write([]byte("zz"), nil)
	r.closeRead(io.ErrClosedPipe)
	if _, err := r.write([]byte("x"), nil); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("write after closeRead: %v", err)
	}
	if _, err := r.read(buf, nil); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("read after closeRead: %v", err)
	}
}

func TestTunnelConnClosesBothWays(t *testing.T) {
	t.Parallel()
	c := newTunnelConn()
	// A reader waiting is woken by Close.
	res := make(chan error, 1)
	go func() { _, err := c.Read(make([]byte, 4)); res <- err }()
	time.Sleep(20 * time.Millisecond)
	_ = c.Close()
	select {
	case err := <-res:
		if err == nil {
			t.Error("Read returned nil after Close")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not wake the reader")
	}
	if _, err := c.Write([]byte("x")); err == nil {
		t.Error("Write worked after Close")
	}
	_ = c.Close() // twice is fine

	// Deadlines.
	c = newTunnelConn()
	_ = c.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
	if _, err := c.Read(make([]byte, 4)); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("read deadline: %v", err)
	}
	_ = c.SetReadDeadline(time.Time{})
	// What the stream already delivered is read after the stream ends.
	_, _ = c.in.write([]byte("tail"), nil)
	c.remoteGone()
	buf := make([]byte, 8)
	if n, err := c.Read(buf); n != 4 || err != nil {
		t.Errorf("read the tail = %d, %v", n, err)
	}
	if _, err := c.Read(buf); !errors.Is(err, io.EOF) {
		t.Errorf("after the tail: %v", err)
	}
	if _, err := c.Write([]byte("x")); err == nil {
		t.Error("a write to a gone agent worked")
	}
}

type tunnelRig struct {
	h    *Hub
	a, b *grpcAgent
}

type grpcAgent struct {
	id     string
	client agentv1.AgentServiceClient
}

func newTunnelRig(t *testing.T) *tunnelRig {
	t.Helper()
	cfg := config.Default()
	cfg.BuiltinAgent = false
	cfg.AgentListen = "127.0.0.1:0"
	h := startHubWithConfig(t, cfg)
	waitFor(t, "the agent listener", func() bool { return h.AgentAddr() != "" })
	mk := func(name string) *grpcAgent {
		creds := enrollNew(t, h, name)
		conn, err := creds.Dial(h.AgentAddr())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return &grpcAgent{id: creds.AgentID, client: agentv1.NewAgentServiceClient(conn)}
	}
	r := &tunnelRig{h: h, a: mk("a"), b: mk("b")}
	return r
}

// call opens a Tunnel stream and names the tunnel; the error is what the hub
// answered, which is only seen on the first Recv.
func (a *grpcAgent) open(t *testing.T, id string) (agentv1.AgentService_TunnelClient, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	s, err := a.client.Tunnel(ctx)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	// io.EOF from Send means the hub already ended the stream: a refusal that
	// needs no first frame (a revoked agent) can arrive before it is sent. The
	// status is what Recv returns (#1302).
	if err := s.Send(&agentv1.TunnelRequest{Frame: &agentv1.TunnelRequest_Open{Open: &agentv1.TunnelOpen{TunnelId: id}}}); err != nil && !errors.Is(err, io.EOF) {
		cancel()
		t.Fatal(err)
	}
	return s, cancel
}

func TestATunnelIsOnlyForTheAgentItWasIssuedTo(t *testing.T) {
	t.Parallel()
	r := newTunnelRig(t)
	reg := r.h.agents.tunnels
	id, p, err := reg.issue(r.a.id)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.forget(id, p)

	// Another agent cannot claim it, and cannot burn it.
	s, cancel := r.b.open(t, id)
	_, err = s.Recv()
	cancel()
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("another agent: %v, want PermissionDenied", err)
	}
	// An unknown id.
	s, cancel = r.a.open(t, "0123456789abcdef")
	_, err = s.Recv()
	cancel()
	if status.Code(err) != codes.NotFound {
		t.Errorf("unknown tunnel: %v, want NotFound", err)
	}
	// A first frame that does not name a tunnel.
	ctx, cancelBad := context.WithTimeout(context.Background(), 5*time.Second)
	bad, _ := r.a.client.Tunnel(ctx)
	_ = bad.Send(&agentv1.TunnelRequest{Frame: &agentv1.TunnelRequest_Data{Data: []byte("x")}})
	_, err = bad.Recv()
	cancelBad()
	if status.Code(err) != codes.InvalidArgument {
		t.Errorf("a first frame of data: %v, want InvalidArgument", err)
	}

	// The agent it was issued to claims it, and bytes go both ways.
	s, cancelA := r.a.open(t, id)
	defer cancelA()
	var conn *tunnelConn
	select {
	case conn = <-p.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("the claim did not reach the waiter")
	}
	// Hub to agent: 100 KiB in frames of at most 32 KiB.
	payload := bytes.Repeat([]byte("0123456789"), 10<<10)
	go func() { _, _ = conn.Write(payload) }()
	var got []byte
	for len(got) < len(payload) {
		resp, err := s.Recv()
		if err != nil {
			t.Fatal(err)
		}
		d := resp.GetData()
		if len(d) > tunnelFrameMax {
			t.Fatalf("a frame of %d bytes", len(d))
		}
		got = append(got, d...)
	}
	if !bytes.Equal(got, payload) {
		t.Error("the bytes changed on the way")
	}
	// Agent to hub: two frames, then the end.
	_ = s.Send(&agentv1.TunnelRequest{Frame: &agentv1.TunnelRequest_Data{Data: bytes.Repeat([]byte("a"), tunnelFrameMax)}})
	_ = s.Send(&agentv1.TunnelRequest{Frame: &agentv1.TunnelRequest_Data{Data: []byte("tail")}})
	_ = s.Send(&agentv1.TunnelRequest{Frame: &agentv1.TunnelRequest_Close{}})
	data, err := io.ReadAll(io.LimitReader(conn, int64(tunnelFrameMax)+4))
	if err != nil || len(data) != tunnelFrameMax+4 || string(data[tunnelFrameMax:]) != "tail" {
		t.Fatalf("read %d bytes: %v", len(data), err)
	}
	if _, err := conn.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Errorf("after the agent's close: %v", err)
	}
	_ = conn.Close()
	// The tunnel is spent: the same id cannot be claimed again.
	s2, cancel2 := r.a.open(t, id)
	_, err = s2.Recv()
	cancel2()
	if status.Code(err) != codes.NotFound {
		t.Errorf("a second claim: %v, want NotFound", err)
	}
	waitFor(t, "the tunnel to be released", func() bool {
		reg.mu.Lock()
		defer reg.mu.Unlock()
		return reg.live == 0
	})
}

func TestATunnelFrameOverTheLimitEndsIt(t *testing.T) {
	t.Parallel()
	r := newTunnelRig(t)
	reg := r.h.agents.tunnels
	id, p, _ := reg.issue(r.a.id)
	defer reg.forget(id, p)
	s, cancel := r.a.open(t, id)
	defer cancel()
	conn := <-p.ready
	_ = s.Send(&agentv1.TunnelRequest{Frame: &agentv1.TunnelRequest_Data{Data: make([]byte, tunnelFrameMax+1)}})
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Errorf("after an oversize frame: %v, want EOF", err)
	}
}

func TestATunnelExpiresAndTheRegistryIsBounded(t *testing.T) {
	t.Parallel()
	r := newTunnelRig(t)
	reg := r.h.agents.tunnels
	reg.ttl = 20 * time.Millisecond
	id, p, _ := reg.issue(r.a.id)
	time.Sleep(60 * time.Millisecond)
	s, cancel := r.a.open(t, id)
	_, err := s.Recv()
	cancel()
	if status.Code(err) != codes.DeadlineExceeded {
		t.Errorf("an expired tunnel: %v, want DeadlineExceeded", err)
	}
	reg.forget(id, p)

	old := maxTunnels
	maxTunnels = 2
	t.Cleanup(func() { maxTunnels = old })
	reg.ttl = time.Minute
	_, p1, err1 := reg.issue(r.a.id)
	_, p2, err2 := reg.issue(r.a.id)
	_, _, err3 := reg.issue(r.a.id)
	if err1 != nil || err2 != nil || !errors.Is(err3, ErrTunnelsBusy) {
		t.Errorf("errors = %v, %v, %v", err1, err2, err3)
	}
	_ = p1
	_ = p2
}

func TestOpenTunnelGivesUpWhenTheAgentNeverCalls(t *testing.T) {
	t.Parallel()
	r := newTermRig(t, true)
	r.node.silent.Store(true)
	r.h.agents.tunnels.ttl = 200 * time.Millisecond
	start := time.Now()
	conn, err := r.h.agents.openTunnel(context.Background(), r.id)
	if conn != nil || !errors.Is(err, ErrTunnelTimeout) || time.Since(start) > 3*time.Second {
		t.Fatalf("openTunnel = %v, %v after %s", conn, err, time.Since(start))
	}
	r.h.agents.tunnels.mu.Lock()
	n := len(r.h.agents.tunnels.pending)
	r.h.agents.tunnels.mu.Unlock()
	if n != 0 {
		t.Errorf("%d tunnels are still pending", n)
	}
	// An unknown agent.
	if _, err := r.h.agents.openTunnel(context.Background(), "agent-nope"); !errors.Is(err, ErrAgentNotFound) {
		t.Errorf("unknown agent: %v", err)
	}
}

func TestTunnelNeedsACertificate(t *testing.T) {
	t.Parallel()
	r := newTunnelRig(t)
	creds := enrollNew(t, r.h, "c")
	fp := pki.Fingerprint(creds.CADER)
	anon, _ := pki.PinnedClientTLS(fp, nil)
	conn, err := grpc.NewClient(r.h.AgentAddr(), grpc.WithTransportCredentials(credentials.NewTLS(anon)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := agentv1.NewAgentServiceClient(conn).Tunnel(ctx)
	if err == nil {
		_ = s.Send(&agentv1.TunnelRequest{Frame: &agentv1.TunnelRequest_Open{Open: &agentv1.TunnelOpen{TunnelId: "x"}}})
		_, err = s.Recv()
	}
	if status.Code(err) != codes.Unauthenticated {
		t.Errorf("without a certificate: %v, want Unauthenticated", err)
	}

	// A revoked agent is refused too.
	if err := r.h.RevokeAgent(context.Background(), "admin", r.a.id); err != nil {
		t.Fatal(err)
	}
	s2, cancel2 := r.a.open(t, "x")
	_, err = s2.Recv()
	cancel2()
	if status.Code(err) != codes.PermissionDenied {
		t.Errorf("a revoked agent: %v, want PermissionDenied", err)
	}
}
