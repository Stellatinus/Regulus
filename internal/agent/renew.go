package agent

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// The renewal of the agent's client certificate (#128, docs/decisions.md). The
// certificate lasts five years; in the last year the agent asks the hub, over
// the connection it already has, for a new one for the same key, saves it next
// to the old one and presents it at the next connection. No token and no new
// enrollment are needed, and the connection is not dropped.
const (
	// RenewBefore is how long before its end an agent starts asking.
	RenewBefore = 365 * 24 * time.Hour
	// renewCheckEvery is how often a running agent looks at its certificate.
	renewCheckEvery = 12 * time.Hour
	renewTimeout    = 30 * time.Second
)

// clientCertificate is the certificate presented at a handshake.
func (c *Credentials) clientCertificate(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return &tls.Certificate{Certificate: [][]byte{c.CertDER}, PrivateKey: c.Key}, nil
}

func (c *Credentials) certDER() []byte {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.CertDER
}

// NotAfter is when the certificate the agent presents ends.
func (c *Credentials) NotAfter() (time.Time, error) {
	cert, err := x509.ParseCertificate(c.certDER())
	if err != nil {
		return time.Time{}, err
	}
	return cert.NotAfter, nil
}

// RenewIfDue asks the hub for a new certificate when the one the agent holds
// ends within RenewBefore, checks the answer and saves it in dir. It reports
// whether the certificate was replaced. A hub that does not know the call
// (UNIMPLEMENTED), one that finds it too early (FAILED_PRECONDITION) and a
// failure to reach it are not errors worth stopping for: the agent asks again
// at its next check, and its certificate works until it ends.
func (c *Credentials) RenewIfDue(ctx context.Context, conn grpc.ClientConnInterface, dir string, now time.Time) (bool, error) {
	end, err := c.NotAfter()
	if err != nil {
		return false, err
	}
	if end.Sub(now) > RenewBefore {
		return false, nil
	}
	// The same key: only the certificate file changes, so a crash cannot leave a
	// key that does not match its certificate. A new key is a later step.
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "regulus-agent"}}, c.Key)
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, renewTimeout)
	defer cancel()
	res, err := agentv1.NewAgentServiceClient(conn).RenewCertificate(ctx, &agentv1.RenewCertificateRequest{CsrDer: csr})
	if err != nil {
		switch status.Code(err) {
		case codes.Unimplemented:
			return false, errors.New("the hub is too old to renew certificates: update it")
		case codes.FailedPrecondition:
			return false, nil
		}
		return false, fmt.Errorf("renew the certificate: %w", err)
	}
	if err := c.checkRenewed(res.GetCertificateDer(), end); err != nil {
		return false, fmt.Errorf("the hub's new certificate is not usable: %w", err)
	}
	if err := saveCertificate(dir, res.GetCertificateDer()); err != nil {
		return false, fmt.Errorf("save the new certificate: %w", err)
	}
	c.mu.Lock()
	c.CertDER = res.GetCertificateDer()
	c.mu.Unlock()
	return true, nil
}

// checkRenewed refuses a certificate that is not for this agent, this key, this
// hub's CA, or that does not last longer than the one it replaces.
func (c *Credentials) checkRenewed(der []byte, oldEnd time.Time) error {
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return err
	}
	pub, ok := cert.PublicKey.(*ecdsa.PublicKey)
	if !ok || !pub.Equal(&c.Key.PublicKey) {
		return errors.New("it is for another key")
	}
	if cert.Subject.CommonName != c.AgentID {
		return errors.New("it is for another agent")
	}
	ca, err := x509.ParseCertificate(c.CADER)
	if err != nil {
		return err
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	if _, err := cert.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		return err
	}
	if !cert.NotAfter.After(oldEnd) {
		return errors.New("it does not last longer than the one in use")
	}
	return nil
}

// saveCertificate replaces agent.crt: the new file is written beside it and
// renamed over it, so the file is always a whole certificate.
func saveCertificate(dir string, der []byte) error {
	tmp, err := os.CreateTemp(dir, ".agent.crt-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := errors.Join(tmp.Chmod(0o644), tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, certFile))
}

// RunRenewal looks at the certificate when it starts (after a short wait, so a
// restart loop does not ask each time) and every 12 hours, until ctx ends, and
// renews it when it is due.
func (c *Credentials) RunRenewal(ctx context.Context, conn grpc.ClientConnInterface, dir string, log *slog.Logger) {
	c.runRenewal(ctx, conn, dir, log, time.Minute, renewCheckEvery, time.Now)
}

func (c *Credentials) runRenewal(ctx context.Context, conn grpc.ClientConnInterface, dir string, log *slog.Logger, first, every time.Duration, now func() time.Time) {
	wait := first
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = every
		renewed, err := c.RenewIfDue(ctx, conn, dir, now())
		switch {
		case err != nil && ctx.Err() == nil:
			log.Warn("the agent certificate could not be renewed", "err", err)
		case renewed:
			end, _ := c.NotAfter()
			log.Info("the agent certificate was renewed", "valid_until", end.UTC().Format("2006-01-02"))
		}
	}
}
