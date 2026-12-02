package hub

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// tunnel.go carries the bytes of one SSH terminal session between the hub and
// the node's sshd (docs/node-access.md, "Revision of 2026-12-02"). The hub
// never connects to a node. It issues a tunnel id to one agent, sends the
// command OpenTunnel on Connect, and the agent then calls Tunnel on a stream
// of its own; the hub's SSH client runs over the stream, which is shown to it
// as a net.Conn. Each tunnel is its own stream, so a noisy shell never delays
// heartbeats.
//
// Who may use a tunnel: the stream interceptor of the network listener has
// already checked the client certificate of every stream, Tunnel included;
// then the tunnel id must have been issued to the agent in that certificate.
// The built-in agent has no certificate: it reaches the hub over the
// in-process transport, which only code in this process can dial, and may
// claim only the tunnels issued to it (BuiltinAgentID).

const (
	// tunnelTTL is how long an issued tunnel can be claimed.
	tunnelTTL = 30 * time.Second
	// tunnelOpenWait is how long a stream may take to send its first frame.
	tunnelOpenWait = 10 * time.Second
	// tunnelFrameMax is the largest data frame either way.
	tunnelFrameMax = 32 << 10
	// tunnelQueueMax is how much each direction of a tunnel holds before the
	// writer waits: the hub stops reading the agent's stream until the SSH
	// client has taken the bytes, so HTTP/2 flow control reaches the node.
	tunnelQueueMax = 256 << 10
	// tunnelFlush is how long a closed tunnel may take to send what is left.
	tunnelFlush = 5 * time.Second
)

// maxTunnels bounds the tunnels, issued and live, on the hub: the terminal
// allows 20 sessions.
var maxTunnels = 32

// Errors of opening a tunnel.
var (
	// ErrTunnelsBusy: the hub already has the most tunnels it allows.
	ErrTunnelsBusy = errors.New("too many tunnels are open")
	// ErrTunnelUnsupported: the agent does not know OpenTunnel.
	ErrTunnelUnsupported = errors.New("the agent is too old for the SSH terminal")
	// ErrTunnelRefused: the agent answered the command with a failure.
	ErrTunnelRefused = errors.New("the agent could not open the tunnel")
	// ErrTunnelTimeout: the agent did not call Tunnel in time.
	ErrTunnelTimeout = errors.New("the agent did not open the tunnel in time")
)

// tunnelRegistry holds the tunnels issued to agents and not yet claimed.
type tunnelRegistry struct {
	mu      sync.Mutex
	pending map[string]*pendingTunnel
	live    int
	ttl     time.Duration
	now     func() time.Time
}

type pendingTunnel struct {
	agentID string
	expires time.Time
	// ready takes the connection when the agent claims the tunnel.
	ready chan *tunnelConn
}

func newTunnelRegistry() *tunnelRegistry {
	return &tunnelRegistry{pending: map[string]*pendingTunnel{}, ttl: tunnelTTL, now: time.Now}
}

// issue makes a tunnel id for an agent.
func (r *tunnelRegistry) issue(agentID string) (string, *pendingTunnel, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	id := hex.EncodeToString(b)
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	for k, p := range r.pending {
		if now.After(p.expires) {
			delete(r.pending, k)
		}
	}
	if len(r.pending)+r.live >= maxTunnels {
		return "", nil, ErrTunnelsBusy
	}
	p := &pendingTunnel{agentID: agentID, expires: now.Add(r.ttl), ready: make(chan *tunnelConn, 1)}
	r.pending[id] = p
	return id, p, nil
}

// forget drops an issued tunnel that was not claimed (or was, and nobody
// waits for it any more).
func (r *tunnelRegistry) forget(id string, p *pendingTunnel) {
	r.mu.Lock()
	if r.pending[id] == p {
		delete(r.pending, id)
	}
	r.mu.Unlock()
	select { // a connection handed over after the waiter gave up
	case c := <-p.ready:
		_ = c.Close()
	default:
	}
}

// claim takes an issued tunnel for the agent that calls Tunnel. An id issued
// to another agent is refused and stays claimable by its own: a stream of one
// agent cannot burn the tunnel of another.
func (r *tunnelRegistry) claim(id, agentID string) (*pendingTunnel, func(), error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.pending[id]
	switch {
	case p == nil:
		return nil, nil, status.Error(codes.NotFound, "unknown tunnel")
	case p.agentID != agentID:
		return nil, nil, status.Error(codes.PermissionDenied, "this tunnel was not issued to this agent")
	case r.now().After(p.expires):
		delete(r.pending, id)
		return nil, nil, status.Error(codes.DeadlineExceeded, "the tunnel expired")
	}
	delete(r.pending, id)
	r.live++
	var once sync.Once
	return p, func() {
		once.Do(func() {
			r.mu.Lock()
			r.live--
			r.mu.Unlock()
		})
	}, nil
}

// openTunnel asks the agent for a tunnel to its own sshd and returns the hub's
// end of it as a net.Conn. The agent has tunnelTTL to call Tunnel.
func (s *agentServer) openTunnel(ctx context.Context, agentID string) (net.Conn, error) {
	id, p, err := s.tunnels.issue(agentID)
	if err != nil {
		return nil, err
	}
	defer s.tunnels.forget(id, p)

	cmdCtx, cancel := context.WithTimeout(ctx, s.tunnels.ttl)
	defer cancel()
	answer := make(chan error, 1)
	go func() {
		res, err := s.sendCommand(cmdCtx, agentID, &agentv1.Command{Kind: &agentv1.Command_OpenTunnel{OpenTunnel: &agentv1.OpenTunnel{TunnelId: id}}})
		switch {
		case err != nil:
		case !res.GetSuccess():
			err = ErrTunnelRefused
			if res.GetError() == "unsupported command" {
				err = ErrTunnelUnsupported
			}
		}
		answer <- err
	}()

	timeout := time.NewTimer(s.tunnels.ttl)
	defer timeout.Stop()
	for {
		select {
		case c := <-p.ready:
			return c, nil
		case err := <-answer:
			if err != nil {
				return nil, err
			}
			answer = nil // the agent accepted the command: keep waiting for the stream
		case <-timeout.C:
			return nil, ErrTunnelTimeout
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// Tunnel is the stream an agent opens after OpenTunnel (see AgentService).
func (s *agentServer) Tunnel(stream grpc.BidiStreamingServer[agentv1.TunnelRequest, agentv1.TunnelResponse]) error {
	ctx := stream.Context()
	agentID, err := tunnelCaller(ctx)
	if err != nil {
		return err
	}

	// The first frame names the tunnel; it must come soon.
	type first struct {
		id  string
		err error
	}
	got := make(chan first, 1)
	go func() {
		req, err := stream.Recv()
		if err != nil {
			got <- first{err: err}
			return
		}
		open := req.GetOpen()
		if open == nil {
			got <- first{err: status.Error(codes.InvalidArgument, "the first frame must name the tunnel")}
			return
		}
		got <- first{id: open.GetTunnelId()}
	}()
	var id string
	select {
	case f := <-got:
		if f.err != nil {
			return f.err
		}
		id = f.id
	case <-time.After(tunnelOpenWait):
		return status.Error(codes.DeadlineExceeded, "no frame naming the tunnel")
	case <-ctx.Done():
		return ctx.Err()
	}

	p, release, err := s.tunnels.claim(id, agentID)
	if err != nil {
		s.log.Warn("refusing a tunnel", "agent", agentID, "err", err)
		return err
	}
	defer release()

	conn := newTunnelConn()
	select {
	case p.ready <- conn:
	default:
		return status.Error(codes.Internal, "the tunnel was already handed over")
	}

	// Frames from the agent go into the connection; the reader waits while the
	// queue is full, which stops it from reading the stream.
	go func() {
		defer conn.remoteGone()
		for {
			req, err := stream.Recv()
			if err != nil {
				return
			}
			switch f := req.GetFrame().(type) {
			case *agentv1.TunnelRequest_Data:
				if len(f.Data) > tunnelFrameMax {
					return
				}
				if len(f.Data) == 0 {
					continue
				}
				if _, err := conn.in.write(f.Data, nil); err != nil {
					return
				}
			case *agentv1.TunnelRequest_Close:
				return
			default:
				return // a second open, or an empty frame
			}
		}
	}()

	// Frames to the agent come from the connection, in pieces of at most
	// tunnelFrameMax.
	sent := make(chan error, 1)
	go func() {
		buf := make([]byte, tunnelFrameMax)
		for {
			n, err := conn.out.read(buf, nil)
			if n > 0 {
				if serr := stream.Send(&agentv1.TunnelResponse{Frame: &agentv1.TunnelResponse_Data{Data: append([]byte(nil), buf[:n]...)}}); serr != nil {
					conn.remoteGone()
					sent <- serr
					return
				}
			}
			if err != nil {
				sent <- stream.Send(&agentv1.TunnelResponse{Frame: &agentv1.TunnelResponse_Close{Close: ""}})
				return
			}
		}
	}()

	select {
	case <-sent:
	case <-ctx.Done():
		conn.remoteGone()
	case <-conn.done:
		// The hub closed its end: what is queued gets a little time to go.
		select {
		case <-sent:
		case <-time.After(tunnelFlush):
		case <-ctx.Done():
		}
	}
	return nil
}

// tunnelCaller is the agent id a Tunnel stream speaks for: the one in its
// client certificate, or the built-in agent for the in-process connection.
func tunnelCaller(ctx context.Context) (string, error) {
	if who, ok := identityFrom(ctx); ok {
		return who.ID, nil
	}
	if _, found, err := peerIdentity(ctx); found || err != nil {
		return "", status.Error(codes.PermissionDenied, "this certificate cannot open a tunnel")
	}
	return BuiltinAgentID, nil
}

// ---- the connection ----

// tunnelConn is the hub's end of a tunnel as a net.Conn. Unlike net.Pipe it
// buffers (an SSH handshake has both ends write before they read), and each
// direction holds at most tunnelQueueMax: a writer waits for room.
type tunnelConn struct {
	in  *byteQueue // from the agent: the SSH client reads it
	out *byteQueue // to the agent: the SSH client writes it

	rd, wd    pipeDeadline
	closeOnce sync.Once
	done      chan struct{} // closed by Close
}

func newTunnelConn() *tunnelConn {
	return &tunnelConn{
		in: newByteQueue(tunnelQueueMax), out: newByteQueue(tunnelQueueMax),
		rd: makePipeDeadline(), wd: makePipeDeadline(), done: make(chan struct{}),
	}
}

// remoteGone is the stream ending: what was received can still be read, then
// the reads end, and writes fail.
func (c *tunnelConn) remoteGone() {
	c.in.closeWrite(io.EOF)
	c.out.closeRead(io.ErrClosedPipe)
}

func (c *tunnelConn) Read(p []byte) (int, error) {
	select {
	case <-c.done:
		return 0, net.ErrClosed
	default:
	}
	return c.in.read(p, c.rd.wait())
}

func (c *tunnelConn) Write(p []byte) (int, error) {
	select {
	case <-c.done:
		return 0, net.ErrClosed
	default:
	}
	return c.out.write(p, c.wd.wait())
}

// Close ends the connection: what was written is still sent (for a moment),
// then the agent is told, and anything waiting to read or write returns.
func (c *tunnelConn) Close() error {
	c.closeOnce.Do(func() {
		close(c.done)
		c.out.closeWrite(io.EOF)
		c.in.closeRead(net.ErrClosed)
	})
	return nil
}

type tunnelAddr struct{}

func (tunnelAddr) Network() string { return "tunnel" }
func (tunnelAddr) String() string  { return "tunnel" }

func (c *tunnelConn) LocalAddr() net.Addr  { return tunnelAddr{} }
func (c *tunnelConn) RemoteAddr() net.Addr { return tunnelAddr{} }

func (c *tunnelConn) SetDeadline(t time.Time) error {
	c.rd.set(t)
	c.wd.set(t)
	return nil
}
func (c *tunnelConn) SetReadDeadline(t time.Time) error  { c.rd.set(t); return nil }
func (c *tunnelConn) SetWriteDeadline(t time.Time) error { c.wd.set(t); return nil }

// byteQueue is a bounded byte buffer between one side that writes and one that
// reads, with deadlines. Every change wakes every waiter.
type byteQueue struct {
	mu      sync.Mutex
	buf     []byte
	max     int
	wclosed bool  // no more bytes come: reads drain, then return rerr
	rerr    error // what a read returns after the drain
	rclosed bool  // nobody reads any more: writes fail with werr
	werr    error
	changed chan struct{} // closed and replaced on every change
}

func newByteQueue(max int) *byteQueue {
	return &byteQueue{max: max, changed: make(chan struct{})}
}

// signalLocked wakes the waiters; the caller holds mu.
func (q *byteQueue) signalLocked() {
	close(q.changed)
	q.changed = make(chan struct{})
}

// closeWrite ends the stream of bytes: a reader gets what is queued and then err.
func (q *byteQueue) closeWrite(err error) {
	q.mu.Lock()
	if !q.wclosed {
		q.wclosed, q.rerr = true, err
		q.signalLocked()
	}
	q.mu.Unlock()
}

// closeRead says nobody reads: a writer fails with err, and what is queued is
// dropped.
func (q *byteQueue) closeRead(err error) {
	q.mu.Lock()
	if !q.rclosed {
		q.rclosed, q.werr = true, err
		q.buf = nil
		q.signalLocked()
	}
	q.mu.Unlock()
}

// write queues all of p, waiting for room; it fails with the deadline's error
// or with the reader's.
func (q *byteQueue) write(p []byte, deadline <-chan struct{}) (int, error) {
	n := 0
	for {
		q.mu.Lock()
		if q.rclosed {
			err := q.werr
			q.mu.Unlock()
			return n, err
		}
		if q.wclosed {
			q.mu.Unlock()
			return n, io.ErrClosedPipe
		}
		if room := q.max - len(q.buf); room > 0 {
			k := min(room, len(p)-n)
			q.buf = append(q.buf, p[n:n+k]...)
			n += k
			q.signalLocked()
		}
		if n == len(p) {
			q.mu.Unlock()
			return n, nil
		}
		wait := q.changed
		q.mu.Unlock()
		select {
		case <-wait:
		case <-deadline:
			return n, os.ErrDeadlineExceeded
		}
	}
}

// read takes up to len(p) bytes, waiting for some; it returns the error of the
// writer's end once the queue is empty.
func (q *byteQueue) read(p []byte, deadline <-chan struct{}) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for {
		q.mu.Lock()
		if q.rclosed {
			err := q.werr
			q.mu.Unlock()
			return 0, err
		}
		if len(q.buf) > 0 {
			n := copy(p, q.buf)
			q.buf = q.buf[n:]
			if len(q.buf) == 0 {
				q.buf = nil
			}
			q.signalLocked()
			q.mu.Unlock()
			return n, nil
		}
		if q.wclosed {
			err := q.rerr
			q.mu.Unlock()
			return 0, err
		}
		wait := q.changed
		q.mu.Unlock()
		select {
		case <-wait:
		case <-deadline:
			return 0, os.ErrDeadlineExceeded
		}
	}
}

// pipeDeadline is a deadline as a channel that closes when it passes, the way
// net.Pipe does it.
type pipeDeadline struct {
	mu     sync.Mutex
	timer  *time.Timer
	cancel chan struct{}
}

func makePipeDeadline() pipeDeadline { return pipeDeadline{cancel: make(chan struct{})} }

// set arms the deadline; a zero time disarms it.
func (d *pipeDeadline) set(t time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.timer != nil && !d.timer.Stop() {
		<-d.cancel // wait for the timer callback to finish and close cancel
	}
	d.timer = nil
	closed := isClosedChan(d.cancel)
	if t.IsZero() {
		if closed {
			d.cancel = make(chan struct{})
		}
		return
	}
	if dur := time.Until(t); dur > 0 {
		if closed {
			d.cancel = make(chan struct{})
		}
		d.timer = time.AfterFunc(dur, func() { close(d.cancel) })
		return
	}
	if !closed {
		close(d.cancel)
	}
}

func (d *pipeDeadline) wait() chan struct{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cancel
}

func isClosedChan(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}
