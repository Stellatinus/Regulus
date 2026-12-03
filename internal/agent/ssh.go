package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/nodeaccess"
)

// SSH access of the node (docs/node-access.md, "Revision of 2026-12-02"): the
// agent reports whether the node turned it on, passes the key the node's own
// command left in a handoff file to the hub, and relays the bytes of the hub's
// SSH client to the node's sshd. It never decides whether access is on (the
// authorized key file does, written by `regulus node-access enable` as root)
// and never logs or keeps the private key.

const (
	// maxTunnels is how many tunnels one agent relays at once.
	maxTunnels = 4
	// tunnelFrame is the most bytes in one frame, in both directions.
	tunnelFrame = 32 * 1024
	// defaultSSHDialTimeout bounds the connection to the node's sshd.
	defaultSSHDialTimeout = 30 * time.Second
	// tunnelLinger is how long a tunnel waits for the hub to end its side after
	// the agent has sent its last frame.
	tunnelLinger = 5 * time.Second

	errSSHNotEnabled = "ssh access is not enabled on this node"
)

func (a *agent) authorizedKeysPath() string {
	if a.opts.SSHAuthorizedKeys != "" {
		return a.opts.SSHAuthorizedKeys
	}
	return nodeaccess.AuthorizedKeysPath
}

// sshEnabled reports whether the node turned SSH access on.
func (a *agent) sshEnabled() bool { return nodeaccess.AccessEnabled(a.authorizedKeysPath()) }

// sshAccess is the state for Heartbeat.ssh_access.
func (a *agent) sshAccess() *agentv1.SshAccess {
	return &agentv1.SshAccess{Enabled: a.sshEnabled(), Username: nodeaccess.Username, Sshd: a.sshdState()}
}

// sshdStateEvery is how long a reading of the OpenSSH server's state is kept:
// the heartbeat is sent every few seconds, and reading it runs systemctl.
const sshdStateEvery = time.Minute

// sshdState is the state of the node's sshd for Heartbeat.ssh_access.sshd
// (#697), read at most once a minute. A test sets opts.SSHDState to avoid
// touching the machine.
func (a *agent) sshdState() string {
	a.sshdMu.Lock()
	defer a.sshdMu.Unlock()
	if !a.sshdAt.IsZero() && time.Since(a.sshdAt) < sshdStateEvery {
		return a.sshdLast
	}
	read := a.opts.SSHDState
	if read == nil {
		read = func() string {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			return nodeaccess.SshdState(ctx, nodeaccess.RealHost())
		}
	}
	a.sshdLast, a.sshdAt = read(), time.Now()
	return a.sshdLast
}

// sendHandoff sends the handoff file, when there is one that this connection
// has not sent yet (*sent holds the public key of the last one). The file stays
// until the hub confirms it, so a connection that ends first sends it again at
// the next one.
func (a *agent) sendHandoff(stream agentv1.AgentService_ConnectClient, sent *string) error {
	if a.opts.SSHHandoffDir == "" {
		return nil
	}
	h, ok, err := nodeaccess.ReadHandoff(a.opts.SSHHandoffDir)
	if err != nil {
		if a.handoffErrLogged.CompareAndSwap(false, true) {
			a.log.Warn("cannot read the SSH handoff file", "err", err)
		}
		return nil
	}
	a.handoffErrLogged.Store(false)
	if !ok || h.PublicKey == *sent {
		return nil
	}
	msg := &agentv1.SshEnrolled{
		Username:   h.Username,
		PublicKey:  h.PublicKey,
		PrivateKey: []byte(h.PrivateKey),
		HostKey:    h.HostKey,
		Port:       uint32(max(h.Port, 0)),
	}
	if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_SshEnrolled{SshEnrolled: msg}}); err != nil {
		return err
	}
	*sent = h.PublicKey
	a.log.Info("handed the node's SSH access over to the hub", "user", h.Username)
	return nil
}

// ackHandoff deletes the handoff file when the hub says it stored this key.
func (a *agent) ackHandoff(res *agentv1.CommandResult, publicKey string) *agentv1.CommandResult {
	if a.opts.SSHHandoffDir == "" {
		res.Error = "this agent has no SSH handoff directory"
		return res
	}
	h, ok, err := nodeaccess.ReadHandoff(a.opts.SSHHandoffDir)
	switch {
	case err != nil:
		res.Error = err.Error()
	case !ok:
		res.Success = true // already deleted: a repeated confirmation
	case h.PublicKey != publicKey:
		res.Error = "the hub confirmed a different key than the one waiting on this node"
	default:
		if err := nodeaccess.RemoveHandoff(a.opts.SSHHandoffDir); err != nil {
			res.Error = fmt.Sprintf("cannot delete the handoff file: %v", err)
		} else {
			res.Success = true
			a.log.Info("the hub stored the SSH key; the handoff file is deleted")
		}
	}
	return res
}

// sshDialAddr is where this node's sshd listens.
func (a *agent) sshDialAddr() string {
	if a.opts.SSHDialAddr != "" {
		return a.opts.SSHDialAddr
	}
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(nodeaccess.SSHPort("")))
}

// startTunnel handles OpenTunnel beside the main loop: dialing sshd can take
// a while, and the relay lasts as long as the terminal. The result goes to the
// loop through results once the tunnel is open (or failed); the relay goes on
// after it.
func (a *agent) startTunnel(ctx context.Context, id string, ot *agentv1.OpenTunnel, results chan<- *agentv1.CommandResult) {
	deliver := func(res *agentv1.CommandResult) {
		select {
		case results <- res:
		case <-ctx.Done():
		}
	}
	res := &agentv1.CommandResult{CommandId: id}
	if ot.GetTunnelId() == "" {
		res.Error = "the tunnel has no id"
		go deliver(res)
		return
	}
	if !a.sshEnabled() {
		res.Error = errSSHNotEnabled
		go deliver(res)
		return
	}
	if a.tunnels.Add(1) > maxTunnels {
		a.tunnels.Add(-1)
		res.Error = fmt.Sprintf("too many tunnels are open on this node (at most %d)", maxTunnels)
		go deliver(res)
		return
	}
	go func() {
		defer a.tunnels.Add(-1)
		conn, stream, cancel, err := a.openTunnel(ctx, ot.GetTunnelId())
		if err != nil {
			a.log.Warn("cannot open a tunnel to sshd", "err", err)
			res.Error = err.Error()
			deliver(res)
			return
		}
		defer cancel()
		res.Success = true
		deliver(res)
		relay(conn, stream, cancel)
	}()
}

// openTunnel dials sshd first, and only then opens the stream to the hub and
// names the tunnel: a hub that is told about a tunnel always finds sshd behind
// it.
func (a *agent) openTunnel(ctx context.Context, tunnelID string) (net.Conn, agentv1.AgentService_TunnelClient, context.CancelFunc, error) {
	timeout := a.opts.SSHDialTimeout
	if timeout <= 0 {
		timeout = defaultSSHDialTimeout
	}
	addr := a.sshDialAddr()
	d := net.Dialer{Timeout: timeout}
	dialCtx, dialCancel := context.WithTimeout(ctx, timeout)
	defer dialCancel()
	conn, err := d.DialContext(dialCtx, "tcp", addr)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("cannot reach sshd on %s: %w", addr, err)
	}
	tctx, cancel := context.WithCancel(ctx)
	stream, err := a.client.Tunnel(tctx)
	if err != nil {
		cancel()
		_ = conn.Close()
		return nil, nil, nil, fmt.Errorf("cannot open the tunnel stream: %w", err)
	}
	open := &agentv1.TunnelRequest{Frame: &agentv1.TunnelRequest_Open{Open: &agentv1.TunnelOpen{TunnelId: tunnelID}}}
	if err := stream.Send(open); err != nil {
		cancel()
		_ = conn.Close()
		return nil, nil, nil, fmt.Errorf("cannot open the tunnel stream: %w", err)
	}
	return conn, stream, cancel, nil
}

// relay copies bytes between the node's sshd and the hub until either side
// ends, then closes both. Frames are at most tunnelFrame bytes and nothing is
// queued beyond the one buffer of each direction: Send blocks while the hub is
// slow (gRPC flow control), and Write blocks while sshd is, so a fast side
// cannot make the agent hold more.
func relay(conn net.Conn, stream agentv1.AgentService_TunnelClient, cancel context.CancelFunc) {
	var wg sync.WaitGroup
	wg.Add(2)

	// sshd -> hub. This goroutine is the only sender on the stream.
	go func() {
		defer wg.Done()
		buf := make([]byte, tunnelFrame)
		reason := ""
		for {
			n, err := conn.Read(buf)
			if n > 0 {
				frame := &agentv1.TunnelRequest{Frame: &agentv1.TunnelRequest_Data{Data: buf[:n]}}
				if serr := stream.Send(frame); serr != nil {
					reason = "" // the hub is gone; nothing to tell it
					break
				}
			}
			if err != nil {
				if !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
					reason = "sshd: " + err.Error()
				}
				break
			}
		}
		_ = conn.Close()
		_ = stream.Send(&agentv1.TunnelRequest{Frame: &agentv1.TunnelRequest_Close{Close: reason}})
		_ = stream.CloseSend()
		// The hub ends its side when it sees the close; do not wait for ever.
		time.AfterFunc(tunnelLinger, cancel)
	}()

	// hub -> sshd.
	go func() {
		defer wg.Done()
		// Whatever ended this direction, the tunnel is over: close sshd's side
		// and the stream.
		defer cancel()
		defer func() { _ = conn.Close() }()
		for {
			msg, err := stream.Recv()
			if err != nil {
				return
			}
			switch f := msg.GetFrame().(type) {
			case *agentv1.TunnelResponse_Data:
				d := f.Data
				if len(d) > tunnelFrame {
					return // the contract says at most 32 KiB; a bigger frame is a broken hub
				}
				if _, err := conn.Write(d); err != nil {
					return
				}
			case *agentv1.TunnelResponse_Close:
				return
			}
		}
	}()

	wg.Wait()
}
