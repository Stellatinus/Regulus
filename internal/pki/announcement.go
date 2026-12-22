package pki

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrUnsignedStatement is returned when a hub announcement or revocation
	// statement has an empty signature or certificate chain.
	ErrUnsignedStatement = errors.New("statement is unsigned or missing certificate chain")
	// ErrInvalidStatement is returned when a statement payload is malformed.
	ErrInvalidStatement = errors.New("invalid signed statement")
)

// HubAnnouncement is the statement signed by an active (or incoming) hub
// announcing its term, hub id, and addresses (#107, #108, #1074).
type HubAnnouncement struct {
	Term      uint64    `json:"term"`
	HubID     string    `json:"hub_id"`
	Addresses []string  `json:"addresses"`
	IssuedAt  time.Time `json:"issued_at"`
}

// SignedHubAnnouncement carries the canonical payload, its ECDSA signature by
// the hub leaf key, and the certificate chain (leaf, optional hub-delegation
// intermediate, root CA).
type SignedHubAnnouncement struct {
	Payload   []byte
	Signature []byte
	Chain     [][]byte
}

// SignHubAnnouncement signs ann with leafKey and attaches chain (leaf first,
// root CA last).
func SignHubAnnouncement(ann HubAnnouncement, leafKey *ecdsa.PrivateKey, chain [][]byte) (*SignedHubAnnouncement, error) {
	if ann.Term == 0 || ann.HubID == "" || len(ann.Addresses) == 0 {
		return nil, fmt.Errorf("%w: term, hub_id, and addresses are required", ErrInvalidStatement)
	}
	if leafKey == nil || len(chain) == 0 {
		return nil, ErrUnsignedStatement
	}
	ann.IssuedAt = ann.IssuedAt.UTC()
	payload, err := json.Marshal(ann)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(append([]byte("regulus-hub-announcement-v1\x00"), payload...))
	sig, err := ecdsa.SignASN1(rand.Reader, leafKey, digest[:])
	if err != nil {
		return nil, err
	}
	cpChain := make([][]byte, len(chain))
	for i, c := range chain {
		cpChain[i] = append([]byte(nil), c...)
	}
	return &SignedHubAnnouncement{
		Payload:   payload,
		Signature: sig,
		Chain:     cpChain,
	}, nil
}

// VerifyHubAnnouncement verifies signed against pinnedRootFingerprint and
// isRevoked: the chain must verify to the pinned root, the leaf must have
// kind KindHub, any intermediate must be a valid non-revoked KindHubDelegation,
// and the signature must verify under the leaf's public key.
func VerifyHubAnnouncement(signed *SignedHubAnnouncement, pinnedRootFingerprint string, isRevoked func(serialHex string) bool, now time.Time) (HubAnnouncement, error) {
	if signed == nil || len(signed.Signature) == 0 || len(signed.Chain) == 0 || len(signed.Payload) == 0 {
		return HubAnnouncement{}, ErrUnsignedStatement
	}
	pin, err := ParseFingerprint(pinnedRootFingerprint)
	if err != nil {
		return HubAnnouncement{}, err
	}
	if err := verifyPinnedWithRevocation(pin, signed.Chain, now, isRevoked); err != nil {
		return HubAnnouncement{}, err
	}
	leaf, err := x509.ParseCertificate(signed.Chain[0])
	if err != nil {
		return HubAnnouncement{}, fmt.Errorf("parse leaf certificate: %w", err)
	}
	// Require explicit KindHub on announcement leaf certificates.
	if kind, _, ok := kindOf(leaf); !ok || kind != KindHub {
		return HubAnnouncement{}, ErrNotHubCert
	}
	pub, ok := leaf.PublicKey.(*ecdsa.PublicKey)
	if !ok {
		return HubAnnouncement{}, fmt.Errorf("%w: leaf public key is not ECDSA", ErrInvalidStatement)
	}
	digest := sha256.Sum256(append([]byte("regulus-hub-announcement-v1\x00"), signed.Payload...))
	if !ecdsa.VerifyASN1(pub, digest[:], signed.Signature) {
		return HubAnnouncement{}, fmt.Errorf("%w: invalid signature", ErrInvalidStatement)
	}
	var ann HubAnnouncement
	if err := json.Unmarshal(signed.Payload, &ann); err != nil {
		return HubAnnouncement{}, fmt.Errorf("%w: %v", ErrInvalidStatement, err)
	}
	if ann.Term == 0 || ann.HubID == "" || len(ann.Addresses) == 0 {
		return HubAnnouncement{}, fmt.Errorf("%w: missing term, hub_id, or addresses", ErrInvalidStatement)
	}
	return ann, nil
}

// DelegationRevocation is a root-signed statement revoking a hub-delegation
// intermediate certificate by its hex serial (#107, #1074).
type DelegationRevocation struct {
	SerialHex string    `json:"serial_hex"`
	Term      uint64    `json:"term"`
	IssuedAt  time.Time `json:"issued_at"`
}

// SignedDelegationRevocation carries the revocation payload, its signature by
// the cluster root CA key, and the root CA certificate DER.
type SignedDelegationRevocation struct {
	Payload     []byte
	Signature   []byte
	RootCertDER []byte
}

// SignDelegationRevocation signs rev with the cluster root CA. Delegated CAs
// are refused (ErrDelegatedCA).
func SignDelegationRevocation(rev DelegationRevocation, ca *CA) (*SignedDelegationRevocation, error) {
	if ca == nil {
		return nil, errors.New("root CA is required")
	}
	if ca.root != nil {
		return nil, ErrDelegatedCA
	}
	if rev.SerialHex == "" || rev.Term == 0 {
		return nil, fmt.Errorf("%w: serial_hex and term are required", ErrInvalidStatement)
	}
	rev.IssuedAt = rev.IssuedAt.UTC()
	payload, err := json.Marshal(rev)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(append([]byte("regulus-delegation-revocation-v1\x00"), payload...))
	sig, err := ecdsa.SignASN1(rand.Reader, ca.key, digest[:])
	if err != nil {
		return nil, err
	}
	return &SignedDelegationRevocation{
		Payload:     payload,
		Signature:   sig,
		RootCertDER: ca.CertDER(),
	}, nil
}

// VerifyDelegationRevocation verifies a root-signed revocation statement
// against pinnedRootFingerprint.
func VerifyDelegationRevocation(signed *SignedDelegationRevocation, pinnedRootFingerprint string, now time.Time) (DelegationRevocation, error) {
	if signed == nil || len(signed.Signature) == 0 || len(signed.RootCertDER) == 0 || len(signed.Payload) == 0 {
		return DelegationRevocation{}, ErrUnsignedStatement
	}
	pin, err := ParseFingerprint(pinnedRootFingerprint)
	if err != nil {
		return DelegationRevocation{}, err
	}
	if Fingerprint(signed.RootCertDER) != pin {
		return DelegationRevocation{}, ErrHubCAMismatch
	}
	root, err := x509.ParseCertificate(signed.RootCertDER)
	if err != nil {
		return DelegationRevocation{}, fmt.Errorf("parse root certificate: %w", err)
	}
	if !root.IsCA || now.Before(root.NotBefore) || now.After(root.NotAfter) {
		return DelegationRevocation{}, ErrHubCAMismatch
	}
	pub, ok := root.PublicKey.(*ecdsa.PublicKey)
	if !ok {
		return DelegationRevocation{}, fmt.Errorf("%w: root public key is not ECDSA", ErrInvalidStatement)
	}
	digest := sha256.Sum256(append([]byte("regulus-delegation-revocation-v1\x00"), signed.Payload...))
	if !ecdsa.VerifyASN1(pub, digest[:], signed.Signature) {
		return DelegationRevocation{}, fmt.Errorf("%w: invalid signature", ErrInvalidStatement)
	}
	var rev DelegationRevocation
	if err := json.Unmarshal(signed.Payload, &rev); err != nil {
		return DelegationRevocation{}, fmt.Errorf("%w: %v", ErrInvalidStatement, err)
	}
	if rev.SerialHex == "" || rev.Term == 0 {
		return DelegationRevocation{}, fmt.Errorf("%w: missing serial_hex or term", ErrInvalidStatement)
	}
	return rev, nil
}
