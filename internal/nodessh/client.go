package nodessh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// ErrHostKeyMismatch is returned by Connect when the node's sshd presents a
// host key other than the one pinned at enrollment: the session is refused.
var ErrHostKeyMismatch = errors.New("the host key of the node is not the one stored at enrollment")

// ErrAuth is returned by Connect when the node refused the key.
var ErrAuth = errors.New("the node refused the SSH key")

// TerminalType is the TERM the hub asks for.
const TerminalType = "xterm-256color"

// handshakeTimeout bounds the SSH handshake and the start of the shell.
const handshakeTimeout = 20 * time.Second

// Bounds of a terminal size; a browser that sends more is clamped.
const (
	MaxCols = 500
	MaxRows = 200
)

// ClampSize makes a terminal size usable: at least 1x1 (80x24 when zero) and
// at most MaxCols x MaxRows.
func ClampSize(cols, rows int) (int, int) {
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	return min(cols, MaxCols), min(rows, MaxRows)
}

// Session is a shell on a node: the bytes of its terminal, a way to change
// the size of the terminal, and a way to end it.
type Session struct {
	client *ssh.Client
	sess   *ssh.Session
	stdin  io.WriteCloser
	stdout io.Reader

	closeOnce sync.Once
}

// Connect logs in over conn (the tunnel to the node's sshd) as the account of
// the key, with its private key, and starts a shell on a PTY of cols x rows.
// The node's host key must be the one stored in key (ErrHostKeyMismatch
// otherwise). Nothing is forwarded: no agent, no port, no X11, and a channel
// the node opens is refused. conn is closed when Connect fails or the Session
// is closed.
func Connect(ctx context.Context, conn net.Conn, key Key, cols, rows int) (*Session, error) {
	ok := false
	defer func() {
		if !ok {
			_ = conn.Close()
		}
	}()
	signer, err := ssh.ParsePrivateKey(key.PrivateKey)
	if err != nil {
		return nil, errors.New("the stored SSH key does not parse")
	}
	pinned, err := parseOne(key.HostKey)
	if err != nil {
		return nil, errors.New("the stored host key does not parse")
	}
	var mismatch bool
	cfg := &ssh.ClientConfig{
		User: key.Username,
		Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: func(_ string, _ net.Addr, presented ssh.PublicKey) error {
			if !bytes.Equal(presented.Marshal(), pinned.Marshal()) {
				mismatch = true
				return ErrHostKeyMismatch
			}
			return nil
		},
		HostKeyAlgorithms: hostKeyAlgorithms(pinned),
		ClientVersion:     "SSH-2.0-Regulus",
		Timeout:           handshakeTimeout,
	}

	// The handshake runs under a deadline, and ends when ctx does.
	_ = conn.SetDeadline(time.Now().Add(handshakeTimeout))
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	addr := "node:" + fmt.Sprint(key.Port)
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		switch {
		case mismatch:
			return nil, ErrHostKeyMismatch
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case isAuthFailure(err):
			return nil, ErrAuth
		}
		return nil, fmt.Errorf("ssh handshake: %w", err)
	}
	client := ssh.NewClient(c, chans, reqs) // a channel the node opens is rejected: no handler is registered
	defer func() {
		if !ok {
			_ = client.Close()
		}
	}()
	sess, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("ssh session: %w", err)
	}
	cols, rows = ClampSize(cols, rows)
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 38400, ssh.TTY_OP_OSPEED: 38400}
	if err := sess.RequestPty(TerminalType, rows, cols, modes); err != nil {
		return nil, fmt.Errorf("ssh pty: %w", err)
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := sess.Shell(); err != nil {
		return nil, fmt.Errorf("ssh shell: %w", err)
	}
	_ = conn.SetDeadline(time.Time{})
	ok = true
	return &Session{client: client, sess: sess, stdin: stdin, stdout: stdout}, nil
}

func hostKeyAlgorithms(k ssh.PublicKey) []string {
	if k.Type() == ssh.KeyAlgoRSA {
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	}
	return []string{k.Type()}
}

func isAuthFailure(err error) bool {
	return err != nil && bytes.Contains([]byte(err.Error()), []byte("unable to authenticate"))
}

// Read reads the terminal output of the shell (its stdout and stderr, which a
// PTY merges). It returns io.EOF when the shell ends.
func (s *Session) Read(p []byte) (int, error) { return s.stdout.Read(p) }

// Write sends keystrokes to the shell.
func (s *Session) Write(p []byte) (int, error) { return s.stdin.Write(p) }

// Resize tells the node the terminal changed size.
func (s *Session) Resize(cols, rows int) error {
	cols, rows = ClampSize(cols, rows)
	return s.sess.WindowChange(rows, cols)
}

// Wait waits for the shell to end and returns nil for a normal exit.
func (s *Session) Wait() error {
	err := s.sess.Wait()
	var exit *ssh.ExitError
	if errors.As(err, &exit) || errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

// Close ends the shell and the connection. It is safe to call twice.
func (s *Session) Close() error {
	var err error
	s.closeOnce.Do(func() {
		_ = s.sess.Close()
		err = s.client.Close()
	})
	return err
}
