package fleet

import (
	"context"
	"crypto/x509"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/pki"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

type audit struct {
	mu     sync.Mutex
	events []string
}

func (a *audit) Record(_ context.Context, actor, event, target, detail string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, event+" "+actor+" "+target+" "+detail)
}

func (a *audit) text() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return strings.Join(a.events, "\n")
}

func newService(t *testing.T) (*Service, *audit) {
	t.Helper()
	dir := t.TempDir()
	db := storagetest.Open(t, dir)
	t.Cleanup(func() { _ = db.Close() })
	ca, err := pki.LoadOrCreate(dir+"/pki", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a := &audit{}
	return New(db, ca, a), a
}

func csr(t *testing.T) []byte {
	t.Helper()
	_, der, err := pki.NewAgentKey()
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func TestEnrollmentUsesTheTokenUp(t *testing.T) {
	s, a := newService(t)
	ctx := context.Background()
	token, expires, err := s.CreateToken(ctx, "admin", " Web 1 ", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := expires.Sub(s.now()); got < TokenTTL-time.Minute || got > TokenTTL+time.Minute {
		t.Errorf("token valid for %v, want about %v", got, TokenTTL)
	}

	got, err := s.Enroll(ctx, "10.0.0.5", token, csr(t), "web1.example")
	if err != nil {
		t.Fatalf("enroll: %v", err)
	}
	cert, err := x509.ParseCertificate(got.CertificateDER)
	if err != nil || cert.Subject.CommonName != got.AgentID || !strings.HasPrefix(got.AgentID, "agent-") {
		t.Fatalf("certificate = %v, %v; agent id = %q", cert, err, got.AgentID)
	}
	if string(got.CACertificateDER) != string(s.CA().CertDER()) {
		t.Error("the response does not carry the CA certificate")
	}

	list, _ := s.Agents(ctx)
	if len(list) != 1 || list[0].ID != got.AgentID || list[0].Name != "Web 1" || list[0].Hostname != "web1.example" || list[0].Revoked {
		t.Fatalf("agents = %+v", list)
	}

	// A token works once.
	if _, err := s.Enroll(ctx, "10.0.0.5", token, csr(t), "again"); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("second use: err = %v, want ErrInvalidToken", err)
	}
	if !strings.Contains(a.text(), EventTokenCreated+" admin Web 1") || !strings.Contains(a.text(), EventAgentEnrolled+"  "+got.AgentID) {
		t.Errorf("audit =\n%s", a.text())
	}
	if strings.Contains(a.text(), token) {
		t.Error("the audit log holds the token")
	}
}

func TestTokensExpireAndAreNotStoredInTheClear(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	token, _, _ := s.CreateToken(ctx, "admin", "", 0)
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM enrollment_tokens WHERE token_hash = ?`, token).Scan(&n); err != nil || n != 0 {
		t.Errorf("the raw token is stored: n = %d, err = %v", n, err)
	}
	now := s.now()
	s.now = func() time.Time { return now.Add(TokenTTL + time.Second) }
	if _, err := s.Enroll(ctx, "r", token, csr(t), ""); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("expired token: err = %v, want ErrInvalidToken", err)
	}
}

func TestBadNamesAreRefused(t *testing.T) {
	s, _ := newService(t)
	for _, name := range []string{strings.Repeat("x", 65), "a\nb"} {
		var ne *NameError
		if _, _, err := s.CreateToken(context.Background(), "admin", name, 0); !errors.As(err, &ne) {
			t.Errorf("name %q: err = %v, want a NameError", name, err)
		}
	}
}

func TestABadRequestEnrollsNobodyAndKeepsTheToken(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	token, _, _ := s.CreateToken(ctx, "admin", "", 0)
	var re *RequestError
	if _, err := s.Enroll(ctx, "r", token, []byte("not a csr"), ""); !errors.As(err, &re) {
		t.Fatalf("err = %v, want a RequestError", err)
	}
	if list, _ := s.Agents(ctx); len(list) != 0 {
		t.Errorf("agents = %+v", list)
	}
	if _, err := s.Enroll(ctx, "r", token, csr(t), ""); err != nil {
		t.Errorf("a malformed request must not burn the token: %v", err)
	}
	if _, err := s.Enroll(ctx, "r", token, csr(t), ""); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("reuse after a good enrollment: err = %v", err)
	}
}

func TestAFailedDatabaseWriteKeepsTheToken(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	token, _, _ := s.CreateToken(ctx, "admin", "web", 0)
	// Make the insert of the agent fail after the token was checked.
	if _, err := s.db.Exec(`ALTER TABLE agents RENAME TO agents_away`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enroll(ctx, "r", token, csr(t), ""); err == nil || errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want a database error", err)
	}
	if _, err := s.db.Exec(`ALTER TABLE agents_away RENAME TO agents`); err != nil {
		t.Fatal(err)
	}
	if pending, _ := s.PendingTokens(ctx); len(pending) != 1 {
		t.Fatalf("the token was lost with the failed enrollment: %+v", pending)
	}
	if _, err := s.Enroll(ctx, "r", token, csr(t), ""); err != nil {
		t.Fatalf("the token must still work: %v", err)
	}
}

func TestATokenCanBeUsedOnlyOnceEvenInParallel(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	token, _, _ := s.CreateToken(ctx, "admin", "", 0)
	const tries = 8
	results := make(chan error, tries)
	for range tries {
		go func() {
			_, err := s.Enroll(ctx, "r", token, csr(t), "")
			results <- err
		}()
	}
	ok := 0
	for range tries {
		if err := <-results; err == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("%d enrollments succeeded with one token, want 1", ok)
	}
	if list, _ := s.Agents(ctx); len(list) != 1 {
		t.Fatalf("agents = %d, want 1", len(list))
	}
}

func TestPendingTokensAreListedWithoutTheSecretAndCanBeRevoked(t *testing.T) {
	s, a := newService(t)
	ctx := context.Background()
	token, _, _ := s.CreateToken(ctx, "admin", "web", 0)
	other, _, _ := s.CreateToken(ctx, "ana", "db", 2*time.Hour)

	pending, err := s.PendingTokens(ctx)
	if err != nil || len(pending) != 2 {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
	first, second := pending[0], pending[1]
	if first.Name != "web" || first.CreatedBy != "admin" || second.Name != "db" || second.CreatedBy != "ana" {
		t.Errorf("pending = %+v", pending)
	}
	if got := second.ExpiresAt.Sub(second.CreatedAt); got != 2*time.Hour {
		t.Errorf("ttl = %v, want 2h", got)
	}
	for _, p := range pending {
		if strings.Contains(token, p.ID) || strings.Contains(other, p.ID) {
			t.Errorf("the id %q must not be part of a token", p.ID)
		}
	}

	if err := s.RevokeToken(ctx, "admin", first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enroll(ctx, "r", token, csr(t), ""); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("a revoked token must not enroll: %v", err)
	}
	if err := s.RevokeToken(ctx, "admin", first.ID); !errors.Is(err, ErrTokenNotFound) {
		t.Errorf("revoking twice: %v", err)
	}
	for _, bad := range []string{"", "x", strings.Repeat("g", 16), strings.Repeat("0", 17)} {
		if err := s.RevokeToken(ctx, "admin", bad); !errors.Is(err, ErrTokenNotFound) {
			t.Errorf("id %q: %v", bad, err)
		}
	}
	if _, err := s.Enroll(ctx, "r", other, csr(t), ""); err != nil {
		t.Errorf("the other token must still work: %v", err)
	}
	if !strings.Contains(a.text(), EventTokenRevoked) {
		t.Error("revoking a token is not audited")
	}
	if strings.Contains(a.text(), token) {
		t.Error("the audit log holds a token")
	}
}

func TestTokenLifetime(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	_, expires, err := s.CreateToken(ctx, "admin", "", 15*time.Minute)
	if got := expires.Sub(s.now()); err != nil || got > 15*time.Minute || got < 14*time.Minute {
		t.Fatalf("expires = %v, %v", expires, err)
	}
	for _, ttl := range []time.Duration{time.Second, -time.Hour, MaxTokenTTL + time.Second} {
		var te *TTLError
		if _, _, err := s.CreateToken(ctx, "admin", "", ttl); !errors.As(err, &te) {
			t.Errorf("ttl %v: err = %v, want a TTLError", ttl, err)
		}
	}
}

func TestGuessingTokensIsRateLimited(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	good, _, _ := s.CreateToken(ctx, "admin", "", 0)
	for range maxFailures {
		if _, err := s.Enroll(ctx, "9.9.9.9", "guess", csr(t), ""); !errors.Is(err, ErrInvalidToken) {
			t.Fatalf("guess: err = %v", err)
		}
	}
	if _, err := s.Enroll(ctx, "9.9.9.9", good, csr(t), ""); !errors.Is(err, ErrRateLimited) {
		t.Errorf("after the guesses: err = %v, want ErrRateLimited", err)
	}
	if _, err := s.Enroll(ctx, "8.8.8.8", good, csr(t), ""); err != nil {
		t.Errorf("another address: %v", err)
	}
}

func TestAuthorizeAndRevoke(t *testing.T) {
	s, a := newService(t)
	ctx := context.Background()
	token, _, _ := s.CreateToken(ctx, "admin", "", 0)
	got, _ := s.Enroll(ctx, "r", token, csr(t), "h")
	cert, _ := x509.ParseCertificate(got.CertificateDER)
	serial := cert.SerialNumber.Text(16)

	if err := s.Authorize(ctx, got.AgentID, serial); err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if err := s.Authorize(ctx, got.AgentID, "deadbeef"); !errors.Is(err, ErrRevoked) {
		t.Errorf("another certificate: err = %v, want ErrRevoked", err)
	}
	if err := s.Authorize(ctx, "agent-unknown", serial); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown agent: err = %v, want ErrNotFound", err)
	}

	if err := s.Revoke(ctx, "admin", got.AgentID); err != nil {
		t.Fatal(err)
	}
	if err := s.Authorize(ctx, got.AgentID, serial); !errors.Is(err, ErrRevoked) {
		t.Errorf("revoked: err = %v, want ErrRevoked", err)
	}
	if err := s.Revoke(ctx, "admin", got.AgentID); err != nil { // again: no change, no error
		t.Errorf("revoking twice: %v", err)
	}
	if err := s.Revoke(ctx, "admin", "agent-unknown"); !errors.Is(err, ErrNotFound) {
		t.Errorf("revoking an unknown agent: err = %v, want ErrNotFound", err)
	}
	if n := strings.Count(a.text(), EventAgentRevoked); n != 1 {
		t.Errorf("revocation audited %d times, want 1:\n%s", n, a.text())
	}
	if list, _ := s.Agents(ctx); !list[0].Revoked || list[0].RevokedAt.IsZero() {
		t.Errorf("agents = %+v", list)
	}
}

func TestTheEndOfAnAgentCertificateIsKept(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	token, _, err := s.CreateToken(ctx, "admin", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Enroll(ctx, "10.0.0.5", token, csr(t), "web1")
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(got.CertificateDER)
	list, _ := s.Agents(ctx)
	if len(list) != 1 || !list[0].CertNotAfter.Equal(cert.NotAfter) {
		t.Fatalf("CertNotAfter = %v, want %v", list[0].CertNotAfter, cert.NotAfter)
	}

	// An agent enrolled before the hub kept the date: it is filled in from the
	// certificate it connects with, and only for the serial issued to it.
	if _, err := s.db.ExecContext(ctx, `UPDATE agents SET cert_not_after = NULL`); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.Agents(ctx); !list[0].CertNotAfter.IsZero() {
		t.Fatalf("CertNotAfter = %v, want zero", list[0].CertNotAfter)
	}
	if err := s.CertificateSeen(ctx, got.AgentID, "not-the-serial", cert.NotAfter.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.Agents(ctx); !list[0].CertNotAfter.IsZero() {
		t.Fatalf("a certificate with another serial set the date: %v", list[0].CertNotAfter)
	}
	if err := s.CertificateSeen(ctx, got.AgentID, cert.SerialNumber.Text(16), cert.NotAfter); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.Agents(ctx); !list[0].CertNotAfter.Equal(cert.NotAfter) {
		t.Fatalf("CertNotAfter = %v, want %v", list[0].CertNotAfter, cert.NotAfter)
	}
}

// enrolledAt enrolls an agent with the service's clock at when, and returns its
// id, its serial and its certificate.
func enrolledAt(t *testing.T, s *Service, when time.Time) (id, serial string, cert *x509.Certificate) {
	t.Helper()
	ctx := context.Background()
	s.now = func() time.Time { return when }
	token, _, err := s.CreateToken(ctx, "admin", "db1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	out, err := s.Enroll(ctx, "10.0.0.1", token, csr(t), "db1")
	if err != nil {
		t.Fatal(err)
	}
	cert, err = x509.ParseCertificate(out.CertificateDER)
	if err != nil {
		t.Fatal(err)
	}
	return out.AgentID, cert.SerialNumber.Text(16), cert
}

// A certificate with no kind is renewed whatever it has left, and the new one
// carries the kind (#322).
func TestALegacyCertificateIsRenewedAtOnce(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	now := time.Now()
	id, serial, cert := enrolledAt(t, s, now)
	s.now = func() time.Time { return now }
	if _, err := s.Renew(ctx, id, serial, cert.NotAfter, false, csr(t)); !errors.Is(err, ErrNotDue) {
		t.Fatalf("a certificate with a kind and years left: %v", err)
	}
	res, err := s.Renew(ctx, id, serial, cert.NotAfter, true, csr(t))
	if err != nil {
		t.Fatalf("a legacy certificate with years left: %v", err)
	}
	renewed, err := x509.ParseCertificate(res.CertificateDER)
	if err != nil {
		t.Fatal(err)
	}
	if len(renewed.URIs) != 1 || renewed.URIs[0].String() != "regulus:agent:"+id {
		t.Errorf("the new certificate does not carry the agent kind: %v", renewed.URIs)
	}
}

// The certificate of an agent is renewed in its last year, the new serial
// replaces the old one, and the old one keeps working for a while (#128).
func TestACertificateIsRenewedInItsLastYear(t *testing.T) {
	s, a := newService(t)
	ctx := context.Background()
	t0 := time.Now().Add(-4*365*24*time.Hour - 200*24*time.Hour) // five years less ~165 days left
	id, serial, cert := enrolledAt(t, s, t0)
	now := time.Now()
	s.now = func() time.Time { return now }

	// Too early: a hub does not renew a certificate with years left.
	early, early2, ecert := enrolledAt(t, s, now)
	_ = early2
	if _, err := s.Renew(ctx, early, early2, ecert.NotAfter, false, csr(t)); !errors.Is(err, ErrNotDue) {
		t.Fatalf("renewing at once: %v", err)
	}
	s.now = func() time.Time { return now }

	res, err := s.Renew(ctx, id, serial, cert.NotAfter, false, csr(t))
	if err != nil {
		t.Fatal(err)
	}
	renewed, err := x509.ParseCertificate(res.CertificateDER)
	if err != nil {
		t.Fatal(err)
	}
	newSerial := renewed.SerialNumber.Text(16)
	if newSerial == serial || renewed.Subject.CommonName != id || !renewed.NotAfter.After(cert.NotAfter.Add(3*365*24*time.Hour)) {
		t.Errorf("renewed: serial %s (was %s), id %q, ends %v (was %v)", newSerial, serial, renewed.Subject.CommonName, renewed.NotAfter, cert.NotAfter)
	}
	if len(renewed.URIs) != 1 || renewed.URIs[0].String() != "regulus:agent:"+id {
		t.Errorf("the new certificate does not carry the agent kind: %v", renewed.URIs)
	}
	// Both serials work during the overlap; the new one is in the list.
	for _, sr := range []string{serial, newSerial} {
		if err := s.Authorize(ctx, id, sr); err != nil {
			t.Errorf("serial %s refused during the overlap: %v", sr, err)
		}
	}
	list, _ := s.Agents(ctx)
	for _, ag := range list {
		if ag.ID == id && (!ag.CertNotAfter.Equal(renewed.NotAfter.Truncate(time.Nanosecond)) && ag.CertNotAfter.Sub(renewed.NotAfter).Abs() > time.Second) {
			t.Errorf("cert_not_after = %v, want %v", ag.CertNotAfter, renewed.NotAfter)
		}
	}
	if !strings.Contains(a.text(), EventCertRenewed+"  "+id) {
		t.Errorf("no renewal event: %s", a.text())
	}

	// The agent connects with the new certificate: the old serial stops working at once.
	if err := s.CertificateSeen(ctx, id, newSerial, renewed.NotAfter); err != nil {
		t.Fatal(err)
	}
	if err := s.Authorize(ctx, id, serial); !errors.Is(err, ErrRevoked) {
		t.Errorf("the old serial after the new one was used: %v", err)
	}
	if err := s.Authorize(ctx, id, newSerial); err != nil {
		t.Errorf("the new serial: %v", err)
	}
}

// An answer that never reached the agent does not lock it out: it asks again
// with the certificate it still has, within the overlap, and not after.
func TestALostAnswerDoesNotLockTheAgentOut(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	t0 := time.Now().Add(-4*365*24*time.Hour - 200*24*time.Hour)
	id, serial, cert := enrolledAt(t, s, t0)
	now := time.Now()
	s.now = func() time.Time { return now }

	if _, err := s.Renew(ctx, id, serial, cert.NotAfter, false, csr(t)); err != nil { // the answer is lost
		t.Fatal(err)
	}
	now = now.Add(24 * time.Hour)
	res, err := s.Renew(ctx, id, serial, cert.NotAfter, false, csr(t)) // the agent asks again with the old one
	if err != nil {
		t.Fatalf("asking again with the certificate it still has: %v", err)
	}
	second, _ := x509.ParseCertificate(res.CertificateDER)
	if err := s.Authorize(ctx, id, second.SerialNumber.Text(16)); err != nil {
		t.Errorf("the certificate of the second answer: %v", err)
	}
	if err := s.Authorize(ctx, id, serial); err != nil {
		t.Errorf("the one the agent still holds: %v", err)
	}
	// After the overlap the old one is no good, for connecting and for renewing.
	now = now.Add(RenewOverlap + time.Hour)
	if err := s.Authorize(ctx, id, serial); !errors.Is(err, ErrRevoked) {
		t.Errorf("the old serial after the overlap: %v", err)
	}
	if _, err := s.Renew(ctx, id, serial, cert.NotAfter, false, csr(t)); !errors.Is(err, ErrRevoked) {
		t.Errorf("renewing with a certificate replaced long ago: %v", err)
	}
}

func TestARevokedAgentCannotRenew(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	t0 := time.Now().Add(-4*365*24*time.Hour - 200*24*time.Hour)
	id, serial, cert := enrolledAt(t, s, t0)
	s.now = time.Now
	if err := s.Revoke(ctx, "admin", id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Renew(ctx, id, serial, cert.NotAfter, false, csr(t)); !errors.Is(err, ErrRevoked) {
		t.Errorf("a revoked agent renewed: %v", err)
	}
	if err := s.Authorize(ctx, id, serial); !errors.Is(err, ErrRevoked) {
		t.Errorf("authorize after revoke: %v", err)
	}
	// And a revoked agent that renewed before being revoked is refused too.
	s2, _ := newService(t)
	id2, serial2, cert2 := enrolledAt(t, s2, t0)
	s2.now = time.Now
	res, err := s2.Renew(ctx, id2, serial2, cert2.NotAfter, false, csr(t))
	if err != nil {
		t.Fatal(err)
	}
	renewed, _ := x509.ParseCertificate(res.CertificateDER)
	_ = s2.Revoke(ctx, "admin", id2)
	for _, sr := range []string{serial2, renewed.SerialNumber.Text(16)} {
		if err := s2.Authorize(ctx, id2, sr); !errors.Is(err, ErrRevoked) {
			t.Errorf("serial %s of a revoked agent: %v", sr, err)
		}
	}
}

func TestARenewalWithABadRequestChangesNothing(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	t0 := time.Now().Add(-4*365*24*time.Hour - 200*24*time.Hour)
	id, serial, cert := enrolledAt(t, s, t0)
	s.now = time.Now
	var reqErr *RequestError
	if _, err := s.Renew(ctx, id, serial, cert.NotAfter, false, []byte("not a request")); !errors.As(err, &reqErr) {
		t.Fatalf("a bad request: %v", err)
	}
	if err := s.Authorize(ctx, id, serial); err != nil {
		t.Errorf("the certificate changed: %v", err)
	}
}

func TestForgetRemovesOnlyARevokedServerAndOnlyWhole(t *testing.T) {
	s, a := newService(t)
	ctx := context.Background()
	enroll := func(name string) string {
		token, _, err := s.CreateToken(ctx, "admin", name, 0)
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.Enroll(ctx, "10.0.0.1:1", token, csr(t), "host-"+name)
		if err != nil {
			t.Fatal(err)
		}
		return got.AgentID
	}
	id := enroll("web1")

	if err := s.Forget(ctx, "admin", "agent-unknown", "x", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown: err = %v", err)
	}
	if err := s.Forget(ctx, "admin", id, "web1", nil); !errors.Is(err, ErrNotRevoked) {
		t.Errorf("not revoked: err = %v", err)
	}
	if err := s.Revoke(ctx, "admin", id); err != nil {
		t.Fatal(err)
	}
	if err := s.Forget(ctx, "admin", id, "host-web1", nil); !errors.Is(err, ErrForgetName) {
		t.Errorf("the host name while a name is set: err = %v", err)
	}

	// The detacher fails: nothing is forgotten.
	boom := errors.New("boom")
	if err := s.Forget(ctx, "admin", id, "web1", func(context.Context, *sql.Tx, string, string) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the detacher's", err)
	}
	if list, _ := s.Agents(ctx); len(list) != 1 {
		t.Fatalf("a failed forget removed the server: %+v", list)
	}

	var gotID, gotDetached string
	if err := s.Forget(ctx, "admin", id, "WEB1", func(_ context.Context, _ *sql.Tx, id, d string) error { gotID, gotDetached = id, d; return nil }); err != nil {
		t.Fatal(err)
	}
	if gotID != id || gotDetached != DetachedID(id) || !IsDetachedID(gotDetached) || IsDetachedID(id) {
		t.Errorf("detacher got %q and %q", gotID, gotDetached)
	}
	if list, _ := s.Agents(ctx); len(list) != 0 {
		t.Fatalf("agents = %+v", list)
	}
	if err := s.Forget(ctx, "admin", id, "web1", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("twice: err = %v", err)
	}
	if n := strings.Count(a.text(), EventAgentForgotten); n != 1 {
		t.Errorf("forget audited %d times:\n%s", n, a.text())
	}
	if n := strings.Count(a.text(), EventAgentForgetFailed); n != 2 {
		t.Errorf("refusals audited %d times, want 2:\n%s", n, a.text())
	}
	// A server with no name is confirmed with its host name, then its id.
	id2 := enroll("")
	_ = s.Revoke(ctx, "admin", id2)
	if err := s.Forget(ctx, "admin", id2, id2, nil); !errors.Is(err, ErrForgetName) {
		t.Errorf("the id while a host name is set: err = %v", err)
	}
	if err := s.Forget(ctx, "admin", id2, "host-", nil); err != nil {
		t.Errorf("the host name: err = %v", err)
	}
}
