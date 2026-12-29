package hub

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/CodexCircle/Regulus/internal/backup"
	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/pki"
	"github.com/CodexCircle/Regulus/internal/storage"
)

func TestDelegationRenewalAndExpiry(t *testing.T) {
	t.Parallel()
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

	auditNames(t, active, "", EventReplicationPaired, creds.AgentID, initialSerial)
	if role, _, _, _ := active.cluster.stateFor(context.Background(), creds.AgentID); role != "hub-redundant" {
		t.Fatalf("cluster registry role after pairing = %q, want hub-redundant", role)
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

	// The new serial is on record, so it can be revoked.
	auditNames(t, active, "", EventDelegationRenewed, creds.AgentID, newSerial)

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

// auditNames fails the test unless an audit entry by actor about target names
// serial in its detail.
func auditNames(t *testing.T, h *Hub, actor, event, target, serial string) {
	t.Helper()
	var n int
	if err := h.db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM audit_log WHERE actor = ? AND event = ? AND target = ? AND detail LIKE ?`,
		actor, event, target, "%"+serial+"%").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatalf("no %s audit entry by %q for %s naming %s", event, actor, target, serial)
	}
}

// pairedClient enrolls an agent on active and pairs it as a redundant hub.
func pairedClient(t *testing.T, active *Hub, opts ReplicationClientOptions) (*ReplicationClient, string) {
	t.Helper()
	creds := enrollNew(t, active, "hub-2")
	mat, err := NewPromotionMaterial(creds.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	if err := active.RegisterPromotionToken(context.Background(), "admin", creds.AgentID, mat.Token, mat.KeyFingerprint); err != nil {
		t.Fatal(err)
	}
	rc, err := PairWithActiveHub(context.Background(), creds, active.AgentAddr(), mat, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rc.Close() })
	return rc, creds.AgentID
}

func TestFailedRenewalBacksOffAndIsLogged(t *testing.T) {
	t.Parallel()
	var logged bytes.Buffer
	active := startRemoteHub(t)
	rc, id := pairedClient(t, active, ReplicationClientOptions{
		Log:             slog.New(slog.NewTextHandler(&logged, nil)),
		RenewMinBackoff: time.Minute,
		RenewMaxBackoff: 3 * time.Minute,
	})
	// The active hub now refuses the renewal.
	if err := storage.UnpairReplicationPeer(context.Background(), active.db, id); err != nil {
		t.Fatal(err)
	}

	start := time.Now().Add(pki.DelegationValidity*2/3 + time.Hour)
	// The offsets from start at which an attempt is expected: the wait
	// doubles from the minimum and stops at the maximum.
	want := []time.Duration{0, time.Minute, 3 * time.Minute, 6 * time.Minute, 9 * time.Minute}
	var got []time.Duration
	for off := time.Duration(0); off <= 9*time.Minute; off += time.Second {
		before := logged.Len()
		rc.renewIfDue(context.Background(), start.Add(off))
		if logged.Len() > before {
			got = append(got, off)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("attempts at %v, want %v", got, want)
	}
	if !strings.Contains(logged.String(), "delegation renewal failed") {
		t.Fatalf("log = %q", logged.String())
	}
	if rc.DelegationHealth(start).LastRenewalError == "" {
		t.Fatal("expected LastRenewalError")
	}
}

func TestRevokedDelegationPeerGetsNoNewOne(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Now().UTC()
	active := startRemoteHub(t)
	rc, id := pairedClient(t, active, ReplicationClientOptions{})
	serial, err := rc.DelegationCertSerial()
	if err != nil {
		t.Fatal(err)
	}

	rc.mu.RLock()
	delDER, delKey, caDER := rc.delegationCertDER, rc.delegationKey, rc.caCertDER
	rc.mu.RUnlock()

	signed, err := active.RevokeDelegation(ctx, "alice", id, serial, "demoted")
	if err != nil {
		t.Fatalf("RevokeDelegation: %v", err)
	}
	auditNames(t, active, "alice", EventDelegationRevoked, id, serial)
	if _, err := rc.RotateIfDue(ctx, now, true); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a revoked peer must not get a new delegation, got %v", err)
	}

	// The statement is kept, and survives a later change of the hub's role.
	if _, err := active.SetPureHub(ctx, true); err != nil {
		t.Fatalf("SetPureHub: %v", err)
	}
	st, _, err := noderole.NewStore(active.cfg.DataDir).Load()
	if err != nil || len(st.RevokedDelegations) != 1 {
		t.Fatalf("stored revocations = %+v, err %v", st.RevokedDelegations, err)
	}
	kept := st.RevokedDelegations[0]
	root := active.fleet.CA()
	rev, err := pki.VerifyDelegationRevocation(&pki.SignedDelegationRevocation{
		Payload: kept.Payload, Signature: kept.Signature, RootCertDER: root.CertDER(),
	}, root.Fingerprint(), now)
	if err != nil || rev.SerialHex != serial || !bytes.Equal(kept.Payload, signed.Payload) {
		t.Fatalf("stored statement: rev=%+v err=%v", rev, err)
	}

	// An agent that is given the statement refuses the revoked delegation.
	dca, err := pki.LoadDelegatedCA(delDER, caDER, delKey, now)
	if err != nil {
		t.Fatal(err)
	}
	srvCert, err := dca.ServerCertificate(now, "127.0.0.1", "hub-2.local")
	if err != nil {
		t.Fatal(err)
	}
	agentStore := noderole.NewStore(t.TempDir())
	if _, err := agentStore.ApplyRevocations([]noderole.RevokedDelegation{{SerialHex: rev.SerialHex, Term: rev.Term}}); err != nil {
		t.Fatal(err)
	}
	ann, err := pki.SignHubAnnouncement(pki.HubAnnouncement{
		Term: 4, HubID: id, Addresses: []string{"10.0.0.2:8443"}, IssuedAt: now,
	}, srvCert.PrivateKey.(*ecdsa.PrivateKey), srvCert.Certificate)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pki.VerifyHubAnnouncement(ann, root.Fingerprint(), agentStore.IsDelegationRevoked, now); !errors.Is(err, pki.ErrDelegationRevoked) {
		t.Fatalf("expected ErrDelegationRevoked, got %v", err)
	}
}

func TestRevokedAgentGetsNoNewDelegation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	active := startRemoteHub(t)
	rc, id := pairedClient(t, active, ReplicationClientOptions{})
	if err := active.RevokeAgent(ctx, "admin", id); err != nil {
		t.Fatal(err)
	}
	if _, err := rc.RotateIfDue(ctx, time.Now(), true); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a revoked agent must not get a new delegation, got %v", err)
	}
}

func TestVerifyRestoredRootCARefuses(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	good := t.TempDir()
	ca, err := pki.LoadOrCreate(filepath.Join(good, "pki"), now)
	if err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if _, err := pki.LoadOrCreate(filepath.Join(other, "pki"), now); err != nil {
		t.Fatal(err)
	}
	// dirWith copies the named CA files of the good or other hub.
	dirWith := func(files map[string]string) string {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "pki"), 0o700); err != nil {
			t.Fatal(err)
		}
		for name, from := range files {
			b, err := os.ReadFile(filepath.Join(from, "pki", name))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "pki", name), b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	empty := t.TempDir()
	for name, tc := range map[string]struct {
		dir, fingerprint string
		at               time.Time
	}{
		"no data directory": {"", "", now},
		"no pki":            {empty, "", now},
		"no key":            {dirWith(map[string]string{"ca.crt": good}), "", now},
		"no certificate":    {dirWith(map[string]string{"ca.key": good}), "", now},
		"key of another CA": {dirWith(map[string]string{"ca.crt": good, "ca.key": other}), "", now},
		"other fingerprint": {other, ca.Fingerprint(), now},
		"not a fingerprint": {good, "abc", now},
		"expired":           {good, "", ca.NotAfter().Add(time.Hour)},
	} {
		if fp, err := VerifyRestoredRootCA(tc.dir, tc.fingerprint, tc.at); err == nil {
			t.Errorf("%s: accepted, fingerprint %s", name, fp)
		}
	}
	if _, err := os.Stat(filepath.Join(empty, "pki")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a check must create nothing: %v", err)
	}
	// The expected fingerprint may be written as a person copies it.
	written := strings.ToUpper(strings.TrimPrefix(ca.Fingerprint(), "sha256:"))
	if _, err := VerifyRestoredRootCA(good, written, now); err != nil {
		t.Errorf("expected fingerprint: %v", err)
	}
}

func TestRootKeyBackupAndRestoreToSecondHub(t *testing.T) {
	t.Parallel()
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

	fp, err := VerifyRestoredRootCA(dstDir, ca.Fingerprint(), now)
	if err != nil {
		t.Fatalf("VerifyRestoredRootCA: %v", err)
	}
	if fp != ca.Fingerprint() {
		t.Fatalf("restored root fingerprint mismatch: got %s, want %s", fp, ca.Fingerprint())
	}
}
