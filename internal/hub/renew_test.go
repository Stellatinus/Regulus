package hub

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/CodexCircle/Regulus/internal/agent"
)

// enrollAged enrolls an agent whose certificate has about half a year left: the
// hub's clock is set back for the enrollment, as if it had run for four and a
// half years.
func enrollAged(t *testing.T, h *Hub, dir string) *agent.Credentials {
	t.Helper()
	past := time.Now().Add(-4*365*24*time.Hour - 180*24*time.Hour)
	h.fleet.SetClock(func() time.Time { return past })
	grant, err := h.CreateEnrollment(context.Background(), "admin", "old-server", 0)
	h.fleet.SetClock(time.Now)
	if err != nil {
		t.Fatal(err)
	}
	h.fleet.SetClock(func() time.Time { return past })
	creds, err := agent.Enroll(context.Background(), h.AgentAddr(), grant.CAFingerprint, grant.Token, "9.9.9", dir)
	h.fleet.SetClock(time.Now)
	if err != nil {
		t.Fatalf("enroll: %v", err)
	}
	return creds
}

// An agent whose certificate has under a year left renews it over its mTLS
// connection, without a token and without dropping, and keeps working with the
// new one after it reconnects (#128).
func TestAnAgentRenewsItsCertificateWithoutANewToken(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	dir := t.TempDir()
	creds := enrollAged(t, h, dir)
	oldEnd, _ := creds.NotAfter()
	if left := time.Until(oldEnd); left > 200*24*time.Hour || left < 100*24*time.Hour {
		t.Fatalf("test set-up: the certificate has %v left", left)
	}
	runAgentVersion(t, h, creds, "9.9.9")
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })

	conn, err := creds.Dial(h.AgentAddr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	renewed, err := creds.RenewIfDue(context.Background(), conn, dir, time.Now())
	if err != nil || !renewed {
		t.Fatalf("renewed = %v, %v", renewed, err)
	}
	newEnd, _ := creds.NotAfter()
	if newEnd.Sub(oldEnd) < 4*365*24*time.Hour {
		t.Errorf("the new certificate ends %v, the old one %v", newEnd, oldEnd)
	}
	// It is on disk, for the next start, and the same agent and key.
	loaded, err := agent.LoadCredentials(dir)
	if err != nil {
		t.Fatal(err)
	}
	if end, _ := loaded.NotAfter(); !end.Equal(newEnd) || loaded.AgentID != creds.AgentID {
		t.Errorf("on disk: %v for %s", end, loaded.AgentID)
	}
	// The connection that was open is not dropped, and the hub knows the new end.
	if len(h.Agents()) != 1 {
		t.Error("the agent was dropped by the renewal")
	}
	// A new connection with the new certificate works; the registry has the new end.
	runAgentVersion(t, h, loaded, "9.9.9")
	waitFor(t, "the registry to show the new certificate end", func() bool {
		reg, _ := h.fleet.Agents(context.Background())
		for _, a := range reg {
			if a.ID == creds.AgentID {
				return a.CertNotAfter.Sub(newEnd).Abs() < time.Second
			}
		}
		return false
	})
	// Asked again at once, a certificate with years left is not renewed again.
	again, err := loaded.RenewIfDue(context.Background(), conn, dir, time.Now())
	if err != nil || again {
		t.Errorf("a second renewal: %v, %v", again, err)
	}
	entries, _ := h.auth.Audit(context.Background(), 50)
	found := false
	for _, e := range entries {
		found = found || (e.Event == "agent_cert_renewed" && e.Target == creds.AgentID)
	}
	if !found {
		t.Error("no agent_cert_renewed event")
	}
}

// The hub does not renew a certificate that has years left, and an agent with a
// fresh one does not even ask.
func TestAFreshCertificateIsNotRenewed(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	dir := t.TempDir()
	grant, _ := h.CreateEnrollment(context.Background(), "admin", "new", 0)
	creds, err := agent.Enroll(context.Background(), h.AgentAddr(), grant.CAFingerprint, grant.Token, "9.9.9", dir)
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := creds.Dial(h.AgentAddr())
	t.Cleanup(func() { _ = conn.Close() })
	if renewed, err := creds.RenewIfDue(context.Background(), conn, dir, time.Now()); renewed || err != nil {
		t.Errorf("a fresh certificate: %v, %v", renewed, err)
	}
	// Told it is late in its life (a clock far ahead), the hub still says no.
	renewed, err := creds.RenewIfDue(context.Background(), conn, dir, time.Now().Add(4*365*24*time.Hour+200*24*time.Hour))
	if renewed || err != nil {
		t.Errorf("the hub renewed a certificate with years left: %v, %v", renewed, err)
	}
}

// A revoked agent that tries to renew is refused, and an agent whose
// certificate has ended cannot connect at all (that is what renewal prevents).
func TestARevokedAgentCannotRenewItsCertificate(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	dir := t.TempDir()
	creds := enrollAged(t, h, dir)
	if err := h.RevokeAgent(context.Background(), "admin", creds.AgentID); err != nil {
		t.Fatal(err)
	}
	conn, _ := creds.Dial(h.AgentAddr())
	t.Cleanup(func() { _ = conn.Close() })
	renewed, err := creds.RenewIfDue(context.Background(), conn, dir, time.Now())
	if renewed || err == nil {
		t.Fatalf("a revoked agent renewed: %v, %v", renewed, err)
	}
	var st interface{ GRPCStatus() *status.Status }
	if !errors.As(err, &st) || st.GRPCStatus().Code() != codes.PermissionDenied {
		t.Errorf("error = %v, want PermissionDenied", err)
	}
	if end, _ := creds.NotAfter(); time.Until(end) > 200*24*time.Hour {
		t.Error("the revoked agent got a new certificate")
	}
}

func TestAnExpiredCertificateIsRefusedAndTheAgentMustEnrollAgain(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	past := time.Now().Add(-5*365*24*time.Hour - 48*time.Hour)
	h.fleet.SetClock(func() time.Time { return past })
	grant, _ := h.CreateEnrollment(context.Background(), "admin", "ancient", 0)
	creds, err := agent.Enroll(context.Background(), h.AgentAddr(), grant.CAFingerprint, grant.Token, "9.9.9", t.TempDir())
	h.fleet.SetClock(time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if end, _ := creds.NotAfter(); end.After(time.Now()) {
		t.Fatalf("test set-up: the certificate ends %v", end)
	}
	conn, _ := creds.Dial(h.AgentAddr())
	t.Cleanup(func() { _ = conn.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := creds.RenewIfDue(ctx, conn, t.TempDir(), time.Now()); err == nil {
		t.Error("an agent with an expired certificate renewed over mTLS")
	}
}

// A renewal also makes a new key, and key and certificate are replaced together:
// the pair goes into one file, the old files stay until the new pair has
// connected, and a crash at any step leaves an agent that can connect (#653).
func TestARenewalRotatesTheKeyAndAnyCrashLeavesAnAgentThatCanConnect(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	dir := t.TempDir()
	creds := enrollAged(t, h, dir)
	oldKey := *creds.Key
	oldKeyPEM, _ := os.ReadFile(filepath.Join(dir, "agent.key"))
	oldCertPEM, _ := os.ReadFile(filepath.Join(dir, "agent.crt"))
	runAgentVersion(t, h, creds, "9.9.9")
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })

	conn, err := creds.Dial(h.AgentAddr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if renewed, err := creds.RenewIfDue(context.Background(), conn, dir, time.Now()); err != nil || !renewed {
		t.Fatalf("renewed = %v, %v", renewed, err)
	}
	if creds.Key.PublicKey.Equal(&oldKey.PublicKey) {
		t.Fatal("the renewed agent kept its old key")
	}
	// The old pair is untouched on disk, the new one is in one file.
	if k, _ := os.ReadFile(filepath.Join(dir, "agent.key")); string(k) != string(oldKeyPEM) {
		t.Error("agent.key changed before the new pair connected")
	}
	if c, _ := os.ReadFile(filepath.Join(dir, "agent.crt")); string(c) != string(oldCertPEM) {
		t.Error("agent.crt changed before the new pair connected")
	}
	if _, err := os.Stat(filepath.Join(dir, "agent.next.pem")); err != nil {
		t.Fatalf("the new pair is not on disk: %v", err)
	}

	// Crash 1: the agent dies right after the renewal. The next start loads the
	// new pair whole and connects with it.
	loaded, err := agent.LoadCredentials(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Key.PublicKey.Equal(&creds.Key.PublicKey) {
		t.Fatal("the next start did not load the new key")
	}
	connected := make(chan struct{}, 8)
	conn2, err := loaded.Dial(h.AgentAddr())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = agent.Run(ctx, conn2, agent.Options{
			Version: "9.9.9", ID: loaded.AgentID, Log: quiet(), MinBackoff: 20 * time.Millisecond, MaxBackoff: 50 * time.Millisecond,
			Connected: func() {
				if err := loaded.Confirm(dir); err != nil {
					t.Errorf("confirm: %v", err)
				}
				connected <- struct{}{}
			},
		})
		_ = conn2.Close()
	}()
	t.Cleanup(func() { cancel(); <-done })
	select {
	case <-connected:
	case <-time.After(10 * time.Second):
		t.Fatal("the agent did not connect with its new pair")
	}
	// Confirmed: agent.key and agent.crt are the new pair, agent.next.pem is gone.
	if _, err := os.Stat(filepath.Join(dir, "agent.next.pem")); !os.IsNotExist(err) {
		t.Errorf("agent.next.pem is still there: %v", err)
	}
	final, err := agent.LoadCredentials(dir)
	if err != nil || !final.Key.PublicKey.Equal(&creds.Key.PublicKey) {
		t.Fatalf("after the confirmation the files hold %v (%v)", final, err)
	}
}

// A damaged agent.next.pem (a crash cannot make one, the file is renamed whole,
// but a disk can) is ignored: the old pair is used and the agent still connects.
func TestADamagedNextPairIsIgnoredAndTheOldPairStillConnects(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	dir := t.TempDir()
	creds := enrollAged(t, h, dir)
	if err := os.WriteFile(filepath.Join(dir, "agent.next.pem"), []byte("-----BEGIN EC PRIVATE KEY-----\nnot a key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := agent.LoadCredentials(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Key.PublicKey.Equal(&creds.Key.PublicKey) {
		t.Fatal("a damaged next file replaced the old key")
	}
	runAgentVersion(t, h, loaded, "9.9.9")
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })
}

// A crash during the confirmation, after the key was written and before the
// certificate, leaves agent.next.pem, which is preferred and whole: the agent
// connects and finishes the confirmation.
func TestACrashDuringTheConfirmationLeavesAPairThatConnects(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	dir := t.TempDir()
	creds := enrollAged(t, h, dir)
	runAgentVersion(t, h, creds, "9.9.9")
	waitFor(t, "the agent", func() bool { return len(h.Agents()) == 1 })
	conn, _ := creds.Dial(h.AgentAddr())
	t.Cleanup(func() { _ = conn.Close() })
	if renewed, err := creds.RenewIfDue(context.Background(), conn, dir, time.Now()); err != nil || !renewed {
		t.Fatalf("renewed = %v, %v", renewed, err)
	}
	// The crash: the new key is already agent.key, the certificate is the old one.
	next, err := os.ReadFile(filepath.Join(dir, "agent.next.pem"))
	if err != nil {
		t.Fatal(err)
	}
	keyEnd := strings.Index(string(next), "-----END EC PRIVATE KEY-----\n") + len("-----END EC PRIVATE KEY-----\n")
	if err := os.WriteFile(filepath.Join(dir, "agent.key"), next[:keyEnd], 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := agent.LoadCredentials(dir)
	if err != nil {
		t.Fatalf("a crash during the confirmation made the credentials unloadable: %v", err)
	}
	if !loaded.Key.PublicKey.Equal(&creds.Key.PublicKey) {
		t.Fatal("the next start did not use the whole pair")
	}
	runAgentVersion(t, h, loaded, "9.9.9")
	waitFor(t, "the registry to hold the renewed certificate", func() bool {
		reg, _ := h.fleet.Agents(context.Background())
		end, _ := loaded.NotAfter()
		for _, a := range reg {
			if a.ID == creds.AgentID {
				return a.CertNotAfter.Sub(end).Abs() < time.Second
			}
		}
		return false
	})
}
