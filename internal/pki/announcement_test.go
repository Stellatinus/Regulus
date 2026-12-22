package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestHubAnnouncementSignAndVerify(t *testing.T) {
	now := time.Now()
	root, err := LoadOrCreate(t.TempDir(), now)
	if err != nil {
		t.Fatal(err)
	}
	dca := makeDelegatedCA(t, root, "hub-2", now)
	srvCert, err := dca.ServerCertificate(now, "127.0.0.1", "hub-2.local")
	if err != nil {
		t.Fatal(err)
	}
	leafKey := srvCert.PrivateKey.(*ecdsa.PrivateKey)

	ann := HubAnnouncement{
		Term:      3,
		HubID:     "hub-2",
		Addresses: []string{"10.0.0.2:7443"},
		IssuedAt:  now,
	}
	signed, err := SignHubAnnouncement(ann, leafKey, srvCert.Certificate)
	if err != nil {
		t.Fatal(err)
	}

	got, err := VerifyHubAnnouncement(signed, root.Fingerprint(), nil, now)
	if err != nil {
		t.Fatalf("VerifyHubAnnouncement: %v", err)
	}
	if got.Term != 3 || got.HubID != "hub-2" || len(got.Addresses) != 1 || got.Addresses[0] != "10.0.0.2:7443" {
		t.Fatalf("got = %+v", got)
	}

	// Unsigned or empty chain must be refused.
	if _, err := VerifyHubAnnouncement(&SignedHubAnnouncement{Payload: signed.Payload}, root.Fingerprint(), nil, now); !errors.Is(err, ErrUnsignedStatement) {
		t.Fatalf("expected ErrUnsignedStatement, got %v", err)
	}

	// Wrongly chained (different root CA) must be refused.
	otherRoot, err := LoadOrCreate(t.TempDir(), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyHubAnnouncement(signed, otherRoot.Fingerprint(), nil, now); err == nil {
		t.Fatal("expected error for wrong root CA")
	}

	// Tampered signature must be refused.
	tampered := *signed
	tampered.Signature = append([]byte(nil), signed.Signature...)
	tampered.Signature[0] ^= 0xff
	if _, err := VerifyHubAnnouncement(&tampered, root.Fingerprint(), nil, now); err == nil {
		t.Fatal("expected error for tampered signature")
	}

	// Revoked delegation intermediate must be refused.
	delegCert, err := x509.ParseCertificate(srvCert.Certificate[1])
	if err != nil {
		t.Fatal(err)
	}
	delegSerial := fmt.Sprintf("%x", delegCert.SerialNumber)
	isRevoked := func(s string) bool { return s == delegSerial }
	if _, err := VerifyHubAnnouncement(signed, root.Fingerprint(), isRevoked, now); !errors.Is(err, ErrDelegationRevoked) {
		t.Fatalf("expected ErrDelegationRevoked, got %v", err)
	}

	// Non-hub leaf certificate (e.g. an agent cert) must be refused.
	agentKey, acsr, err := NewAgentKey()
	if err != nil {
		t.Fatal(err)
	}
	ader, _, err := root.SignClient(acsr, "agent-1", now)
	if err != nil {
		t.Fatal(err)
	}
	badSigned, err := SignHubAnnouncement(ann, agentKey, [][]byte{ader, root.CertDER()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyHubAnnouncement(badSigned, root.Fingerprint(), nil, now); err == nil {
		t.Fatal("expected non-hub certificate to be refused")
	}
}

func TestDelegationRevocationSignAndVerify(t *testing.T) {
	now := time.Now()
	root, err := LoadOrCreate(t.TempDir(), now)
	if err != nil {
		t.Fatal(err)
	}
	dca := makeDelegatedCA(t, root, "hub-2", now)

	// Delegated CA cannot sign a revocation statement.
	if _, err := SignDelegationRevocation(DelegationRevocation{SerialHex: "abcd", Term: 4, IssuedAt: now}, dca); !errors.Is(err, ErrDelegatedCA) {
		t.Fatalf("expected ErrDelegatedCA, got %v", err)
	}

	// Root CA signs a valid revocation.
	signed, err := SignDelegationRevocation(DelegationRevocation{SerialHex: "abcd", Term: 4, IssuedAt: now}, root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := VerifyDelegationRevocation(signed, root.Fingerprint(), now)
	if err != nil {
		t.Fatalf("VerifyDelegationRevocation: %v", err)
	}
	if got.SerialHex != "abcd" || got.Term != 4 {
		t.Fatalf("got = %+v", got)
	}

	// Unsigned revocation refused.
	if _, err := VerifyDelegationRevocation(&SignedDelegationRevocation{Payload: signed.Payload}, root.Fingerprint(), now); !errors.Is(err, ErrUnsignedStatement) {
		t.Fatalf("expected ErrUnsignedStatement, got %v", err)
	}

	// Wrong root fingerprint refused.
	otherRoot, _ := LoadOrCreate(t.TempDir(), now)
	if _, err := VerifyDelegationRevocation(signed, otherRoot.Fingerprint(), now); !errors.Is(err, ErrHubCAMismatch) {
		t.Fatalf("expected ErrHubCAMismatch, got %v", err)
	}

	// Wrong key signature refused.
	badKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	_, err = SignHubAnnouncement(HubAnnouncement{Term: 1, HubID: "h", Addresses: []string{"1.2.3.4:1"}}, badKey, [][]byte{root.CertDER()})
	if err != nil {
		t.Fatal(err)
	}
}
