package hub

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/credentials"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/pki"
)

func lanInventory(gateway, subnet, mac string) *agentv1.InventorySnapshot {
	return &agentv1.InventorySnapshot{InventoryVersion: 1, Network: &agentv1.InventoryNetwork{
		Interfaces: []*agentv1.InventoryInterface{
			{Name: "eth0", Kind: "ethernet", Mac: mac},
			{Name: "docker0", Kind: "bridge", Mac: "02:42:00:00:00:01"},
		},
		Routes: []*agentv1.InventoryRoute{
			{Destination: "default", Gateway: gateway, Interface: "eth0", Family: "inet"},
			{Destination: subnet, Interface: "eth0", Family: "inet"},
			{Destination: "172.17.0.0/16", Interface: "docker0", Family: "inet"},
		},
	}}
}

// Only a shared network with the same gateway counts: not the private bridge
// every container host has, and not the same addresses at another site.
func TestSameNetwork(t *testing.T) {
	t.Parallel()
	target := networkOf(lanInventory("192.0.2.1", "192.0.2.0/24", "aa:bb:cc:dd:ee:01").Network, true)
	if !slices.Equal(target.macs, []string{"aa:bb:cc:dd:ee:01"}) {
		t.Fatalf("macs = %v", target.macs)
	}
	near := networkOf(lanInventory("192.0.2.1", "192.0.2.0/24", "aa:bb:cc:dd:ee:02").Network, false)
	if s, ok := sharedSubnet(target.lans, near.lans); !ok || s != netip.MustParsePrefix("192.0.2.0/24") {
		t.Fatalf("shared = %v, %v", s, ok)
	}
	for name, inv := range map[string]*agentv1.InventorySnapshot{
		"other network": lanInventory("198.51.100.1", "198.51.100.0/24", "aa:bb:cc:dd:ee:03"),
		"other gateway": lanInventory("192.0.2.254", "192.0.2.0/24", "aa:bb:cc:dd:ee:04"),
	} {
		if s, ok := sharedSubnet(target.lans, networkOf(inv.Network, false).lans); ok {
			t.Errorf("%s: shared %v", name, s)
		}
	}
	if n := networkOf(nil, true); len(n.macs) != 0 || len(n.lans) != 0 {
		t.Errorf("no inventory: %+v", n)
	}
}

// wakeNeighbour is a connected agent that answers the commands it is sent.
type wakeNeighbour struct {
	mu  sync.Mutex
	got []*agentv1.WakeOnLan
}

func addNeighbour(t *testing.T, h *Hub, id string, supports, succeed bool) *wakeNeighbour {
	t.Helper()
	sess := h.agents.register(id, &agentv1.Hello{SupportsWakeOnLan: supports}, 1, "", false)
	n := &wakeNeighbour{}
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go func() {
		for {
			select {
			case msg := <-sess.out:
				cmd := msg.GetCommand()
				n.mu.Lock()
				n.got = append(n.got, cmd.GetWakeOnLan())
				n.mu.Unlock()
				sess.deliver(&agentv1.CommandResult{CommandId: cmd.GetId(), Success: succeed, Error: map[bool]string{false: "no"}[succeed]})
			case <-stop:
				return
			}
		}
	}()
	return n
}

func (n *wakeNeighbour) sent() []*agentv1.WakeOnLan {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.got)
}

func storeTestInventory(t *testing.T, h *Hub, id, mac string) {
	t.Helper()
	if err := h.storeInventory(context.Background(), id, lanInventory("192.0.2.1", "192.0.2.0/24", mac), time.Now()); err != nil {
		t.Fatal(err)
	}
}

// offNode makes the hub know a server that was shut down from Regulus.
func offNode(t *testing.T, h *Hub, id string) {
	t.Helper()
	if _, err := h.db.ExecContext(context.Background(), `INSERT INTO agents (id, name, hostname, created_at, enrolled_from, cert_serial) VALUES (?, '', ?, ?, '', '01')`,
		id, id, time.Now().UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	h.power.mu.Lock()
	h.power.planned[id] = &plannedStop{Action: PowerShutdown, By: "admin", At: h.power.now(), Gone: true}
	h.power.mu.Unlock()
	storeTestInventory(t, h, id, "aa:bb:cc:dd:ee:01")
}

func wantRefusal(t *testing.T, err error, code string) {
	t.Helper()
	var r *PowerRefusal
	if !errors.As(err, &r) || r.Code != code {
		t.Fatalf("err = %v, want %s", err, code)
	}
}

func auditHas(t *testing.T, h *Hub, event, detail string) bool {
	t.Helper()
	var n int
	if err := h.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE event = ? AND detail = ?`, event, detail).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func TestWakeThroughANeighbourAndItsOutcome(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	ctx := context.Background()
	var mu sync.Mutex
	now := time.Now()
	h.power.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); defer mu.Unlock(); now = now.Add(d) }
	offNode(t, h, "sleeper")

	wantRefusal(t, h.Wake(ctx, "sleeper", "admin"), codePowerNoNeighbour)
	// An agent that did not say it can send the packet is never asked.
	old := addNeighbour(t, h, "old", false, true)
	storeTestInventory(t, h, "old", "aa:bb:cc:dd:ee:02")
	wantRefusal(t, h.Wake(ctx, "sleeper", "admin"), codePowerNoNeighbour)
	st, err := h.PowerStatus(ctx, "sleeper")
	if err != nil || st.Wake == nil || st.Wake.Available || st.Wake.Reason != wakeNoNeighbour {
		t.Fatalf("status = %+v, %v", st.Wake, err)
	}

	n := addNeighbour(t, h, "near", true, true)
	storeTestInventory(t, h, "near", "aa:bb:cc:dd:ee:03")
	if err := h.Wake(ctx, "sleeper", "admin"); err != nil {
		t.Fatal(err)
	}
	if got := n.sent(); len(got) != 1 || got[0].GetMacAddress() != "aa:bb:cc:dd:ee:01" || got[0].GetSubnet() != "192.0.2.0/24" {
		t.Fatalf("sent = %v", got)
	}
	if len(old.sent()) != 0 {
		t.Fatal("an agent without support was asked")
	}
	if s, _ := h.PlannedState("sleeper"); s.State != PowerWaking || s.By != "admin" {
		t.Fatalf("state = %+v", s)
	}
	wantRefusal(t, h.Wake(ctx, "sleeper", "admin"), codePowerBusy)

	advance(wakeLimit + time.Second)
	h.expireWakes(ctx)
	if s, _ := h.PlannedState("sleeper"); s.State != PowerWakeTimeout {
		t.Fatalf("state = %+v", s)
	}
	if !auditHas(t, h, "node_wake_requested", "wake") || !auditHas(t, h, "node_power_result", "timeout") {
		t.Fatal("the request or the timeout is not in the audit log")
	}

	// It can be tried again, and ends when the node connects.
	if err := h.Wake(ctx, "sleeper", "admin"); err != nil {
		t.Fatal(err)
	}
	connectFake(t, h, "sleeper")
	if s, ok := h.PlannedState("sleeper"); ok {
		t.Fatalf("state after connecting = %+v", s)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !auditHas(t, h, "node_power_result", "connected") {
		if time.Now().After(deadline) {
			t.Fatal("the outcome is not in the audit log")
		}
		time.Sleep(10 * time.Millisecond)
	}
	wantRefusal(t, h.Wake(ctx, "sleeper", "admin"), codePowerNotOff)
}

func TestAFailedWakeLeavesTheNodeOff(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	offNode(t, h, "sleeper")
	addNeighbour(t, h, "near", true, false)
	storeTestInventory(t, h, "near", "aa:bb:cc:dd:ee:03")
	wantRefusal(t, h.Wake(context.Background(), "sleeper", "admin"), codePowerFailed)
	if s, _ := h.PlannedState("sleeper"); s.State != PowerOff {
		t.Fatalf("state = %+v", s)
	}
}

// "Off" is in the database, not only in the memory of one hub (NODE-6).
func TestOffSurvivesARestartOfTheHub(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	ctx := context.Background()
	offNode(t, h, "sleeper")
	if err := h.storePower(ctx, "sleeper"); err != nil {
		t.Fatal(err)
	}
	h.power = newPowerState()
	if err := h.loadPower(ctx); err != nil {
		t.Fatal(err)
	}
	if s, _ := h.PlannedState("sleeper"); s.State != PowerOff || s.By != "admin" {
		t.Fatalf("state = %+v", s)
	}
	h.powerConnChanged("sleeper", true)
	if err := h.storePower(ctx, "sleeper"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := h.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM node_power`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows = %d, %v", n, err)
	}
}

func TestConnectionStates(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	now := time.Now()
	h.power.now = func() time.Time { return now }
	if s, _ := h.PlannedState("a"); s.State != PowerNotHeard {
		t.Fatalf("state = %+v", s)
	}
	h.noteConnFailure("a", failureCertExpired)
	if s, _ := h.PlannedState("a"); s.State != PowerConnectingFailed || s.Reason != failureCertExpired {
		t.Fatalf("state = %+v", s)
	}
	now = now.Add(connFailureWindow + time.Second)
	if s, _ := h.PlannedState("a"); s.State != PowerNotHeard {
		t.Fatalf("state = %+v", s)
	}
	// A node that was shut down and is seen trying is on, and is lost again.
	h.power.planned["a"] = &plannedStop{Action: PowerShutdown, At: now, Gone: true}
	now = now.Add(time.Minute)
	h.noteConnFailure("a", failureCertExpired)
	if s, _ := h.PlannedState("a"); s.State != PowerConnectingFailed || h.plannedStop("a", now) {
		t.Fatalf("state = %+v", s)
	}

	recent, old := now, now.Add(-time.Hour)
	for _, c := range []struct {
		status string
		seen   *time.Time
		state  string
		want   string
	}{
		{statusOffline, &old, "b", PowerNotHeard},
		{statusOffline, &recent, "b", ""},
		{statusRevoked, &old, "b", ""},
		{statusIncompatible, &old, "b", ""},
	} {
		j := agentJSON{ID: c.state, Status: c.status, LastSeenAt: c.seen}
		j.withPlanned(h)
		if j.PowerState != c.want || (c.want == PowerNotHeard && j.PowerAt != nil) {
			t.Errorf("%s: state = %q at %v, want %q", c.status, j.PowerState, j.PowerAt, c.want)
		}
	}
}

// An agent whose certificate has expired is on and trying: the handshake
// names it. A certificate of another CA names nobody.
func TestExpiredAgentCertificateNamesTheServer(t *testing.T) {
	t.Parallel()
	now := time.Now()
	newCA := func() *pki.CA {
		ca, err := pki.LoadOrCreate(t.TempDir(), now.Add(-2*pki.ClientValidity))
		if err != nil {
			t.Fatal(err)
		}
		return ca
	}
	ca, stranger := newCA(), newCA()
	serverCert, err := ca.ServerCertificate(now, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	client := func(issuer *pki.CA, issued time.Time) tls.Certificate {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, key)
		if err != nil {
			t.Fatal(err)
		}
		der, _, err := issuer.IssueClient(csr, pki.KindAgent, "sleeper", issued)
		if err != nil {
			t.Fatal(err)
		}
		return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	}
	for name, c := range map[string]struct {
		cert tls.Certificate
		want string
	}{
		"expired":    {client(ca, now.Add(-pki.ClientValidity-time.Hour)), "sleeper " + failureCertExpired},
		"other CA":   {client(stranger, now.Add(-pki.ClientValidity-time.Hour)), ""},
		"still good": {client(ca, now.Add(-time.Hour)), ""},
	} {
		got := ""
		cfg := ca.ServerTLS(serverCert)
		w := handshakeWatcher{credentials.NewTLS(cfg), cfg.ClientCAs, func(id, reason string) { got = id + " " + reason }}
		server, peer := net.Pipe()
		done := make(chan struct{})
		go func() {
			defer close(done)
			conn := tls.Client(peer, &tls.Config{
				MinVersion: tls.VersionTLS13, NextProtos: []string{"h2"}, InsecureSkipVerify: true, //nolint:gosec // the test looks at the server's side only
				GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &c.cert, nil },
			})
			if conn.Handshake() == nil {
				_, _ = conn.Read(make([]byte, 1)) // the server's alert or close
			}
			_ = peer.Close()
		}()
		conn, _, err := w.Clone().ServerHandshake(server)
		if err == nil {
			_ = conn.Close()
		}
		_ = server.Close()
		<-done
		if got != c.want {
			t.Errorf("%s: recorded %q, want %q (handshake: %v)", name, got, c.want, err)
		}
	}
}

// The connection can end before the command's outcome is known: the stop
// still ends when the node comes back.
func TestAStopMarkedAfterTheNodeLeftEndsWhenItReturns(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	h.markPlanned(PowerRequest{Action: PowerShutdown, NodeID: "a", User: "admin"})
	connectFake(t, h, "a")
	if s, ok := h.PlannedState("a"); ok {
		t.Fatalf("state after connecting = %+v", s)
	}
}
