package hub

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/backup"
	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/pki"
	"github.com/CodexCircle/Regulus/internal/storage"
)

func TestDelegationRenewalAndExpiry(t *testing.T) {
	now := time.Now().UTC()
	active := startRemoteHub(t)
	creds := enrollNew(t, active, "hub-2")

	mat, err := NewPromotionMaterial(creds.AgentID)
	if err != nil {
		t.Fatalf("NewPromotionMaterial: %v", err)
	}
	if err := active.RegisterPromotionToken(context.Background(), "admin", creds.AgentID, mat.Token, mat.KeyFingerprint); err != nil {
		t.Fatalf("RegisterPromotionToken: %v", err)
	}

	rc, err := PairWithActiveHub(context.Background(), creds, active.AgentAddr(), mat, ReplicationClientOptions{})
	if err != nil {
		t.Fatalf("PairWithActiveHub: %v", err)
	}
	defer func() { _ = rc.Close() }()

	initialSerial, err := rc.DelegationCertSerial()
	if err != nil {
		t.Fatalf("DelegationCertSerial: %v", err)
	}

	// Before 2/3 of validity has elapsed, renewal is not needed.
	rotated, err := rc.RotateIfDue(context.Background(), now.Add(24*time.Hour), false)
	if err != nil || rotated {
		t.Fatalf("expected no rotation early, got rotated=%v err=%v", rotated, err)
	}

	// Inside the last 1/3 of validity, renewal runs automatically and issues a new serial.
	renewAt := now.Add(pki.DelegationValidity*2/3 + time.Hour)
	rotated, err = rc.RotateIfDue(context.Background(), renewAt, false)
	if err != nil || !rotated {
		t.Fatalf("expected rotation inside renewal window, got rotated=%v err=%v", rotated, err)
	}
	newSerial, err := rc.DelegationCertSerial()
	if err != nil || newSerial == initialSerial {
		t.Fatalf("expected new serial after rotation, initial=%s new=%s err=%v", initialSerial, newSerial, err)
	}

	// Expired delegation is refused by LoadDelegatedCA.
	rc.mu.RLock()
	delDER := rc.delegationCertDER
	delKey := rc.delegationKey
	caDER := rc.caCertDER
	rc.mu.RUnlock()
	if _, err := pki.LoadDelegatedCA(delDER, caDER, delKey, now.Add(2*pki.DelegationValidity)); err == nil {
		t.Fatal("expected expired delegation certificate to be refused")
	}
	if !rc.DelegationHealth(now.Add(2 * pki.DelegationValidity)).Expired {
		t.Fatal("expected DelegationHealth.Expired=true past NotAfter")
	}
}

func TestDelegationRevocationAndCleanup(t *testing.T) {
	now := time.Now().UTC()
	dir := t.TempDir()
	ca, err := pki.LoadOrCreate(filepath.Join(dir, "pki"), now)
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	delKey, csr, err := pki.NewDelegationKey("hub-2")
	if err != nil {
		t.Fatalf("NewDelegationKey: %v", err)
	}
	delDER, serialHex, err := ca.SignDelegation(csr, "hub-2", now)
	if err != nil {
		t.Fatalf("SignDelegation: %v", err)
	}
	dca, err := pki.LoadDelegatedCA(delDER, ca.CertDER(), delKey, now)
	if err != nil {
		t.Fatalf("LoadDelegatedCA: %v", err)
	}
	srvCert, err := dca.ServerCertificate(now, "127.0.0.1", "hub-2.local")
	if err != nil {
		t.Fatalf("ServerCertificate: %v", err)
	}

	var audited []string
	signedRev, err := RevokeDelegation(context.Background(), ca, dir, serialHex, "demoted", 3, func(_ context.Context, _, event, target, _ string) {
		audited = append(audited, event+":"+target)
	})
	if err != nil {
		t.Fatalf("RevokeDelegation: %v", err)
	}
	if len(audited) != 1 || audited[0] != EventDelegationRevoked+":"+serialHex {
		t.Fatalf("unexpected audit events: %v", audited)
	}

	// Agent verifies revocation statement and refuses announcements from the revoked delegation.
	rev, err := pki.VerifyDelegationRevocation(signedRev, ca.Fingerprint(), now)
	if err != nil {
		t.Fatalf("VerifyDelegationRevocation: %v", err)
	}
	agentStore := noderole.NewStore(t.TempDir())
	if _, err := agentStore.ApplyRevocations([]noderole.RevokedDelegation{{SerialHex: rev.SerialHex, Term: rev.Term}}); err != nil {
		t.Fatalf("ApplyRevocations: %v", err)
	}
	ann, err := pki.SignHubAnnouncement(pki.HubAnnouncement{
		Term: 4, HubID: "hub-2", Addresses: []string{"10.0.0.2:8443"}, IssuedAt: now,
	}, srvCert.PrivateKey.(*ecdsa.PrivateKey), srvCert.Certificate)
	if err != nil {
		t.Fatalf("SignHubAnnouncement: %v", err)
	}
	if _, err := pki.VerifyHubAnnouncement(ann, ca.Fingerprint(), agentStore.IsDelegationRevoked, now); !errors.Is(err, pki.ErrDelegationRevoked) {
		t.Fatalf("expected ErrDelegationRevoked, got %v", err)
	}

	// ClearDelegationMaterial deletes old intermediate keys on the demoted node.
	demotedDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(demotedDir, "pki"), 0o700)
	_ = os.WriteFile(filepath.Join(demotedDir, "pki", "delegation.key"), []byte("secret"), 0o600)
	if err := ClearDelegationMaterial(demotedDir); err != nil {
		t.Fatalf("ClearDelegationMaterial: %v", err)
	}
	if _, err := os.Stat(filepath.Join(demotedDir, "pki", "delegation.key")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected delegation.key removed, got err=%v", err)
	}
}

func TestRootKeyBackupAndRestoreToSecondHub(t *testing.T) {
	now := time.Now().UTC()
	srcDir := t.TempDir()
	ca, err := pki.LoadOrCreate(filepath.Join(srcDir, "pki"), now)
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	_ = os.WriteFile(filepath.Join(srcDir, "secret.key"), []byte("0123456789abcdef0123456789abcdef"), 0o600)

	sc := storage.Config{Type: storage.TypeSQLite, DataDir: srcDir}
	db, err := storage.OpenHub(context.Background(), sc)
	if err != nil {
		t.Fatalf("OpenHub: %v", err)
	}
	_ = db.Close()

	var buf bytes.Buffer
	if _, err := backup.Create(context.Background(), backup.CreateOptions{
		Storage:    sc,
		HubVersion: "test",
		Passphrase: "correct horse battery staple",
		WorkFactor: 10,
		Now:        now,
	}, &buf); err != nil {
		t.Fatalf("backup.Create: %v", err)
	}

	// Restore onto a second hub's empty data directory.
	dstDir := t.TempDir()
	dstSC := storage.Config{Type: storage.TypeSQLite, DataDir: dstDir}
	if _, err := backup.Restore(context.Background(), &buf, backup.RestoreOptions{
		Storage:    dstSC,
		Passphrase: "correct horse battery staple",
		Now:        now,
	}); err != nil {
		t.Fatalf("backup.Restore: %v", err)
	}

	fp, err := VerifyRestoredRootCA(dstDir, now)
	if err != nil {
		t.Fatalf("VerifyRestoredRootCA: %v", err)
	}
	if fp != ca.Fingerprint() {
		t.Fatalf("restored root fingerprint mismatch: got %s, want %s", fp, ca.Fingerprint())
	}
}
