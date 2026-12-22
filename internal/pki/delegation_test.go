package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"net/url"
	"testing"
	"time"
)

func makeDelegatedCA(t *testing.T, root *CA, hubID string, now time.Time) *CA {
	t.Helper()
	key, csr, err := NewDelegationKey(hubID)
	if err != nil {
		t.Fatal(err)
	}
	der, _, err := root.SignDelegation(csr, hubID, now)
	if err != nil {
		t.Fatal(err)
	}
	dca, err := LoadDelegatedCA(der, root.CertDER(), key, now)
	if err != nil {
		t.Fatal(err)
	}
	return dca
}

func TestDelegationAndReplicationKinds(t *testing.T) {
	now := time.Now()
	root, _ := LoadOrCreate(t.TempDir(), now)

	// Replication certificate: client kind, accepted by ReplicationIdentity,
	// refused by AgentIdentity.
	_, rcsr, _ := NewAgentKey()
	rder, _, err := root.SignReplication(rcsr, "hub-standby-1", now)
	if err != nil {
		t.Fatal(err)
	}
	rleaf, _ := x509.ParseCertificate(rder)
	rstate := stateFor(t, root, rleaf)
	rid, ok, err := ReplicationIdentity(rstate)
	if err != nil || !ok || rid.Kind != KindReplication || rid.ID != "hub-standby-1" {
		t.Errorf("ReplicationIdentity = %+v, %v, %v", rid, ok, err)
	}
	if _, ok, err := AgentIdentity(rstate); !ok || !errors.Is(err, ErrNotAgent) {
		t.Errorf("AgentIdentity(replication) = %v, %v; want ErrNotAgent", ok, err)
	}

	// Agent certificate must be refused by ReplicationIdentity.
	_, acsr, _ := NewAgentKey()
	ader, _, err := root.SignClient(acsr, "agent-1", now)
	if err != nil {
		t.Fatal(err)
	}
	aleaf, _ := x509.ParseCertificate(ader)
	if _, ok, err := ReplicationIdentity(stateFor(t, root, aleaf)); !ok || !errors.Is(err, ErrNotReplication) {
		t.Errorf("ReplicationIdentity(agent) = %v, %v; want ErrNotReplication", ok, err)
	}

	// Anonymous connection returns false, nil.
	if _, ok, err := ReplicationIdentity(tls.ConnectionState{}); ok || err != nil {
		t.Errorf("ReplicationIdentity(anonymous) = %v, %v", ok, err)
	}
}

func TestDelegatedCAIssuanceRestrictions(t *testing.T) {
	now := time.Now()
	root, _ := LoadOrCreate(t.TempDir(), now)
	dca := makeDelegatedCA(t, root, "hub-2", now)

	// Delegated CA can issue agent client certificates.
	_, acsr, _ := NewAgentKey()
	if _, _, err := dca.SignClient(acsr, "agent-1", now); err != nil {
		t.Errorf("delegated CA must issue agent certs: %v", err)
	}

	// Delegated CA cannot issue another delegation, replication, or device cert.
	_, dcsr, _ := NewDelegationKey("hub-3")
	if _, _, err := dca.SignDelegation(dcsr, "hub-3", now); !errors.Is(err, ErrDelegatedCA) {
		t.Errorf("delegated CA SignDelegation = %v; want ErrDelegatedCA", err)
	}
	if _, _, err := dca.SignReplication(acsr, "hub-3", now); err == nil {
		t.Error("delegated CA must refuse SignReplication")
	}
	if _, _, err := dca.IssueClient(acsr, KindDevice, "dev-1", now); err == nil {
		t.Error("delegated CA must refuse KindDevice")
	}
}

func TestVerifyPinnedWithDelegation(t *testing.T) {
	now := time.Now()
	root, _ := LoadOrCreate(t.TempDir(), now)
	otherRoot, _ := LoadOrCreate(t.TempDir(), now)
	dca := makeDelegatedCA(t, root, "hub-2", now)

	// 1. Leaf -> valid delegation -> pinned root: accepted.
	delegatedSrv, err := dca.ServerCertificate(now, "hub2.example")
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyPinned(root.Fingerprint(), delegatedSrv.Certificate, now); err != nil {
		t.Errorf("valid delegated hub certificate refused: %v", err)
	}

	// 2. Direct leaf -> root: accepted as before.
	rootSrv, err := root.ServerCertificate(now, "hub1.example")
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyPinned(root.Fingerprint(), rootSrv.Certificate, now); err != nil {
		t.Errorf("direct root-signed hub certificate refused: %v", err)
	}

	// 3. Revoked delegation: refused with ErrDelegationRevoked.
	revokedSerial := dca.cert.SerialNumber.Text(16)
	err = verifyPinnedWithRevocation(root.Fingerprint(), delegatedSrv.Certificate, now, func(s string) bool {
		return s == revokedSerial
	})
	if !errors.Is(err, ErrDelegationRevoked) {
		t.Errorf("revoked delegation err = %v; want ErrDelegationRevoked", err)
	}
	if !IsHubMismatch(err) {
		t.Error("IsHubMismatch(ErrDelegationRevoked) must be true")
	}

	// 4. Expired delegation: refused.
	if err := verifyPinned(root.Fingerprint(), delegatedSrv.Certificate, now.Add(DelegationValidity+24*time.Hour)); err == nil {
		t.Error("expired delegation must be refused")
	}

	// 5. Delegation signed by another root: refused.
	otherDca := makeDelegatedCA(t, otherRoot, "hub-evil", now)
	evilSrv, _ := otherDca.ServerCertificate(now)
	if err := verifyPinned(root.Fingerprint(), evilSrv.Certificate, now); err == nil {
		t.Error("delegation signed by another root must be refused")
	}
	// Even if attacker appends the pinned root to the chain.
	forgedChain := [][]byte{evilSrv.Certificate[0], evilSrv.Certificate[1], root.CertDER()}
	if err := verifyPinned(root.Fingerprint(), forgedChain, now); err == nil {
		t.Error("forged chain with another root's delegation must be refused")
	}

	// 6. Intermediate with path length > 0 or wrong kind: refused.
	badCases := []struct {
		name       string
		maxPathLen int
		maxZero    bool
		uris       []*url.URL
	}{
		{"pathlen 1", 1, false, []*url.URL{kindURI(KindHubDelegation, "hub-bad")}},
		{"no kind", 0, true, nil},
		{"wrong kind (agent)", 0, true, []*url.URL{kindURI(KindAgent, "hub-bad")}},
	}
	for _, bc := range badCases {
		interKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		serial, _ := newSerial()
		interDER, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
			SerialNumber:          serial,
			Subject:               pkix.Name{CommonName: "hub-bad"},
			NotBefore:             now.Add(-clockSkew),
			NotAfter:              now.Add(DelegationValidity),
			KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
			BasicConstraintsValid: true,
			IsCA:                  true,
			MaxPathLen:            bc.maxPathLen,
			MaxPathLenZero:        bc.maxZero,
			URIs:                  bc.uris,
		}, root.cert, &interKey.PublicKey, root.key)
		if err != nil {
			t.Fatal(err)
		}
		interCert, _ := x509.ParseCertificate(interDER)
		badCA := &CA{cert: interCert, key: interKey, root: root.cert}
		badSrv, _ := badCA.ServerCertificate(now)
		if err := verifyPinned(root.Fingerprint(), badSrv.Certificate, now); err == nil {
			t.Errorf("%s: intermediate must be refused", bc.name)
		}
	}

	// 7. Leaf with kind KindAgent signed by a valid delegation: refused.
	_, acsr, _ := NewAgentKey()
	agentLeafKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	_ = acsr
	agentLeafSerial, _ := newSerial()
	agentLeafDER, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: agentLeafSerial,
		Subject:      pkix.Name{CommonName: "agent-1"},
		NotBefore:    now.Add(-clockSkew),
		NotAfter:     now.Add(serverValidity),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		URIs:         []*url.URL{kindURI(KindAgent, "agent-1")},
	}, dca.cert, &agentLeafKey.PublicKey, dca.key)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyPinned(root.Fingerprint(), [][]byte{agentLeafDER, dca.cert.Raw, root.CertDER()}, now); !errors.Is(err, ErrNotHubCert) {
		t.Errorf("leaf with KindAgent err = %v; want ErrNotHubCert", err)
	}
}

func TestPreDelegationAgentBehaviorRefusesDelegatedHub(t *testing.T) {
	// An agent built before #1072 verified the leaf against Roots only, with
	// no Intermediates pool; it refuses a delegated hub and keeps working with
	// a root-signed one.
	now := time.Now()
	root, _ := LoadOrCreate(t.TempDir(), now)
	dca := makeDelegatedCA(t, root, "hub-2", now)

	delegatedSrv, _ := dca.ServerCertificate(now)
	leaf, _ := x509.ParseCertificate(delegatedSrv.Certificate[0])
	roots := x509.NewCertPool()
	roots.AddCert(root.cert)
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots:       roots,
		CurrentTime: now,
		KeyUsages:   []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err == nil {
		t.Error("pre-delegation verifier (no intermediates pool) must refuse delegated hub")
	}
}

func TestMutualTLSHandshakeWithDelegatedHub(t *testing.T) {
	now := time.Now()
	root, _ := LoadOrCreate(t.TempDir(), now)
	dca := makeDelegatedCA(t, root, "hub-2", now)
	serverCert, err := dca.ServerCertificate(now)
	if err != nil {
		t.Fatal(err)
	}

	key, csr, _ := NewAgentKey()
	der, serial, err := dca.SignClient(csr, "agent-1", now)
	if err != nil {
		t.Fatal(err)
	}
	// Agent presents its leaf + the delegation intermediate that signed it.
	clientCert := tls.Certificate{Certificate: [][]byte{der, dca.cert.Raw}, PrivateKey: key}

	ln, err := tls.Listen("tcp", "127.0.0.1:0", dca.ServerTLS(serverCert))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	got := make(chan Identity, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		tc := c.(*tls.Conn)
		if err := tc.Handshake(); err != nil {
			got <- Identity{}
			return
		}
		id, ok, err := AgentIdentity(tc.ConnectionState())
		if err != nil || !ok {
			got <- Identity{}
			return
		}
		got <- id
	}()

	cfg, err := PinnedClientTLS(root.Fingerprint(), &clientCert)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := tls.Dial("tcp", ln.Addr().String(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()

	if id := <-got; id.ID != "agent-1" || id.Kind != KindAgent || id.Serial != serial {
		t.Errorf("delegated mTLS identity = %+v, want agent-1 / %s", id, serial)
	}
}
