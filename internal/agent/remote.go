package agent

import (
	"context"
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/pki"
	"github.com/CodexCircle/Regulus/internal/protocol"
)

const enrollTimeout = 30 * time.Second

// File names inside the agent's data directory.
const (
	keyFile  = "agent.key"
	certFile = "agent.crt"
	caFile   = "ca.crt"
)

// ErrNotEnrolled is returned by LoadCredentials when the agent has no
// credentials yet.
var ErrNotEnrolled = errors.New("the agent is not enrolled")

// Credentials identify an enrolled agent to the hub and tell it which hub to
// trust.
type Credentials struct {
	AgentID  string
	Key      *ecdsa.PrivateKey
	CertDER  []byte
	CADER    []byte
	StateDir string

	// mu guards Key and CertDER once the agent runs: a renewal replaces the
	// pair (renew.go) while connections made later present the new one.
	mu sync.RWMutex
	// pending is true while the pair in use is a renewed one that has not
	// connected to the hub yet (agent.next.pem holds it, the old agent.key and
	// agent.crt are still the old pair); presented says a handshake used it.
	pending, presented bool
}

// LoadCredentials reads the credentials saved in dir by Enroll.
func LoadCredentials(dir string) (*Credentials, error) {
	keyPEM, err := os.ReadFile(filepath.Join(dir, keyFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotEnrolled
	}
	if err != nil {
		return nil, err
	}
	certPEM, err := os.ReadFile(filepath.Join(dir, certFile))
	if err != nil {
		return nil, fmt.Errorf("read agent certificate: %w", err)
	}
	caPEM, err := os.ReadFile(filepath.Join(dir, caFile))
	if err != nil {
		return nil, fmt.Errorf("read CA certificate: %w", err)
	}
	keyBlock, _ := pem.Decode(keyPEM)
	certBlock, _ := pem.Decode(certPEM)
	caBlock, _ := pem.Decode(caPEM)
	if keyBlock == nil || certBlock == nil || caBlock == nil {
		return nil, errors.New("the agent credentials in " + dir + " are damaged: remove them and enroll again")
	}
	key, err := x509.ParseECPrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse agent key: %w", err)
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse agent certificate: %w", err)
	}
	c := &Credentials{AgentID: cert.Subject.CommonName, Key: key, CertDER: certBlock.Bytes, CADER: caBlock.Bytes, StateDir: dir}
	c.useNext(dir)
	return c, nil
}

func (c *Credentials) save(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	keyDER, err := x509.MarshalECPrivateKey(c.Key)
	if err != nil {
		return err
	}
	// The certificate comes last: its presence marks a complete enrollment.
	if err := os.WriteFile(filepath.Join(dir, keyFile), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, caFile), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.CADER}), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, certFile), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.CertDER}), 0o644)
}

// Enroll registers the agent with the hub at hubAddr ("host:port") using a
// token from the dashboard, and saves the credentials in dir. fingerprint is
// the fingerprint of the hub's CA, which the agent checks before it sends the
// token: without it, anyone who can intercept the connection could take it.
func Enroll(ctx context.Context, hubAddr, fingerprint, token, version, dir string) (*Credentials, error) {
	tlsCfg, err := pki.PinnedClientTLS(fingerprint, nil)
	if err != nil {
		return nil, err
	}
	conn, err := grpc.NewClient(hubAddr, grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)))
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()

	key, csr, err := pki.NewAgentKey()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, enrollTimeout)
	defer cancel()
	res, err := agentv1.NewEnrollmentServiceClient(conn).Enroll(ctx, &agentv1.EnrollRequest{
		Token:        token,
		CsrDer:       csr,
		System:       systemInfo(),
		AgentVersion: version,
	})
	if err != nil {
		return nil, fmt.Errorf("enroll with the hub: %w", err)
	}

	want, _ := pki.ParseFingerprint(fingerprint)
	if pki.Fingerprint(res.GetCaCertificateDer()) != want {
		return nil, errors.New("the hub answered with a CA that does not match the fingerprint")
	}
	cert, err := x509.ParseCertificate(res.GetCertificateDer())
	if err != nil || cert.Subject.CommonName != res.GetAgentId() {
		return nil, errors.New("the hub answered with an invalid certificate")
	}
	creds := &Credentials{AgentID: res.GetAgentId(), Key: key, CertDER: res.GetCertificateDer(), CADER: res.GetCaCertificateDer()}
	if err := creds.save(dir); err != nil {
		return nil, fmt.Errorf("save the agent credentials: %w", err)
	}
	return creds, nil
}

// Dial opens the connection to the hub at hubAddr with the credentials. The
// connection is made lazily and re-made by gRPC when it drops.
//
// It pings the hub when it has heard nothing for protocol.KeepaliveTime and
// drops the connection when the answer does not come within
// protocol.KeepaliveTimeout (#222): a hub whose host lost power, or a NAT that
// forgot the flow, is noticed in well under a minute and Run reconnects.
// Without it the agent would believe it is connected until TCP gives up,
// about 15 minutes later. opts are added after these (a later option wins);
// tests use them to shorten the keepalive.
func (c *Credentials) Dial(hubAddr string, opts ...grpc.DialOption) (*grpc.ClientConn, error) {
	var tlsCfg *tls.Config
	var err error
	if c.StateDir != "" {
		store := noderole.NewStore(c.StateDir)
		tlsCfg, err = pki.PinnedClientTLSWithRevocation(pki.Fingerprint(c.CADER), nil, store.IsDelegationRevoked)
	} else {
		tlsCfg, err = pki.PinnedClientTLS(pki.Fingerprint(c.CADER), nil)
	}
	if err != nil {
		return nil, err
	}
	// The certificate is read at each handshake, not once: a connection that
	// is made again after a renewal presents the new certificate (#128).
	tlsCfg.GetClientCertificate = c.clientCertificate
	all := append([]grpc.DialOption{
		grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)),
		grpc.WithKeepaliveParams(ClientKeepalive()),
	}, opts...)
	return grpc.NewClient(hubAddr, all...)
}

// ClientKeepalive is the keepalive of the connection to the hub. It pings even
// with no stream open, between two sessions, which the hub's policy allows.
func ClientKeepalive() keepalive.ClientParameters {
	return keepalive.ClientParameters{
		Time:                protocol.KeepaliveTime,
		Timeout:             protocol.KeepaliveTimeout,
		PermitWithoutStream: true,
	}
}

// CheckHub makes the TLS handshake with the hub at hubAddr, and reports an
// error unless the certificate it presents is signed by the CA these
// credentials pin. It sends nothing else: no token and no message of the
// protocol. `regulus agent set-hub` uses it to refuse an address that is not
// this agent's hub, before it is written to the configuration.
func (c *Credentials) CheckHub(ctx context.Context, hubAddr string) error {
	tlsCfg, err := pki.PinnedClientTLS(pki.Fingerprint(c.CADER), &tls.Certificate{
		Certificate: [][]byte{c.CertDER},
		PrivateKey:  c.Key,
	})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	d := tls.Dialer{NetDialer: &net.Dialer{}, Config: tlsCfg}
	conn, err := d.DialContext(ctx, "tcp", hubAddr)
	if err != nil {
		return err
	}
	return conn.Close()
}

// ResetDataDir removes the agent's credentials and enrollment state inside dir
// while keeping dir itself (and its ownership and permissions) intact, so the
// node is deactivated and ready to be enrolled again with a new token (#974).
// A missing directory is treated as already clean.
func ResetDataDir(dir string) error {
	clean := filepath.Clean(dir)
	if dir == "" || clean == "/" || clean == "." {
		return fmt.Errorf("refusing to reset unsafe data_dir %q", dir)
	}
	entries, err := os.ReadDir(clean)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(clean, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
