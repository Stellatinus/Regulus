package notify

import (
	"bufio"
	"crypto/tls"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/notify/notifytest"
)

func emailConfig(s *notifytest.FakeSMTP, security string) EmailConfig {
	h, p := s.Addr()
	return EmailConfig{Host: h, Port: p, Security: security, Username: s.User, Password: s.Pass, From: "Regulus <regulus@example.test>", To: []string{"ops@example.test", "Dana <dana@example.test>"}}
}

func clientTLS(s *notifytest.FakeSMTP) *tls.Config { return s.ClientTLS() }

func TestEmailOverSTARTTLSAndOverTLSCarriesTheMessage(t *testing.T) {
	for _, mode := range []string{SecurityStartTLS, SecurityTLS} {
		t.Run(mode, func(t *testing.T) {
			s := notifytest.New(t, mode == SecurityTLS)
			cfg := emailConfig(s, mode)
			err := sendEmail(t.Context(), cfg, clientTLS(s), "[Regulus] critical: Disk full on è server", "Line one.\nLine two with an accent: città.\n", "alerts", time.Now())
			if err != nil {
				t.Fatal(err)
			}
			got := s.Sent()
			if len(got) != 1 {
				t.Fatalf("%d messages", len(got))
			}
			if got[0].From != "regulus@example.test" || len(got[0].To) != 2 || got[0].To[1] != "dana@example.test" {
				t.Errorf("envelope = %+v", got[0])
			}
			m, err := mail.ReadMessage(strings.NewReader(got[0].Data))
			if err != nil {
				t.Fatal(err)
			}
			subject, _ := (&mimeDecoder).DecodeHeader(m.Header.Get("Subject"))
			if subject != "[Regulus] critical: Disk full on è server" {
				t.Errorf("subject = %q", subject)
			}
			if m.Header.Get("X-Regulus-Event") != "alerts" || m.Header.Get("Auto-Submitted") != "auto-generated" {
				t.Errorf("headers = %v", m.Header)
			}
			body := readAll(t, m)
			if !strings.Contains(body, "città") || !strings.Contains(body, "Line two") {
				t.Errorf("body = %q", body)
			}
			if s.Plain != 0 {
				t.Error("the message crossed a connection without TLS")
			}
			// The password went in an AUTH over TLS only.
			if len(s.AuthSeen) != 1 || !strings.HasSuffix(s.AuthSeen[0], "|mailer|s3cret-password") {
				t.Errorf("auth = %v", s.AuthSeen)
			}
		})
	}
}

func TestEmailRefusesAServerWithoutSTARTTLSAndNeverSendsAPasswordInTheClear(t *testing.T) {
	s := notifytest.New(t, false)
	s.NoTLS = true
	cfg := emailConfig(s, SecurityStartTLS)
	if err := sendEmail(t.Context(), cfg, clientTLS(s), "x", "y", "alerts", time.Now()); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("a server without STARTTLS: %v", err)
	}
	if len(s.AuthSeen) != 0 || len(s.Sent()) != 0 {
		t.Error("something was sent over a connection that was not encrypted")
	}
	cfg.Security = SecurityNone
	if err := sendEmail(t.Context(), cfg, clientTLS(s), "x", "y", "alerts", time.Now()); err == nil {
		t.Error("a password was offered without TLS")
	}
	if len(s.AuthSeen) != 0 {
		t.Errorf("the password reached the server: %v", s.AuthSeen)
	}
	// Without a password, a relay on a plain connection is fine.
	s2 := notifytest.New(t, false)
	s2.Pass, s2.NoTLS = "", true
	cfg2 := emailConfig(s2, SecurityNone)
	cfg2.Username, cfg2.Password = "", ""
	if err := sendEmail(t.Context(), cfg2, nil, "x", "y", "alerts", time.Now()); err != nil || len(s2.Sent()) != 1 {
		t.Errorf("plain relay: %v, %d", err, len(s2.Sent()))
	}
}

func TestEmailChecksTheCertificateAndThePassword(t *testing.T) {
	s := notifytest.New(t, false)
	cfg := emailConfig(s, SecurityStartTLS)
	// A certificate nobody trusts is refused.
	if err := sendEmail(t.Context(), cfg, nil, "x", "y", "alerts", time.Now()); err == nil {
		t.Error("an untrusted certificate was accepted")
	}
	cfg.Password = "wrong"
	if err := sendEmail(t.Context(), cfg, clientTLS(s), "x", "y", "alerts", time.Now()); err == nil {
		t.Error("a wrong password was accepted")
	}
	if len(s.Sent()) != 0 {
		t.Error("a message was sent")
	}
}

func TestEmailHeadersCannotBeInjected(t *testing.T) {
	s := notifytest.New(t, false)
	cfg := emailConfig(s, SecurityStartTLS)
	if err := sendEmail(t.Context(), cfg, clientTLS(s), "hello\r\nBcc: evil@example.test", "body", "alerts", time.Now()); err != nil {
		t.Fatal(err)
	}
	got := s.Sent()[0].Data
	head, _, _ := strings.Cut(got, "\r\n\r\n")
	if strings.Contains(strings.ToLower(head), "\r\nbcc:") {
		t.Errorf("a header was injected:\n%s", head)
	}
	if err := (Channel{Name: "x", Kind: KindEmail, Events: []string{EventAlerts}, Language: LangEN, Email: &EmailConfig{
		Host: "h", Port: 25, Security: SecurityNone, From: "a@b.test", To: []string{"c@d.test\r\nBcc: evil@e.test"}}}).Validate(); err == nil {
		t.Error("a recipient with a line break was accepted")
	}
}

var mimeDecoder = mimeWordDecoder()

func readAll(t *testing.T, m *mail.Message) string {
	t.Helper()
	var sb strings.Builder
	r := quotedPrintableReader(m.Body)
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadString('\n')
		sb.WriteString(line)
		if err != nil {
			break
		}
	}
	return sb.String()
}
