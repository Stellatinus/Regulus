package agent

import (
	"context"
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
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
	"github.com/CodexCircle/Regulus/internal/pki"
)

// The renewal of the agent's client certificate (#128,
// docs/decisions/security/pki/0128-agent-certificate-renewal-design-implementation.md). The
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
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending {
		c.presented = true
	}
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

// renewalDue tells whether a certificate that ends at end should be renewed
// now: when it ends within RenewBefore, or when it is a legacy certificate with
// no kind (#322), whatever it has left, so that the hub's legacy path can go
// away once every agent has been updated and has connected.
func renewalDue(cert *x509.Certificate, now time.Time) bool {
	return !pki.HasKind(cert) || cert.NotAfter.Sub(now) <= RenewBefore
}

// RenewIfDue asks the hub for a new certificate when the one the agent holds
// ends within RenewBefore or has no kind (#322), checks the answer and saves it in dir. It reports
// whether the certificate was replaced. A hub that does not know the call
// (UNIMPLEMENTED), one that finds it too early (FAILED_PRECONDITION) and a
// failure to reach it are not errors worth stopping for: the agent asks again
// at its next check, and its certificate works until it ends.
func (c *Credentials) RenewIfDue(ctx context.Context, conn grpc.ClientConnInterface, dir string, now time.Time) (bool, error) {
	old, err := x509.ParseCertificate(c.certDER())
	if err != nil {
		return false, err
	}
	end := old.NotAfter
	if !renewalDue(old, now) {
		return false, nil
	}
	// A new key for the new certificate (#653). Two files cannot be replaced
	// together, so the pair goes into one file, agent.next.pem, written whole and
	// renamed into place; the old agent.key and agent.crt stay as they are until
	// the pair has connected to the hub once (Confirm). A crash at any step leaves
	// the old pair alone or the new pair whole.
	key, csr, err := pki.NewAgentKey()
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
	if err := c.checkRenewed(res.GetCertificateDer(), key, end); err != nil {
		return false, fmt.Errorf("the hub's new certificate is not usable: %w", err)
	}
	if err := saveNext(dir, key, res.GetCertificateDer()); err != nil {
		return false, fmt.Errorf("save the new certificate: %w", err)
	}
	c.mu.Lock()
	c.Key, c.CertDER = key, res.GetCertificateDer()
	c.pending, c.presented = true, false
	c.mu.Unlock()
	return true, nil
}

// checkRenewed refuses a certificate that is not for this agent, this key, this
// hub's CA, or that does not last longer than the one it replaces.
func (c *Credentials) checkRenewed(der []byte, key *ecdsa.PrivateKey, oldEnd time.Time) error {
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return err
	}
	pub, ok := cert.PublicKey.(*ecdsa.PublicKey)
	if !ok || !pub.Equal(&key.PublicKey) {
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

// nextFile holds a renewed pair, the key and the certificate, in one file.
const nextFile = "agent.next.pem"

// writeAtomic writes data to dir/name through a temporary file in the same
// directory: the file is flushed and renamed into place, and the directory is
// flushed, so name is always whole, old or new.
func writeAtomic(dir, name string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(dir, "."+name+"-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := errors.Join(tmp.Chmod(mode), tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

func pairPEM(key *ecdsa.PrivateKey, der []byte) ([]byte, error) {
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	out := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return append(out, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...), nil
}

// saveNext writes the renewed pair to agent.next.pem.
func saveNext(dir string, key *ecdsa.PrivateKey, der []byte) error {
	data, err := pairPEM(key, der)
	if err != nil {
		return err
	}
	return writeAtomic(dir, nextFile, data, 0o600)
}

// useNext makes the credentials the renewed pair of agent.next.pem when there is
// one and it is whole and for this agent, this CA and this key; a file that is
// not (damaged, or for another agent) is ignored and the old pair is used.
func (c *Credentials) useNext(dir string) {
	data, err := os.ReadFile(filepath.Join(dir, nextFile))
	if err != nil {
		return
	}
	keyBlock, rest := pem.Decode(data)
	certBlock, _ := pem.Decode(rest)
	if keyBlock == nil || certBlock == nil {
		return
	}
	key, err := x509.ParseECPrivateKey(keyBlock.Bytes)
	if err != nil {
		return
	}
	if err := c.checkRenewed(certBlock.Bytes, key, time.Time{}); err != nil {
		return
	}
	c.mu.Lock()
	c.Key, c.CertDER = key, certBlock.Bytes
	c.pending, c.presented = true, false
	c.mu.Unlock()
}

// Confirm makes a renewed pair the pair of agent.key and agent.crt, once a
// handshake has used it and the hub has accepted the agent on that connection:
// until then the old files stay. It writes the key and then the certificate,
// each whole, and only then removes agent.next.pem, which is preferred at the
// next start, so a crash in between leaves a pair that works. It does nothing
// for a pair that is already confirmed or has not been presented.
func (c *Credentials) Confirm(dir string) error {
	c.mu.Lock()
	if !c.pending || !c.presented {
		c.mu.Unlock()
		return nil
	}
	key, der := c.Key, c.CertDER
	c.mu.Unlock()
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	if err := writeAtomic(dir, keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return err
	}
	if err := writeAtomic(dir, certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(dir, nextFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	c.mu.Lock()
	c.pending = false
	c.mu.Unlock()
	return nil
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
