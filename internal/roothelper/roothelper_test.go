package roothelper

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func startTestServer(t *testing.T, opts Options, register func(*Server)) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "helper.sock")
	opts.SocketPath = sock
	srv := NewServer(opts)
	if register != nil {
		register(srv)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe(ctx)
	}()
	// Wait for socket to appear.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if Available(sock) {
			return sock
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case err := <-errCh:
		t.Fatalf("server exited early: %v", err)
	default:
	}
	t.Fatalf("socket %s did not become available", sock)
	return ""
}

func TestServerAllowsAuthorizedPeer(t *testing.T) {
	uid := uint32(os.Getuid())
	sock := startTestServer(t, Options{AllowedUIDs: []uint32{uid}}, func(s *Server) {
		s.Register(OpSpec{
			Name:  "ping",
			Level: LevelRead,
			Handler: func(_ context.Context, req Request) Response {
				return OKResponse(map[string]string{"id": req.ID})
			},
		})
	})

	c := NewClient(sock)
	resp, err := c.Call(context.Background(), "ping", "node-1", nil)
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if !resp.OK {
		t.Fatalf("expected OK, got code=%s msg=%s", resp.Code, resp.Message)
	}
	var out map[string]string
	if err := json.Unmarshal(resp.Data, &out); err != nil {
		t.Fatalf("unmarshal data: %v", err)
	}
	if out["id"] != "node-1" {
		t.Fatalf("got id=%q, want node-1", out["id"])
	}
}

func TestServerRejectsUnauthorizedPeer(t *testing.T) {
	sock := startTestServer(t, Options{
		AllowedUIDs: []uint32{99999},
		PeerUID:     func(_ *net.UnixConn) (uint32, error) { return 12345, nil },
	}, func(s *Server) {
		s.Register(OpSpec{
			Name:  "ping",
			Level: LevelRead,
			Handler: func(_ context.Context, _ Request) Response {
				t.Fatal("handler must not be called for unauthorized peer")
				return Response{}
			},
		})
	})

	c := NewClient(sock)
	resp, err := c.Call(context.Background(), "ping", "", nil)
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if resp.OK || resp.Code != CodePermissionDenied {
		t.Fatalf("got ok=%v code=%q, want permission_denied", resp.OK, resp.Code)
	}
}

// The refusal is read even when the helper closes before the request is sent:
// the request here is larger than the socket buffer, so the write always fails.
func TestClientReadsRefusalWhenWriteFails(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "helper.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		writeResponse(conn, ErrorResponse(CodePermissionDenied, "no"))
		_ = conn.Close()
	}()

	resp, err := NewClient(sock).Call(context.Background(), "ping", "", strings.Repeat("x", 8<<20))
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if resp.OK || resp.Code != CodePermissionDenied {
		t.Fatalf("got ok=%v code=%q, want permission_denied", resp.OK, resp.Code)
	}
}

func TestServerRejectsUnknownOperation(t *testing.T) {
	uid := uint32(os.Getuid())
	sock := startTestServer(t, Options{AllowedUIDs: []uint32{uid}}, nil)

	c := NewClient(sock)
	resp, err := c.Call(context.Background(), "shell.exec", "", nil)
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if resp.OK || resp.Code != CodeUnknownOperation {
		t.Fatalf("got ok=%v code=%q, want unknown_operation", resp.OK, resp.Code)
	}
}

func TestServerRejectsOversizedRequest(t *testing.T) {
	uid := uint32(os.Getuid())
	sock := startTestServer(t, Options{AllowedUIDs: []uint32{uid}}, nil)

	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer func() { _ = conn.Close() }()

	oversized := `{"op":"ping","id":"` + strings.Repeat("a", maxRequestBytes+100) + `"}` + "\n"
	_, _ = conn.Write([]byte(oversized))
	buf := make([]byte, 4096)
	n, err := conn.Read(buf)
	if err != nil && n == 0 {
		t.Fatalf("Read: %v", err)
	}
	var resp Response
	if err := json.Unmarshal(buf[:n], &resp); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if resp.OK || resp.Code != CodeInvalidRequest {
		t.Fatalf("got ok=%v code=%q, want invalid_request", resp.OK, resp.Code)
	}
}
