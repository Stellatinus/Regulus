package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// smtpTimeout bounds one whole delivery: the connection, the exchange and the
// message.
const smtpTimeout = 30 * time.Second

// sendEmail delivers one message to a mail server. A connection without TLS
// (SecurityNone) never carries a password, and with starttls the server must
// accept the switch: a server that does not offer it is an error, not a
// silent fall back to plain text.
func sendEmail(ctx context.Context, c EmailConfig, tlsConfig *tls.Config, subject, body, event string, now time.Time) error {
	from, err := parseAddress(c.From)
	if err != nil {
		return err
	}
	var to []string
	for _, t := range c.To {
		a, err := parseAddress(t)
		if err != nil {
			return err
		}
		to = append(to, a.Address)
	}
	ctx, cancel := context.WithTimeout(ctx, smtpTimeout)
	defer cancel()
	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	cfg := tlsConfig.Clone()
	if cfg == nil {
		cfg = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	cfg.ServerName = c.Host

	var conn net.Conn
	dialer := &net.Dialer{}
	if c.Security == SecurityTLS {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: cfg}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	cl, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return err
	}
	defer func() { _ = cl.Close() }()
	if c.Security == SecurityStartTLS {
		if ok, _ := cl.Extension("STARTTLS"); !ok {
			return errors.New("the mail server does not offer STARTTLS")
		}
		if err := cl.StartTLS(cfg); err != nil {
			return err
		}
	}
	if c.Password != "" {
		if c.Security == SecurityNone {
			return errors.New("a password is not sent without TLS")
		}
		if err := cl.Auth(smtp.PlainAuth("", c.Username, c.Password, c.Host)); err != nil {
			return err
		}
	}
	if err := cl.Mail(from.Address); err != nil {
		return err
	}
	for _, t := range to {
		if err := cl.Rcpt(t); err != nil {
			return err
		}
	}
	w, err := cl.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(buildMessage(from.String(), c.To, subject, body, event, c.Host, now)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return cl.Quit()
}

// header makes a value safe for a header line: no line break can end it early.
func header(v string) string {
	return strings.NewReplacer("\r", " ", "\n", " ", "\x00", "").Replace(v)
}

// buildMessage writes the message: plain text in UTF-8, the body quoted-printable
// and the subject encoded, so a name with an accent or a long line is carried as
// it is. Every value that goes into a header has its line breaks removed.
func buildMessage(from string, to []string, subject, body, event, host string, now time.Time) []byte {
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	var b bytes.Buffer
	line := func(k, v string) { b.WriteString(k + ": " + header(v) + "\r\n") }
	line("From", from)
	line("To", strings.Join(to, ", "))
	line("Subject", mime.QEncoding.Encode("utf-8", header(subject)))
	line("Date", now.UTC().Format(time.RFC1123Z))
	line("Message-ID", fmt.Sprintf("<%s@%s>", hex.EncodeToString(id), header(host)))
	line("MIME-Version", "1.0")
	line("Content-Type", `text/plain; charset="utf-8"`)
	line("Content-Transfer-Encoding", "quoted-printable")
	line("X-Regulus-Event", event)
	line("Auto-Submitted", "auto-generated")
	b.WriteString("\r\n")
	qp := quotedprintable.NewWriter(&b)
	_, _ = qp.Write([]byte(strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", "\r\n")))
	_ = qp.Close()
	b.WriteString("\r\n")
	return b.Bytes()
}
