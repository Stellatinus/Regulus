package notify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fakeProvider struct {
	sent     []string
	commands chan IncomingCommand
	health   HealthStatus
}

func (f *fakeProvider) Send(_ context.Context, m Message, lang string) error {
	f.sent = append(f.sent, lang+":"+m.Event+":"+m.Kind)
	return nil
}

func (f *fakeProvider) Receive(ctx context.Context) (<-chan IncomingCommand, error) {
	out := make(chan IncomingCommand, 1)
	go func() {
		defer close(out)
		for {
			select {
			case <-ctx.Done():
				return
			case cmd, ok := <-f.commands:
				if !ok {
					return
				}
				if cmd.SenderID == "" {
					// Verified sender identity is mandatory (SEC-3).
					continue
				}
				out <- cmd
			}
		}
	}()
	return out, nil
}

func (f *fakeProvider) Health(_ context.Context) HealthStatus {
	return f.health
}

func TestFakeProviderSendReceiveHealth(t *testing.T) {
	var p Provider
	var r Receiver

	fp := &fakeProvider{
		commands: make(chan IncomingCommand, 2),
		health:   HealthStatus{OK: true},
	}
	p = fp
	r = fp

	msg := FailoverMessage("failover.triggered", 3, "Active hub changed.", "Il hub attivo è cambiato.")
	if err := p.Send(context.Background(), msg, LangIT); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if len(fp.sent) != 1 || fp.sent[0] != "it:failover:failover.triggered" {
		t.Fatalf("sent = %v", fp.sent)
	}
	if st := p.Health(context.Background()); !st.OK || st.LastError != "" {
		t.Fatalf("Health = %+v, want OK", st)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, err := r.Receive(ctx)
	if err != nil {
		t.Fatalf("Receive: %v", err)
	}
	fp.commands <- IncomingCommand{SenderID: "", Text: "override hub-2 3", ReceivedAt: time.Now()}
	fp.commands <- IncomingCommand{SenderID: "123456789", Text: "status", ReceivedAt: time.Now()}
	cmd := <-ch
	if cmd.SenderID != "123456789" || cmd.Text != "status" {
		t.Fatalf("received command = %+v", cmd)
	}
}

func TestFailoverEventAndTexts(t *testing.T) {
	if !KnownEvent(EventFailover) {
		t.Fatal("KnownEvent(EventFailover) = false, want true")
	}
	c := Channel{
		Name:     "Ops phone",
		Kind:     KindEmail,
		Enabled:  true,
		Events:   []string{EventFailover},
		Language: LangIT,
		Email: &EmailConfig{
			Host:     "mail.example.com",
			Port:     587,
			Security: SecurityStartTLS,
			From:     "regulus@example.com",
			To:       []string{"ops@example.com"},
		},
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if !c.Takes(EventFailover) {
		t.Fatal("Takes(EventFailover) = false, want true")
	}

	msg := FailoverMessage("", 7, "Manual override.", "Forzatura manuale.")
	if msg.Event != EventFailover {
		t.Fatalf("Event = %q, want %q", msg.Event, EventFailover)
	}
	if msg.Texts[LangEN].Subject == "" || msg.Texts[LangEN].Body == "" {
		t.Fatalf("missing English text: %+v", msg.Texts[LangEN])
	}
	if msg.Texts[LangIT].Subject == "" || msg.Texts[LangIT].Body == "" {
		t.Fatalf("missing Italian text: %+v", msg.Texts[LangIT])
	}
}

func TestBuiltInProvidersHealthNeverLeaksSecrets(t *testing.T) {
	secretHost := "secret-internal-host.example"
	secretToken := "super-secret-token-value"
	secretTopic := "regulus-super-secret-topic-12345"

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	// Webhook provider: fails with 500, Health must not contain URL or secret.
	wp := newWebhookProvider(WebhookConfig{
		URL:    srv.URL + "/hooks/" + secretToken,
		Secret: secretToken,
	}, srv.Client(), time.Now)
	if err := wp.Send(context.Background(), FailoverMessage("", 1, "", ""), LangEN); err == nil {
		t.Fatal("expected webhook error")
	}
	wst := wp.Health(context.Background())
	if wst.OK {
		t.Fatal("expected webhook Health.OK = false after error")
	}
	if strings.Contains(wst.LastError, secretToken) || strings.Contains(wst.LastError, srv.URL) {
		t.Fatalf("webhook Health.LastError leaked secret/URL: %q", wst.LastError)
	}

	// Ntfy provider: fails with 500, Health must not contain server, topic, or token.
	np := newNtfyProvider(NtfyConfig{
		Server: srv.URL,
		Topic:  secretTopic,
		Token:  secretToken,
	}, srv.Client())
	if err := np.Send(context.Background(), FailoverMessage("", 1, "", ""), LangEN); err == nil {
		t.Fatal("expected ntfy error")
	}
	nst := np.Health(context.Background())
	if nst.OK {
		t.Fatal("expected ntfy Health.OK = false after error")
	}
	for _, secret := range []string{secretToken, secretTopic, srv.URL} {
		if strings.Contains(nst.LastError, secret) {
			t.Fatalf("ntfy Health.LastError leaked %q: %q", secret, nst.LastError)
		}
	}

	// Email provider: unreachable host, Health must not contain host or password.
	ep := newEmailProvider(EmailConfig{
		Host:     secretHost,
		Port:     1,
		Security: SecurityNone,
		From:     "a@example.com",
		To:       []string{"b@example.com"},
		Password: secretToken,
	}, nil, time.Now)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := ep.Send(ctx, FailoverMessage("", 1, "", ""), LangEN); err == nil {
		t.Fatal("expected email error")
	}
	est := ep.Health(context.Background())
	if est.OK {
		t.Fatal("expected email Health.OK = false after error")
	}
	for _, secret := range []string{secretHost, secretToken} {
		if strings.Contains(est.LastError, secret) {
			t.Fatalf("email Health.LastError leaked %q: %q", secret, est.LastError)
		}
	}
}
