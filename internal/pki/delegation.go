package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"net/url"
	"time"
)

// DelegationValidity is how long a hub-delegation intermediate certificate is
// valid (#107, 90 days; renewed automatically at one third left).
const DelegationValidity = 90 * 24 * time.Hour

// ErrDelegatedCA is returned when a delegated hub attempts to sign another CA
// or delegation certificate.
var ErrDelegatedCA = errors.New("a delegated hub cannot issue a CA or delegation certificate")

// ErrInvalidDelegation is returned when a delegation certificate is not a valid
// path-length-0 hub-delegation intermediate signed by the cluster root.
var ErrInvalidDelegation = errors.New("invalid hub delegation certificate")

// NewDelegationKey generates an ECDSA P-256 key pair and a PKCS#10 certificate
// request on the redundant hub. The private key never leaves the machine.
func NewDelegationKey(hubID string) (*ecdsa.PrivateKey, []byte, error) {
	if !validID(hubID) {
		return nil, nil, fmt.Errorf("invalid hub id %q", hubID)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: hubID},
	}, key)
	if err != nil {
		return nil, nil, err
	}
	return key, csr, nil
}

// SignDelegation signs a path-length-0 intermediate CA certificate of kind
// KindHubDelegation for a redundant hub (#107, #1072). Only the cluster root
// CA may sign a delegation; a delegated CA is refused.
func (ca *CA) SignDelegation(csrDER []byte, hubID string, now time.Time) (certDER []byte, serialHex string, err error) {
	if ca.root != nil {
		return nil, "", ErrDelegatedCA
	}
	if !validID(hubID) {
		return nil, "", fmt.Errorf("invalid hub id %q", hubID)
	}
	csr, err := x509.ParseCertificateRequest(csrDER)
	if err != nil {
		return nil, "", fmt.Errorf("parse certificate request: %w", err)
	}
	if err := csr.CheckSignature(); err != nil {
		return nil, "", fmt.Errorf("certificate request signature: %w", err)
	}
	switch pub := csr.PublicKey.(type) {
	case *ecdsa.PublicKey:
		if pub.Curve != elliptic.P256() && pub.Curve != elliptic.P384() {
			return nil, "", errors.New("use an ECDSA P-256 or P-384 key")
		}
	default:
		return nil, "", errors.New("use an ECDSA P-256 or P-384 key")
	}
	serial, err := newSerial()
	if err != nil {
		return nil, "", err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: hubID},
		NotBefore:             now.Add(-clockSkew),
		NotAfter:              now.Add(DelegationValidity),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
		URIs:                  []*url.URL{kindURI(KindHubDelegation, hubID)},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, csr.PublicKey, ca.key)
	if err != nil {
		return nil, "", err
	}
	return der, serial.Text(16), nil
}

// SignReplication issues the client certificate of the hub-to-redundant
// replication channel (KindReplication) for hubID. Only the cluster root CA
// may issue it.
func (ca *CA) SignReplication(csrDER []byte, hubID string, now time.Time) (certDER []byte, serialHex string, err error) {
	return ca.IssueClient(csrDER, KindReplication, hubID, now)
}

// LoadDelegatedCA builds a CA backed by a hub-delegation intermediate
// certificate, its private key, and the cluster root certificate. A delegated
// CA can sign listener certificates (KindHub) and agent certificates
// (KindAgent), but never another CA or replication certificate.
func LoadDelegatedCA(delegationDER, rootDER []byte, key *ecdsa.PrivateKey, now time.Time) (*CA, error) {
	if key == nil {
		return nil, errors.New("delegation private key is required")
	}
	delegation, err := x509.ParseCertificate(delegationDER)
	if err != nil {
		return nil, fmt.Errorf("parse delegation certificate: %w", err)
	}
	root, err := x509.ParseCertificate(rootDER)
	if err != nil {
		return nil, fmt.Errorf("parse root certificate: %w", err)
	}
	if !isValidDelegationCert(delegation) {
		return nil, ErrInvalidDelegation
	}
	roots := x509.NewCertPool()
	roots.AddCert(root)
	if _, err := delegation.Verify(x509.VerifyOptions{
		Roots:       roots,
		CurrentTime: now,
	}); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidDelegation, err)
	}
	return &CA{cert: delegation, key: key, root: root}, nil
}

func isValidDelegationCert(c *x509.Certificate) bool {
	if !c.BasicConstraintsValid || !c.IsCA || !c.MaxPathLenZero || c.MaxPathLen != 0 {
		return false
	}
	kind, legacy, ok := kindOf(c)
	return ok && !legacy && kind == KindHubDelegation
}
