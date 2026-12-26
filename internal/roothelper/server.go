package roothelper

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Options configures the unified root helper server.
type Options struct {
	// SocketPath is the Unix socket path when not socket-activated by systemd.
	SocketPath string
	// AllowedUIDs lists the OS user IDs permitted to call the helper.
	// If empty, DefaultAllowedUIDs() is used (the regulus user, or current UID
	// when running unprivileged in tests).
	AllowedUIDs []uint32
	// PeerUID overrides SO_PEERCRED inspection in tests when non-nil.
	PeerUID func(conn *net.UnixConn) (uint32, error)
}

// DefaultAllowedUIDs resolves the UID of the unprivileged "regulus" user
// (and root UID 0 for administrative CLI/test calls). If "regulus" does not
// exist (e.g. in a dev/test container), it allows the current process UID.
func DefaultAllowedUIDs() []uint32 {
	uids := []uint32{0}
	if u, err := user.Lookup("regulus"); err == nil {
		if id, err := strconv.ParseUint(u.Uid, 10, 32); err == nil {
			uids = append(uids, uint32(id))
			return uids
		}
	}
	cur := uint32(os.Getuid())
	if cur != 0 {
		uids = append(uids, cur)
	}
	return uids
}

// Server serves a closed set of privileged operations over a Unix domain socket.
type Server struct {
	opts    Options
	allowed map[uint32]bool
	mu      sync.RWMutex
	ops     map[string]OpSpec

	// holds and draining are Hold and Drain's state.
	holdMu   sync.Mutex
	holds    int
	draining bool
}

// NewServer creates a Server with the given options.
func NewServer(opts Options) *Server {
	if opts.SocketPath == "" {
		opts.SocketPath = DefaultSocketPath
	}
	allowedList := opts.AllowedUIDs
	if len(allowedList) == 0 {
		allowedList = DefaultAllowedUIDs()
	}
	allowed := make(map[uint32]bool, len(allowedList))
	for _, uid := range allowedList {
		allowed[uid] = true
	}
	if opts.PeerUID == nil {
		opts.PeerUID = peerUID
	}
	return &Server{
		opts:    opts,
		allowed: allowed,
		ops:     make(map[string]OpSpec),
	}
}

// Register adds a named operation to the closed registry.
func (s *Server) Register(spec OpSpec) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ops[spec.Name] = spec
}

// Operations returns a copy of the registered operation specs.
func (s *Server) Operations() []OpSpec {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]OpSpec, 0, len(s.ops))
	for _, op := range s.ops {
		out = append(out, op)
	}
	return out
}

// Hold marks a piece of work that must not be interrupted by a restart of the
// helper, such as an operation that goes on after its answer. release ends it
// and may be called once. ok is false while the server is draining: the work
// must then be refused, not started.
func (s *Server) Hold() (release func(), ok bool) {
	s.holdMu.Lock()
	defer s.holdMu.Unlock()
	if s.draining {
		return nil, false
	}
	s.holds++
	var once sync.Once
	return func() {
		once.Do(func() {
			s.holdMu.Lock()
			s.holds--
			s.holdMu.Unlock()
		})
	}, true
}

// Drain refuses new held work and waits for what is running to end. It is
// called before the helper is restarted. When ctx ends first, the server takes
// work again and the error says so.
func (s *Server) Drain(ctx context.Context) error {
	s.holdMu.Lock()
	s.draining = true
	s.holdMu.Unlock()
	for {
		s.holdMu.Lock()
		n := s.holds
		s.holdMu.Unlock()
		if n == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			s.holdMu.Lock()
			s.draining = false
			s.holdMu.Unlock()
			return fmt.Errorf("%d operations still running: %w", n, ctx.Err())
		case <-time.After(drainPoll):
		}
	}
}

const drainPoll = 100 * time.Millisecond

// ListenAndServe opens the socket (using systemd LISTEN_FDS if present, or
// binding SocketPath otherwise) and serves until ctx is cancelled.
func (s *Server) ListenAndServe(ctx context.Context) error {
	ln, activated, err := s.listen()
	if err != nil {
		return err
	}
	defer func() {
		_ = ln.Close()
		if !activated {
			_ = os.Remove(s.opts.SocketPath)
		}
	}()
	return s.Serve(ctx, ln)
}

func (s *Server) listen() (*net.UnixListener, bool, error) {
	if ln, ok, err := listenSystemdFDs(); err != nil {
		return nil, false, err
	} else if ok {
		return ln, true, nil
	}
	if err := os.MkdirAll(filepath.Dir(s.opts.SocketPath), 0o755); err != nil {
		return nil, false, fmt.Errorf("create socket dir: %w", err)
	}
	_ = os.Remove(s.opts.SocketPath)
	addr := &net.UnixAddr{Name: s.opts.SocketPath, Net: "unix"}
	ln, err := net.ListenUnix("unix", addr)
	if err != nil {
		return nil, false, fmt.Errorf("listen unix %s: %w", s.opts.SocketPath, err)
	}
	if err := os.Chmod(s.opts.SocketPath, 0o660); err != nil {
		_ = ln.Close()
		return nil, false, fmt.Errorf("chmod socket: %w", err)
	}
	return ln, false, nil
}

// listenSystemdFDs checks LISTEN_PID and LISTEN_FDS per systemd sd_listen_fds(3).
func listenSystemdFDs() (*net.UnixListener, bool, error) {
	pidStr := os.Getenv("LISTEN_PID")
	fdsStr := os.Getenv("LISTEN_FDS")
	if pidStr == "" || fdsStr == "" {
		return nil, false, nil
	}
	pid, err := strconv.Atoi(pidStr)
	if err != nil || pid != os.Getpid() {
		return nil, false, nil
	}
	fds, err := strconv.Atoi(fdsStr)
	if err != nil || fds < 1 {
		return nil, false, nil
	}
	// fd 3 is SD_LISTEN_FDS_START.
	f := os.NewFile(3, "systemd-helper-socket")
	if f == nil {
		return nil, false, errors.New("systemd socket fd 3 is nil")
	}
	ln, err := net.FileListener(f)
	_ = f.Close()
	if err != nil {
		return nil, false, fmt.Errorf("file listener from fd 3: %w", err)
	}
	uln, ok := ln.(*net.UnixListener)
	if !ok {
		_ = ln.Close()
		return nil, false, errors.New("systemd fd 3 is not a unix socket")
	}
	return uln, true, nil
}

// Serve accepts connections on ln until ctx is cancelled.
func (s *Server) Serve(ctx context.Context, ln *net.UnixListener) error {
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	for {
		conn, err := ln.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go s.handleConn(ctx, conn)
	}
}

func (s *Server) handleConn(ctx context.Context, conn *net.UnixConn) {
	defer func() { _ = conn.Close() }()

	uid, err := s.opts.PeerUID(conn)
	if err != nil {
		refuse(conn, ErrorResponse(CodePermissionDenied, fmt.Sprintf("peer credential check failed: %v", err)))
		return
	}
	if !s.allowed[uid] {
		refuse(conn, ErrorResponse(CodePermissionDenied, fmt.Sprintf("uid %d is not allowed to call root helper", uid)))
		return
	}

	r := io.LimitReader(conn, maxRequestBytes+1)
	line, err := bufio.NewReader(r).ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		writeResponse(conn, ErrorResponse(CodeInvalidRequest, fmt.Sprintf("read request: %v", err)))
		return
	}
	if len(line) > maxRequestBytes {
		writeResponse(conn, ErrorResponse(CodeInvalidRequest, "request exceeds maximum size"))
		return
	}
	var req Request
	if err := json.Unmarshal(line, &req); err != nil {
		writeResponse(conn, ErrorResponse(CodeInvalidRequest, fmt.Sprintf("invalid json request: %v", err)))
		return
	}
	if req.Op == "" {
		writeResponse(conn, ErrorResponse(CodeInvalidRequest, "missing operation name"))
		return
	}

	s.mu.RLock()
	spec, ok := s.ops[req.Op]
	s.mu.RUnlock()
	if !ok {
		writeResponse(conn, ErrorResponse(CodeUnknownOperation, fmt.Sprintf("unknown operation %q", req.Op), req.Op))
		return
	}

	resp := spec.Handler(ctx, req)
	writeResponse(conn, resp)
}

// refuse answers a peer that is not allowed to call, then takes in what it
// sends, without looking at it: closing while the peer is still writing gives
// it a broken pipe instead of the answer. Bounded in size and time (ENG-6).
func refuse(conn *net.UnixConn, resp Response) {
	writeResponse(conn, resp)
	_ = conn.SetReadDeadline(time.Now().Add(refuseDrain))
	_, _ = bufio.NewReader(io.LimitReader(conn, maxRequestBytes)).ReadSlice('\n')
}

// refuseDrain is how long a refused peer has to finish sending its request.
const refuseDrain = time.Second

func writeResponse(w io.Writer, resp Response) {
	data, err := json.Marshal(resp)
	if err != nil {
		data = []byte(`{"ok":false,"code":"helper_operation_failed","message":"marshal error"}`)
	}
	data = append(data, '\n')
	_, _ = w.Write(data)
}
