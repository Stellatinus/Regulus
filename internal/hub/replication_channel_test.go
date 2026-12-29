package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/CodexCircle/Regulus/internal/auth"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/storage"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

func TestReplicationServiceRefusesUnpairedAndNonReplicationCerts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := startRemoteHub(t)
	creds := enrollNew(t, h, "agent-1")

	// 1. Before any redundant hub is paired, ReplicationService is off (SEC-1).
	conn, err := creds.Dial(h.AgentAddr())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()

	_, err = agentv1.NewReplicationServiceClient(conn).Ping(ctx, &agentv1.ReplicationPingRequest{HubId: creds.AgentID})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("unpaired Ping code = %v (err=%v), want PermissionDenied", status.Code(err), err)
	}

	// 2. Even after a redundant hub is paired, an agent certificate is refused.
	if err := storage.PairReplicationPeer(ctx, h.db, "other-hub", time.Now()); err != nil {
		t.Fatal(err)
	}
	_, err = agentv1.NewReplicationServiceClient(conn).Ping(ctx, &agentv1.ReplicationPingRequest{HubId: creds.AgentID})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("agent cert Ping code = %v (err=%v), want PermissionDenied", status.Code(err), err)
	}
}

func TestPromotionTokenBoundToAgentAndKeyAndNeedsStepUp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := startRemoteHub(t)
	credsA := enrollNew(t, h, "standby-a")
	credsB := enrollNew(t, h, "standby-b")

	matA, err := NewPromotionMaterial(credsA.AgentID)
	if err != nil {
		t.Fatal(err)
	}

	admin := newAPI(t, h, auth.RoleAdmin)
	// An API token cannot pass step-up (SEC-4, SEC-5) and must be refused on /api/redundancy/pair.
	tokRec := admin.do("POST", "/api/tokens", map[string]any{
		"name":        "no-stepup",
		"permissions": []string{auth.PermServersManage},
	})
	if tokRec.Code != http.StatusCreated {
		t.Fatalf("create token: %d %s", tokRec.Code, tokRec.Body)
	}
	var tokBody struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(tokRec.Body.Bytes(), &tokBody); err != nil {
		t.Fatal(err)
	}
	noStepReq := httptest.NewRequest("POST", "/api/redundancy/pair", bytes.NewReader([]byte(`{"agent_id":"`+credsA.AgentID+`","token":"`+matA.Token+`","key_fingerprint":"`+matA.KeyFingerprint+`"}`)))
	noStepReq.Header.Set("Content-Type", "application/json")
	noStepReq.Header.Set("Authorization", "Bearer "+tokBody.Token)
	noStepRec := httptest.NewRecorder()
	admin.handler.ServeHTTP(noStepRec, noStepReq)
	if noStepRec.Code != http.StatusForbidden {
		t.Fatalf("without step-up: status = %d, want 403", noStepRec.Code)
	}

	// Step-up session succeeds.
	if rec := admin.do("POST", "/api/redundancy/pair", map[string]string{
		"agent_id":        credsA.AgentID,
		"token":           matA.Token,
		"key_fingerprint": matA.KeyFingerprint,
	}); rec.Code != http.StatusOK {
		t.Fatalf("with step-up: status = %d, body = %s", rec.Code, rec.Body)
	}

	// Another node (credsB) cannot use credsA's token.
	connB, err := credsB.Dial(h.AgentAddr())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = connB.Close() }()
	if _, err := agentv1.NewAgentServiceClient(connB).PairReplication(ctx, &agentv1.PairReplicationRequest{
		Token:             matA.Token,
		DelegationCsrDer:  matA.DelegationCSR,
		ReplicationCsrDer: matA.ReplicationCSR,
	}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("wrong agent PairReplication code = %v, want PermissionDenied", status.Code(err))
	}

	// credsA with a different key fingerprint cannot use the token.
	matOtherKey, err := NewPromotionMaterial(credsA.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	matOtherKey.Token = matA.Token
	if _, err := PairWithActiveHub(ctx, credsA, h.AgentAddr(), matOtherKey, ReplicationClientOptions{}); err == nil {
		t.Fatal("mismatched key PairWithActiveHub succeeded, want error")
	}

	// credsA with the matching token and key succeeds once, and replay fails.
	cl, err := PairWithActiveHub(ctx, credsA, h.AgentAddr(), matA, ReplicationClientOptions{})
	if err != nil {
		t.Fatalf("valid PairWithActiveHub: %v", err)
	}
	_ = cl.Close()
	if _, err := PairWithActiveHub(ctx, credsA, h.AgentAddr(), matA, ReplicationClientOptions{}); err == nil {
		t.Fatal("replayed token succeeded, want error")
	}
}

type tcpProxy struct {
	listenAddr string
	targetAddr string

	mu     sync.Mutex
	ln     net.Listener
	conns  map[net.Conn]struct{}
	closed bool
}

func startTCPProxy(t *testing.T, listenAddr, targetAddr string) *tcpProxy {
	t.Helper()
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		t.Fatal(err)
	}
	p := &tcpProxy{
		listenAddr: ln.Addr().String(),
		targetAddr: targetAddr,
		ln:         ln,
		conns:      make(map[net.Conn]struct{}),
	}
	go p.acceptLoop()
	t.Cleanup(p.Stop)
	return p
}

func (p *tcpProxy) acceptLoop() {
	for {
		c, err := p.ln.Accept()
		if err != nil {
			return
		}
		up, err := net.Dial("tcp", p.targetAddr)
		if err != nil {
			_ = c.Close()
			continue
		}
		p.mu.Lock()
		if p.closed {
			p.mu.Unlock()
			_ = c.Close()
			_ = up.Close()
			return
		}
		p.conns[c] = struct{}{}
		p.conns[up] = struct{}{}
		p.mu.Unlock()

		relay := func(dst, src net.Conn) {
			_, _ = io.Copy(dst, src)
			_ = dst.Close()
			_ = src.Close()
		}
		go relay(up, c)
		go relay(c, up)
	}
}

func (p *tcpProxy) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	p.closed = true
	_ = p.ln.Close()
	for c := range p.conns {
		_ = c.Close()
	}
}

func TestReplicationChannelPairsReplicatesMarkerDetectsDropAndRotates(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	active := startRemoteHub(t)
	standbyDB := storagetest.Open(t, filepath.Join(t.TempDir(), "standby"))
	creds := enrollNew(t, active, "standby-hub")

	proxy := startTCPProxy(t, "127.0.0.1:0", active.AgentAddr())
	proxyAddr := proxy.listenAddr

	mat, err := NewPromotionMaterial(creds.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	admin := newAPI(t, active, auth.RoleAdmin)
	if rec := admin.do("POST", "/api/redundancy/pair", map[string]string{
		"agent_id":        creds.AgentID,
		"token":           mat.Token,
		"key_fingerprint": mat.KeyFingerprint,
	}); rec.Code != http.StatusOK {
		t.Fatalf("register promotion token: %d %s", rec.Code, rec.Body)
	}

	cl, err := PairWithActiveHub(ctx, creds, proxyAddr, mat, ReplicationClientOptions{
		KeepaliveTime:    100 * time.Millisecond,
		KeepaliveTimeout: 100 * time.Millisecond,
		MinBackoff:       50 * time.Millisecond,
		MaxBackoff:       200 * time.Millisecond,
		PollInterval:     50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("PairWithActiveHub: %v", err)
	}
	defer func() { _ = cl.Close() }()

	// Verify credential rotation works over the channel.
	serialBefore, err := cl.DelegationCertSerial()
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := cl.RotateIfDue(ctx, time.Now(), true)
	if err != nil || !rotated {
		t.Fatalf("RotateIfDue: rotated=%v err=%v", rotated, err)
	}
	serialAfter, err := cl.DelegationCertSerial()
	if err != nil {
		t.Fatal(err)
	}
	if serialAfter == serialBefore {
		t.Fatalf("delegation serial did not change after rotation: %s", serialAfter)
	}

	writeMarker := func(k, v string) {
		t.Helper()
		tx, err := active.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			t.Fatal(err)
		}
		if err := storage.RecordChange(ctx, tx, storage.RecordOptions{Term: 1, Now: time.Now()}, storage.Change{
			Table:    "settings",
			Op:       storage.ReplicationOpUpsert,
			RowKey:   map[string]any{"key": k},
			RowImage: map[string]any{"key": k, "value": v},
		}); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}

	// Write a marker row on active and verify it replicates to standbyDB.
	writeMarker("marker.1073", "initial")

	var disconnected, reconnected atomic.Int32
	runCtx, stopRun := context.WithCancel(ctx)
	defer stopRun()
	go func() {
		_ = cl.Run(runCtx, standbyDB, func() { disconnected.Add(1) }, func() { reconnected.Add(1) })
	}()

	waitFor(t, "initial marker replicated", func() bool {
		var v string
		err := standbyDB.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'marker.1073'`).Scan(&v)
		return err == nil && v == "initial"
	})

	// Kill the TCP proxy and verify the drop is detected, then bring the proxy back.
	proxy.Stop()
	waitFor(t, "channel drop detected", func() bool {
		return disconnected.Load() > 0
	})

	// Write a second marker while disconnected, then restart the proxy on the same address.
	writeMarker("marker.1073.after", "reconnected")
	_ = startTCPProxy(t, proxyAddr, active.AgentAddr())

	waitFor(t, "channel re-established and second marker replicated", func() bool {
		if reconnected.Load() == 0 {
			return false
		}
		var v string
		err := standbyDB.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'marker.1073.after'`).Scan(&v)
		return err == nil && v == "reconnected"
	})
}
