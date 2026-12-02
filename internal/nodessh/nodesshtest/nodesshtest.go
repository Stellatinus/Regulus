// Package nodesshtest is for tests only: an SSH server that stands for the
// sshd of a node. It accepts one public key, grants a PTY and a shell that is a
// few lines of Go (it echoes what it is typed, reports its window size, and can
// print a lot or exit), and records the requests it received so a test can
// check what the client did not ask for. It never runs a real shell and is
// never linked into the hub.
package nodesshtest

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
)

// KeyPair is an ed25519 key in the forms a node hands over.
type KeyPair struct {
	// PrivatePEM is the OpenSSH private key without a passphrase.
	PrivatePEM []byte
	// PublicLine is the OpenSSH public key line, with no trailing newline.
	PublicLine string
	Signer     ssh.Signer
}

// NewKeyPair makes an ed25519 key pair.
func NewKeyPair(tb testing.TB) KeyPair {
	tb.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		tb.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		tb.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		tb.Fatal(err)
	}
	sp, err := ssh.NewPublicKey(pub)
	if err != nil {
		tb.Fatal(err)
	}
	return KeyPair{
		PrivatePEM: pem.EncodeToMemory(block),
		PublicLine: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sp))),
		Signer:     signer,
	}
}

// Server is the fake sshd.
type Server struct {
	hostKey    ssh.Signer
	authorized ssh.PublicKey
	user       string

	mu       sync.Mutex
	requests []string
	cols     int
	rows     int
	term     string
	logins   int
	wg       sync.WaitGroup
}

// New makes a server that accepts user with the public key and presents
// hostKey.
func New(hostKey ssh.Signer, user string, authorized ssh.PublicKey) *Server {
	return &Server{hostKey: hostKey, user: user, authorized: authorized}
}

// Requests lists the kinds of the channel and global requests received, in
// order ("pty-req", "shell", "window-change", and anything else a client
// asked for).
func (s *Server) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...)
}

// Size is the last window size the client set, and the TERM it asked for.
func (s *Server) Size() (cols, rows int, term string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cols, s.rows, s.term
}

// Logins counts the successful logins.
func (s *Server) Logins() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.logins
}

func (s *Server) note(kind string) {
	s.mu.Lock()
	s.requests = append(s.requests, kind)
	s.mu.Unlock()
}

// Serve accepts connections on ln until it is closed.
func (s *Server) Serve(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go s.ServeConn(c)
	}
}

// ServeConn serves one connection and returns when it ends.
func (s *Server) ServeConn(c net.Conn) {
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if meta.User() == s.user && bytes.Equal(key.Marshal(), s.authorized.Marshal()) {
				return nil, nil
			}
			return nil, fmt.Errorf("key refused")
		},
	}
	cfg.AddHostKey(s.hostKey)
	conn, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		_ = c.Close()
		return
	}
	defer func() { _ = conn.Close() }()
	s.mu.Lock()
	s.logins++
	s.mu.Unlock()
	go func() {
		for r := range reqs {
			s.note("global:" + r.Type)
			if r.WantReply {
				_ = r.Reply(false, nil)
			}
		}
	}()
	for ch := range chans {
		if ch.ChannelType() != "session" {
			s.note("channel:" + ch.ChannelType())
			_ = ch.Reject(ssh.UnknownChannelType, "no")
			continue
		}
		channel, requests, err := ch.Accept()
		if err != nil {
			return
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.session(channel, requests)
		}()
	}
}

func (s *Server) session(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer func() { _ = ch.Close() }()
	started := make(chan struct{})
	var once sync.Once
	go func() {
		for r := range reqs {
			s.note(r.Type)
			switch r.Type {
			case "pty-req":
				var p struct {
					Term          string
					Cols, Rows    uint32
					Width, Height uint32
					Modes         string
				}
				if ssh.Unmarshal(r.Payload, &p) == nil {
					s.mu.Lock()
					s.term, s.cols, s.rows = p.Term, int(p.Cols), int(p.Rows)
					s.mu.Unlock()
				}
				_ = r.Reply(true, nil)
			case "window-change":
				var p struct{ Cols, Rows, Width, Height uint32 }
				if ssh.Unmarshal(r.Payload, &p) == nil {
					s.mu.Lock()
					s.cols, s.rows = int(p.Cols), int(p.Rows)
					s.mu.Unlock()
				}
			case "shell":
				_ = r.Reply(true, nil)
				once.Do(func() { close(started) })
			default:
				if r.WantReply {
					_ = r.Reply(false, nil)
				}
			}
		}
	}()
	<-started
	_, _ = io.WriteString(ch, "ready\r\n$ ")
	var line []byte
	buf := make([]byte, 4096)
	for {
		n, err := ch.Read(buf)
		for _, b := range buf[:n] {
			if b != '\r' && b != '\n' {
				line = append(line, b)
				continue
			}
			cmd := strings.TrimSpace(string(line))
			line = line[:0]
			switch {
			case cmd == "":
			case cmd == "exit":
				_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
				return
			case cmd == "size":
				s.mu.Lock()
				_, _ = fmt.Fprintf(ch, "size %dx%d\r\n", s.cols, s.rows)
				s.mu.Unlock()
			case cmd == "big":
				_, _ = ch.Write(bytes.Repeat([]byte("0123456789abcdef"), 6400)) // 100 KiB
				_, _ = io.WriteString(ch, "\r\nbig done\r\n")
			default:
				_, _ = fmt.Fprintf(ch, "echo:%s\r\n", cmd)
			}
			_, _ = io.WriteString(ch, "$ ")
		}
		if err != nil {
			return
		}
	}
}
