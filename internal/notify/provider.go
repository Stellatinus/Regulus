package notify

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"sync"
	"time"
)

// HealthStatus reports whether an out-of-band provider can work now.
// LastError is sanitized and never contains a host, URL, topic, token, or secret (SEC-6).
type HealthStatus struct {
	OK        bool
	LastError string
}

// Provider sends messages (and reports its health) for a notification channel
// or out-of-band transport (#1149).
type Provider interface {
	Send(ctx context.Context, m Message, lang string) error
	Health(ctx context.Context) HealthStatus
}

// IncomingCommand is a command received from an out-of-band provider together
// with the sender identity verified by the provider (never the raw text alone, SEC-3).
type IncomingCommand struct {
	SenderID   string
	Text       string
	ReceivedAt time.Time
}

// Receiver is optionally implemented by providers that can receive incoming
// commands from an out-of-band channel (for example Telegram long polling, #112).
type Receiver interface {
	Receive(ctx context.Context) (<-chan IncomingCommand, error)
}

// providerHealth tracks the last sanitized error for a built-in transport.
type providerHealth struct {
	mu      sync.RWMutex
	checked bool
	lastErr string
}

func (h *providerHealth) record(err error, sanitize func(error) string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.checked = true
	if err == nil {
		h.lastErr = ""
		return
	}
	h.lastErr = sanitize(err)
}

func (h *providerHealth) status(configured bool) HealthStatus {
	if !configured {
		return HealthStatus{OK: false, LastError: "provider is not configured"}
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.lastErr != "" {
		return HealthStatus{OK: false, LastError: h.lastErr}
	}
	return HealthStatus{OK: true}
}

func messageTextForLang(m Message, lang string) Text {
	if t, ok := m.Texts[lang]; ok {
		return t
	}
	return m.Texts[LangEN]
}

// emailProvider implements Provider for SMTP email channels.
type emailProvider struct {
	cfg EmailConfig
	tls *tls.Config
	now func() time.Time
	h   providerHealth
}

func newEmailProvider(cfg EmailConfig, tlsCfg *tls.Config, now func() time.Time) *emailProvider {
	if now == nil {
		now = time.Now
	}
	return &emailProvider{cfg: cfg, tls: tlsCfg, now: now}
}

func (p *emailProvider) Send(ctx context.Context, m Message, lang string) error {
	t := messageTextForLang(m, lang)
	err := sendEmail(ctx, p.cfg, p.tls, t.Subject, t.Body, m.Event, p.now())
	p.h.record(err, sanitizeEmailErr)
	return err
}

func (p *emailProvider) Health(_ context.Context) HealthStatus {
	return p.h.status(p.cfg.Host != "" && p.cfg.From != "" && len(p.cfg.To) > 0)
}

func sanitizeEmailErr(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "mail server timed out"
	}
	if errors.Is(err, context.Canceled) {
		return "delivery canceled"
	}
	return "mail delivery failed"
}

// webhookProvider implements Provider for signed webhook channels.
type webhookProvider struct {
	cfg    WebhookConfig
	client *http.Client
	now    func() time.Time
	h      providerHealth
}

func newWebhookProvider(cfg WebhookConfig, client *http.Client, now func() time.Time) *webhookProvider {
	if now == nil {
		now = time.Now
	}
	return &webhookProvider{cfg: cfg, client: httpClient(client), now: now}
}

func (p *webhookProvider) Send(ctx context.Context, m Message, _ string) error {
	return p.sendDelivery(ctx, m, newID())
}

func (p *webhookProvider) sendDelivery(ctx context.Context, m Message, deliveryID string) error {
	err := sendWebhookMessage(ctx, p.client, p.cfg, m, deliveryID, p.now())
	p.h.record(err, sanitizeWebhookErr)
	return err
}

func (p *webhookProvider) Health(_ context.Context) HealthStatus {
	return p.h.status(p.cfg.URL != "")
}

func sanitizeWebhookErr(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "webhook timed out"
	}
	return "webhook delivery failed"
}

// ntfyProvider implements Provider for ntfy channels.
type ntfyProvider struct {
	cfg    NtfyConfig
	client *http.Client
	h      providerHealth
}

func newNtfyProvider(cfg NtfyConfig, client *http.Client) *ntfyProvider {
	return &ntfyProvider{cfg: cfg, client: httpClient(client)}
}

func (p *ntfyProvider) Send(ctx context.Context, m Message, lang string) error {
	err := postNtfy(ctx, p.client, p.cfg, lang, m)
	p.h.record(err, sanitizeNtfyErr)
	return err
}

func (p *ntfyProvider) Health(_ context.Context) HealthStatus {
	return p.h.status(p.cfg.Server != "" && p.cfg.Topic != "")
}

func sanitizeNtfyErr(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "ntfy timed out"
	}
	return "ntfy delivery failed"
}

// Provider returns a Provider for the channel, or nil if the channel's kind
// is not supported or its configuration is missing.
func (c Channel) Provider(client *http.Client, tlsCfg *tls.Config, now func() time.Time) Provider {
	switch c.Kind {
	case KindEmail:
		if c.Email == nil {
			return nil
		}
		return newEmailProvider(*c.Email, tlsCfg, now)
	case KindWebhook:
		if c.Webhook == nil {
			return nil
		}
		return newWebhookProvider(*c.Webhook, client, now)
	case KindNtfy:
		if c.Ntfy == nil {
			return nil
		}
		return newNtfyProvider(*c.Ntfy, client)
	case KindTelegram:
		if c.Telegram == nil {
			return nil
		}
		return newTelegramProvider(*c.Telegram, client, now)
	default:
		return nil
	}
}
