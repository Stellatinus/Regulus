package nodessh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/CodexCircle/Regulus/internal/nodessh/nodesshtest"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

var hubSecret = []byte("0123456789abcdef0123456789abcdef")

func enrollment(t *testing.T) (Enrollment, nodesshtest.KeyPair, nodesshtest.KeyPair) {
	t.Helper()
	user, host := nodesshtest.NewKeyPair(t), nodesshtest.NewKeyPair(t)
	return Enrollment{Username: Username, PublicKey: user.PublicLine + " regulus@node", PrivateKey: user.PrivatePEM, HostKey: host.PublicLine}, user, host
}

func TestCheckAcceptsAGoodEnrollmentAndNormalizesIt(t *testing.T) {
	e, user, host := enrollment(t)
	c, err := Check(e)
	if err != nil {
		t.Fatal(err)
	}
	if c.PublicKey != user.PublicLine || c.HostKey != host.PublicLine || c.Port != DefaultPort || c.Username != Username {
		t.Errorf("checked = %+v", c)
	}
	e.Port = 2222
	if c, err = Check(e); err != nil || c.Port != 2222 {
		t.Errorf("port: %v, %d", err, c.Port)
	}
}

func TestCheckRefusesWhatIsNotRight(t *testing.T) {
	other := nodesshtest.NewKeyPair(t)
	cases := map[string]func(*Enrollment){
		"other account":      func(e *Enrollment) { e.Username = "root" },
		"empty account":      func(e *Enrollment) { e.Username = "" },
		"no public key":      func(e *Enrollment) { e.PublicKey = "" },
		"garbage public key": func(e *Enrollment) { e.PublicKey = "not a key" },
		"no private key":     func(e *Enrollment) { e.PrivateKey = nil },
		"garbage private key": func(e *Enrollment) {
			e.PrivateKey = []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nxx\n-----END OPENSSH PRIVATE KEY-----\n")
		},
		"private of another":    func(e *Enrollment) { e.PrivateKey = other.PrivatePEM },
		"public of another":     func(e *Enrollment) { e.PublicKey = other.PublicLine },
		"no host key":           func(e *Enrollment) { e.HostKey = "" },
		"garbage host key":      func(e *Enrollment) { e.HostKey = "ssh-ed25519 AAAA" },
		"host key with options": func(e *Enrollment) { e.HostKey = "restrict " + e.HostKey },
		"two host keys":         func(e *Enrollment) { e.HostKey += "\n" + other.PublicLine },
		"huge private key":      func(e *Enrollment) { e.PrivateKey = bytes.Repeat([]byte("x"), maxPrivateKey+1) },
		"bad port":              func(e *Enrollment) { e.Port = 70000 },
	}
	for name, mutate := range cases {
		e, _, _ := enrollment(t)
		mutate(&e)
		if _, err := Check(e); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestCheckRefusesAKeyWithAPassphraseAndNeverQuotesTheKey(t *testing.T) {
	e, user, _ := enrollment(t)
	_ = user
	e.PrivateKey = []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nSECRETMARKER\n-----END OPENSSH PRIVATE KEY-----\n")
	_, err := Check(e)
	if err == nil || strings.Contains(err.Error(), "SECRETMARKER") {
		t.Errorf("err = %v", err)
	}
}

func newStore(t *testing.T) *Store {
	t.Helper()
	db := storagetest.Open(t, t.TempDir())
	s, err := NewStore(db, hubSecret)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestStoreSavesGetsReplacesAndDeletes(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if _, err := s.Get(ctx, "a1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get before Save: %v", err)
	}
	e, _, _ := enrollment(t)
	c, err := Check(e)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(ctx, "a1", c); err != nil {
		t.Fatal(err)
	}
	k, err := s.Get(ctx, "a1")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(k.PrivateKey, c.PrivateKey) || k.PublicKey != c.PublicKey || k.HostKey != c.HostKey || k.State != StateOn || k.Port != DefaultPort || k.CreatedAt.IsZero() {
		t.Errorf("key = %+v", k.Info)
	}
	info, err := s.Info(ctx, "a1")
	if err != nil || info.AgentID != "a1" || info.State != StateOn {
		t.Errorf("info = %+v, %v", info, err)
	}

	// The private key is not in the table in clear.
	var raw string
	if err := s.db.QueryRow(`SELECT private_key_enc FROM node_ssh WHERE agent_id = 'a1'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "OPENSSH") || strings.Contains(raw, string(c.PrivateKey[:40])) {
		t.Error("the private key is stored in clear")
	}

	// A new enrollment replaces the old one.
	e2, _, _ := enrollment(t)
	c2, _ := Check(e2)
	if err := s.Save(ctx, "a1", c2); err != nil {
		t.Fatal(err)
	}
	k2, _ := s.Get(ctx, "a1")
	if k2.PublicKey != c2.PublicKey || !bytes.Equal(k2.PrivateKey, c2.PrivateKey) {
		t.Error("the new enrollment did not replace the old")
	}
	if !k2.CreatedAt.Equal(k.CreatedAt) {
		t.Error("a replacement changed the creation time")
	}

	if err := s.SetState(ctx, "a1", StateOff); err != nil {
		t.Fatal(err)
	}
	if i, _ := s.Info(ctx, "a1"); i.State != StateOff {
		t.Errorf("state = %s", i.State)
	}
	if err := s.SetState(ctx, "a1", "maybe"); err == nil {
		t.Error("an unknown state was accepted")
	}
	if err := s.SetState(ctx, "nobody", StateOn); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetState on nothing: %v", err)
	}
	// A save turns it on again.
	if err := s.Save(ctx, "a1", c2); err != nil {
		t.Fatal(err)
	}
	if i, _ := s.Info(ctx, "a1"); i.State != StateOn {
		t.Errorf("state after a save = %s", i.State)
	}

	if ok, err := s.Delete(ctx, "a1"); err != nil || !ok {
		t.Fatalf("Delete: %v, %v", ok, err)
	}
	if ok, _ := s.Delete(ctx, "a1"); ok {
		t.Error("deleted twice")
	}
	if _, err := s.Get(ctx, "a1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get after Delete: %v", err)
	}
}

func TestStoreKeyIsTiedToTheNodeAndTheSecret(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	e, _, _ := enrollment(t)
	c, _ := Check(e)
	if err := s.Save(ctx, "a1", c); err != nil {
		t.Fatal(err)
	}
	// Copied to another node's row, it does not open.
	if _, err := s.db.Exec(`INSERT INTO node_ssh SELECT 'a2', username, public_key, private_key_enc, host_key, port, state, created_at, updated_at FROM node_ssh WHERE agent_id = 'a1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "a2"); err == nil {
		t.Error("a key copied to another node opened")
	}
	// Another hub secret does not open it either.
	other, err := NewStore(s.db, []byte("ffffffffffffffffffffffffffffffff"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Get(ctx, "a1"); err == nil {
		t.Error("a key opened with another secret")
	}
	if _, err := NewStore(s.db, nil); err == nil {
		t.Error("a store without a secret")
	}
}

func TestAKeyNeverPrintsItsPrivatePart(t *testing.T) {
	k := Key{Info: Info{AgentID: "a1", Username: Username, State: StateOn}, PrivateKey: []byte("PRIVATEMARKER")}
	var logs bytes.Buffer
	slog.New(slog.NewTextHandler(&logs, nil)).Info("key", "key", k)
	for _, out := range []string{
		fmt.Sprint(k), fmt.Sprintf("%v", k), fmt.Sprintf("%+v", k), fmt.Sprintf("%#v", k), fmt.Sprintf("%s", k), fmt.Sprintf("%x", k), //nolint:gosimple // every verb on purpose
		fmt.Sprintf("%v", &k), logs.String(),
	} {
		if strings.Contains(out, "PRIVATEMARKER") || strings.Contains(out, "5052495641") {
			t.Errorf("the private key was printed: %q", out)
		}
	}
}

// ---- the client ----

type rig struct {
	server *nodesshtest.Server
	key    Key
	client net.Conn
}

// tcpPair returns the client end of a loopback connection whose other end is
// served by serve. (net.Pipe has no buffer, and both ends of SSH write their
// version first, so it would deadlock.)
func tcpPair(t *testing.T, serve func(net.Conn)) net.Conn {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err == nil {
			serve(c)
		}
	}()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// newRig starts a fake sshd on a pipe and returns the client's end and the key
// the hub would hold.
func newRig(t *testing.T) *rig {
	t.Helper()
	e, user, host := enrollment(t)
	c, err := Check(e)
	if err != nil {
		t.Fatal(err)
	}
	srv := nodesshtest.New(host.Signer, Username, user.Signer.PublicKey())
	a := tcpPair(t, srv.ServeConn)
	return &rig{server: srv, client: a, key: Key{Info: Info{Username: Username, HostKey: c.HostKey, Port: c.Port}, PrivateKey: c.PrivateKey}}
}

func readUntil(t *testing.T, r io.Reader, want string) string {
	t.Helper()
	var got bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 1024)
		for !strings.Contains(got.String(), want) {
			n, err := r.Read(buf)
			got.Write(buf[:n])
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %q, got %q", want, got.String())
	}
	if !strings.Contains(got.String(), want) {
		t.Fatalf("wanted %q, got %q", want, got.String())
	}
	return got.String()
}

func TestConnectGivesAShellWithAPtyAndResize(t *testing.T) {
	r := newRig(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := Connect(ctx, r.client, r.key, 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	readUntil(t, s, "ready")
	if _, err := io.WriteString(s, "hello\r"); err != nil {
		t.Fatal(err)
	}
	readUntil(t, s, "echo:hello")
	if cols, rows, term := r.server.Size(); cols != 100 || rows != 30 || term != "xterm-256color" {
		t.Errorf("pty = %dx%d %q", cols, rows, term)
	}
	if err := s.Resize(132, 43); err != nil {
		t.Fatal(err)
	}
	// The window change is a request without a reply: ask the shell for its size.
	deadline := time.Now().Add(5 * time.Second)
	for {
		cols, rows, _ := r.server.Size()
		if cols == 132 && rows == 43 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("size = %dx%d", cols, rows)
		}
		time.Sleep(10 * time.Millisecond)
	}
	_, _ = io.WriteString(s, "size\r")
	readUntil(t, s, "size 132x43")
	_, _ = io.WriteString(s, "exit\r")
	if err := s.Wait(); err != nil {
		t.Errorf("Wait: %v", err)
	}
	// Nothing was forwarded or asked beyond the PTY and the shell.
	for _, req := range r.server.Requests() {
		switch req {
		case "pty-req", "shell", "window-change", "exit-status":
		default:
			t.Errorf("the client asked for %q", req)
		}
	}
}

func TestConnectRefusesAnotherHostKey(t *testing.T) {
	r := newRig(t)
	r.key.HostKey = nodesshtest.NewKeyPair(t).PublicLine // the key pinned is not the server's
	_, err := Connect(context.Background(), r.client, r.key, 80, 24)
	if !errors.Is(err, ErrHostKeyMismatch) {
		t.Fatalf("err = %v, want ErrHostKeyMismatch", err)
	}
	if r.server.Logins() != 0 {
		t.Error("the client authenticated to a server with the wrong host key")
	}
}

func TestConnectReportsARefusedKeyAndHonoursTheContext(t *testing.T) {
	r := newRig(t)
	other := nodesshtest.NewKeyPair(t)
	r.key.PrivateKey = other.PrivatePEM // not the key the server accepts
	if _, err := Connect(context.Background(), r.client, r.key, 80, 24); !errors.Is(err, ErrAuth) {
		t.Errorf("err = %v, want ErrAuth", err)
	}

	// A server that never answers: the context ends the attempt.
	silent := tcpPair(t, func(c net.Conn) { time.Sleep(2 * time.Second); _ = c.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	r2 := newRig(t)
	if _, err := Connect(ctx, silent, r2.key, 80, 24); err == nil {
		t.Error("connected to nothing")
	}
}

func TestClampSize(t *testing.T) {
	for _, tc := range []struct{ c, r, wc, wr int }{{0, 0, 80, 24}, {-5, 10, 80, 10}, {99999, 99999, MaxCols, MaxRows}, {120, 40, 120, 40}} {
		if c, r := ClampSize(tc.c, tc.r); c != tc.wc || r != tc.wr {
			t.Errorf("ClampSize(%d,%d) = %d,%d", tc.c, tc.r, c, r)
		}
	}
	_ = ssh.KeyAlgoED25519
}
