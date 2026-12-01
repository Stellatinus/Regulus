// Package notifytest has the fake servers the tests of the notifications use: a
// mail server that speaks enough SMTP (EHLO, STARTTLS, AUTH PLAIN, MAIL, RCPT,
// DATA) and keeps what it was sent. It is only imported by tests.
package notifytest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"fmt"
	"math/big"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"
)

// FakeSMTP is a mail server for tests: it speaks enough SMTP (EHLO, STARTTLS,
// AUTH PLAIN, MAIL, RCPT, DATA) and keeps what it was sent.
type FakeSMTP struct {
	t        *testing.T
	ln       net.Listener
	cert     tls.Certificate
	pool     *x509.CertPool
	implicit bool // TLS from the first byte
	NoTLS    bool // does not offer STARTTLS
	User     string
	Pass     string

	mu       sync.Mutex
	messages []Mail
	AuthSeen []string
	Plain    int // connections that sent DATA without TLS
	FailData int // answer 451 to this many DATAs
}

// Mail is one message the server accepted.
type Mail struct {
	From string
	To   []string
	Data string
}

// New starts a server on a free local port; with implicit it speaks TLS from the
// first byte, else it offers STARTTLS.
func New(t *testing.T, implicit bool) *FakeSMTP {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "mail.test"}, DNSNames: []string{"localhost", "mail.test"},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:   time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IsCA: true, BasicConstraintsValid: true,
	}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	leaf, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &FakeSMTP{t: t, ln: ln, cert: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool: pool, implicit: implicit, User: "mailer", Pass: "s3cret-password"}
	t.Cleanup(func() { _ = ln.Close() })
	go s.serve()
	return s
}

func (s *FakeSMTP) Addr() (string, int) {
	h, p, _ := net.SplitHostPort(s.ln.Addr().String())
	var port int
	_, _ = fmt.Sscanf(p, "%d", &port)
	return h, port
}

// ClientTLS is what a client needs to trust the server.
func (s *FakeSMTP) ClientTLS() *tls.Config {
	return &tls.Config{RootCAs: s.pool, MinVersion: tls.VersionTLS12}
}

func (s *FakeSMTP) tlsConfig() *tls.Config {
	return &tls.Config{Certificates: []tls.Certificate{s.cert}, MinVersion: tls.VersionTLS12}
}

func (s *FakeSMTP) serve() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.session(c)
	}
}

func (s *FakeSMTP) session(c net.Conn) {
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	encrypted := false
	if s.implicit {
		c = tls.Server(c, s.tlsConfig())
		encrypted = true
	}
	tp := textproto.NewConn(c)
	_ = tp.PrintfLine("220 mail.test ESMTP")
	var from string
	var to []string
	authed := false
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return
		}
		cmd := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
			_ = tp.PrintfLine("250-mail.test")
			if !s.NoTLS && !encrypted {
				_ = tp.PrintfLine("250-STARTTLS")
			}
			_ = tp.PrintfLine("250-AUTH PLAIN")
			_ = tp.PrintfLine("250 8BITMIME")
		case cmd == "STARTTLS":
			_ = tp.PrintfLine("220 go ahead")
			c = tls.Server(c, s.tlsConfig())
			tp = textproto.NewConn(c)
			encrypted = true
		case strings.HasPrefix(cmd, "AUTH PLAIN"):
			raw, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(line[len("AUTH PLAIN"):]))
			parts := strings.Split(string(raw), "\x00")
			s.mu.Lock()
			s.AuthSeen = append(s.AuthSeen, strings.Join(parts, "|"))
			s.mu.Unlock()
			if len(parts) == 3 && parts[1] == s.User && parts[2] == s.Pass {
				authed = true
				_ = tp.PrintfLine("235 ok")
			} else {
				_ = tp.PrintfLine("535 no")
			}
		case strings.HasPrefix(cmd, "MAIL FROM:"):
			if s.User != "" && !authed && s.Pass != "" && s.requireAuth() {
				_ = tp.PrintfLine("530 authentication required")
				continue
			}
			from = strings.Trim(strings.Fields(line[len("MAIL FROM:"):])[0], "<> ")
			_ = tp.PrintfLine("250 ok")
		case strings.HasPrefix(cmd, "RCPT TO:"):
			to = append(to, strings.Trim(line[len("RCPT TO:"):], "<> "))
			_ = tp.PrintfLine("250 ok")
		case cmd == "DATA":
			s.mu.Lock()
			fail := s.FailData > 0
			if fail {
				s.FailData--
			}
			s.mu.Unlock()
			if fail {
				_ = tp.PrintfLine("451 try later")
				continue
			}
			_ = tp.PrintfLine("354 go")
			data, err := tp.ReadDotBytes()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.messages = append(s.messages, Mail{from, to, string(data)})
			if !encrypted {
				s.Plain++
			}
			s.mu.Unlock()
			_ = tp.PrintfLine("250 queued")
		case cmd == "QUIT":
			_ = tp.PrintfLine("221 bye")
			return
		default:
			_ = tp.PrintfLine("500 what")
		}
	}
}

func (s *FakeSMTP) requireAuth() bool { return s.Pass != "" }

func (s *FakeSMTP) Sent() []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Mail(nil), s.messages...)
}
