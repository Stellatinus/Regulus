package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrHubCAMismatch is returned when the peer's TLS certificate chain does not
// contain the CA pinned by the agent.
var ErrHubCAMismatch = errors.New("the hub is not the one this agent was enrolled with: its CA does not match the pinned fingerprint")

// ErrNotHubCert is returned when the peer's TLS certificate is not a hub
// listener certificate.
var ErrNotHubCert = errors.New("the hub presented a certificate that is not a hub certificate")

// IsHubMismatch reports whether err indicates that the peer answered TLS with
// a CA or certificate that does not match the agent's pinned hub, rather than
// being unreachable. It also matches gRPC status errors that flatten the TLS
// handshake error into a string.
func IsHubMismatch(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrHubCAMismatch) || errors.Is(err, ErrNotHubCert) {
		return true
	}
	s := err.Error()
	return strings.Contains(s, ErrHubCAMismatch.Error()) || strings.Contains(s, ErrNotHubCert.Error())
}

// NewAgentKey makes the key pair of an agent and the certificate request to
// send to the hub. The key stays on the agent.
func NewAgentKey() (*ecdsa.PrivateKey, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: "regulus-agent"},
	}, key)
	if err != nil {
		return nil, nil, err
	}
	return key, csr, nil
}

// PinnedClientTLS is the TLS configuration of an agent. It trusts a hub if the
// certificate it presents is signed by a CA with the given fingerprint, and
// ignores the host name: the pinned CA only signs the certificates of one hub,
// so the name adds nothing, and the hub may be reached by any address. cert may
// be nil, which is the case for enrollment.
func PinnedClientTLS(fingerprint string, cert *tls.Certificate) (*tls.Config, error) {
	pin, err := ParseFingerprint(fingerprint)
	if err != nil {
		return nil, err
	}
	cfg := &tls.Config{
		MinVersion: tls.VersionTLS13,
		// The standard check needs a matching host name; the pinned check below
		// replaces it and is not optional.
		InsecureSkipVerify:    true, //nolint:gosec // see above
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error { return verifyPinned(pin, raw, time.Now()) },
	}
	if cert != nil {
		cfg.Certificates = []tls.Certificate{*cert}
	}
	return cfg, nil
}

// verifyPinned checks that the chain sent by the hub contains a CA whose
// fingerprint is pin and that the first certificate is a valid server
// certificate signed by it.
func verifyPinned(pin string, raw [][]byte, now time.Time) error {
	if len(raw) == 0 {
		return errors.New("the hub sent no certificate")
	}
	certs := make([]*x509.Certificate, len(raw))
	for i, der := range raw {
		c, err := x509.ParseCertificate(der)
		if err != nil {
			return fmt.Errorf("parse certificate: %w", err)
		}
		certs[i] = c
	}
	roots := x509.NewCertPool()
	found := false
	for _, c := range certs[1:] {
		if Fingerprint(c.Raw) == pin {
			roots.AddCert(c)
			found = true
		}
	}
	if !found {
		return ErrHubCAMismatch
	}
	if _, err := certs[0].Verify(x509.VerifyOptions{
		Roots:       roots,
		CurrentTime: now,
		KeyUsages:   []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err != nil {
		return err
	}
	// A hub before #316 put no kind on its listener certificate, so a
	// certificate without one is accepted; one with a kind must be the hub's.
	if hasKindMark(certs[0]) {
		if kind, _, ok := kindOf(certs[0]); !ok || kind != KindHub {
			return ErrNotHubCert
		}
	}
	return nil
}
