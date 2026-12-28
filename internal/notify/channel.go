package notify

import (
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"strings"
)

// Built-in kinds of channel. Additional kinds are provided by notify.channel@1 plugins (#718).
const (
	KindEmail    = "email"
	KindWebhook  = "webhook"
	KindTelegram = "telegram"
)

// Kinds of event a channel may take.
const (
	EventAlerts = "alerts"
	// EventAutomations is the message of the `notify` action of an automation
	// (#1171, docs/alerts.md "Where messages go"). A channel takes it only when
	// an administrator turns it on: no channel made before it existed has it
	// (SEC-1, UPD-4).
	EventAutomations = "automations"
	// EventFailover is an out-of-band redundancy or failover message (#112, #1149).
	EventFailover = "failover"
	// EventRelay is a notification relayed by the hub on behalf of an app or node (#729).
	EventRelay = "relay"
)

// KnownEvent reports whether e is a kind of event a channel may take.
func KnownEvent(e string) bool {
	return e == EventAlerts || e == EventAutomations || e == EventFailover || e == EventRelay
}

// Security of the connection to the mail server.
const (
	// SecurityStartTLS starts in plain text and requires the server to switch
	// to TLS (port 587). The connection is refused if it does not.
	SecurityStartTLS = "starttls"
	// SecurityTLS is TLS from the first byte (port 465).
	SecurityTLS = "tls"
	// SecurityNone is plain text, for a relay on the same machine or network.
	// A password is never sent over it.
	SecurityNone = "none"
)

// Languages of a message.
const (
	LangEN = "en"
	LangIT = "it"
)

// MaxRecipients bounds the list of an email channel.
const MaxRecipients = 20

// EmailConfig is an SMTP server, a sender and the recipients.
type EmailConfig struct {
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Security string   `json:"security"`
	Username string   `json:"username,omitempty"`
	From     string   `json:"from"`
	To       []string `json:"to"`
	// Password is a secret: it is stored encrypted and never returned.
	Password string `json:"-"`
}

// WebhookConfig is where a signed JSON message goes. Both fields are secrets
// (the URL often carries a token): stored encrypted, never returned.
type WebhookConfig struct {
	URL    string
	Secret string
}

// TelegramConfig configures a Telegram bot channel (#1150). BotToken is a
// secret: stored sealed under secret.key, never returned.
type TelegramConfig struct {
	BaseURL  string `json:"base_url,omitempty"`
	ChatID   string `json:"chat_id,omitempty"`
	BotToken string `json:"-"`
}

// Channel is where a message goes.
type Channel struct {
	ID      int64
	Name    string
	Kind    string
	Enabled bool
	// Events are the kinds of event the channel takes (EventAlerts, EventAutomations).
	Events   []string
	Language string
	Email    *EmailConfig
	Webhook  *WebhookConfig
	Telegram *TelegramConfig

	// PluginSettings and PluginSecrets hold configuration for a channel
	// provided by a notify.channel@1 plugin (#718, #1232).
	PluginSettings map[string]any
	PluginSecrets  map[string]string
	SecretKeys     []string
	RequiresPlugin string

	// PasswordSet, URLSet, SecretSet and TokenSet say what is stored, for a
	// listing that never shows the secrets themselves.
	PasswordSet, URLSet, SecretSet, TokenSet bool
	// Verified and VerifiedAt record whether a test notification has succeeded
	// for the current configuration (#1346).
	Verified   bool
	VerifiedAt string
}

// Takes reports whether the channel is on and takes the kind of event.
func (c Channel) Takes(event string) bool {
	if !c.Enabled {
		return false
	}
	for _, e := range c.Events {
		if e == event {
			return true
		}
	}
	return false
}

// ErrInvalid is wrapped by the errors of Validate.
var ErrInvalid = errors.New("invalid channel")

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// Validate checks a channel that is about to be stored. It does not connect to
// anything.
func (c Channel) Validate() error {
	if n := strings.TrimSpace(c.Name); n == "" || len(n) > 64 || strings.ContainsAny(n, "\r\n\x00") {
		return invalid("the name must have 1 to 64 characters")
	}
	if len(c.Events) == 0 {
		return invalid("a channel takes at least one kind of event")
	}
	for _, e := range c.Events {
		if !KnownEvent(e) {
			return invalid("unknown kind of event %q", e)
		}
	}
	if c.Language != LangEN && c.Language != LangIT {
		return invalid("the language must be en or it")
	}
	switch c.Kind {
	case KindEmail:
		return c.validateEmail()
	case KindWebhook:
		return c.validateWebhook()
	case KindTelegram:
		return c.validateTelegram()
	default:
		if c.Kind != "" && len(c.Kind) <= 40 && (c.PluginSettings != nil || c.PluginSecrets != nil || c.RequiresPlugin != "") {
			return nil
		}
	}
	return invalid("the kind must be email, webhook, telegram, or a plugin-provided kind")
}

func (c Channel) validateEmail() error {
	e := c.Email
	if e == nil {
		return invalid("an email channel needs its server")
	}
	if e.Host == "" || strings.ContainsAny(e.Host, " \r\n/\\@") {
		return invalid("the mail server is not a host name")
	}
	if e.Port < 1 || e.Port > 65535 {
		return invalid("the port must be from 1 to 65535")
	}
	switch e.Security {
	case SecurityStartTLS, SecurityTLS, SecurityNone:
	default:
		return invalid("the security must be starttls, tls or none")
	}
	if (e.Password != "" || c.PasswordSet) && e.Security == SecurityNone {
		return invalid("a password is not sent over a connection without TLS: use starttls or tls")
	}
	if e.Password != "" && e.Username == "" {
		return invalid("a password needs a user name")
	}
	if strings.ContainsAny(e.Username, "\r\n\x00") {
		return invalid("the user name has a control character")
	}
	if _, err := parseAddress(e.From); err != nil {
		return invalid("the sender is not an address")
	}
	if len(e.To) == 0 || len(e.To) > MaxRecipients {
		return invalid("an email channel has 1 to %d recipients", MaxRecipients)
	}
	for _, to := range e.To {
		if _, err := parseAddress(to); err != nil {
			return invalid("%q is not an address", to)
		}
	}
	return nil
}

func (c Channel) validateWebhook() error {
	w := c.Webhook
	if w == nil {
		return invalid("a webhook channel needs its URL")
	}
	if w.URL == "" && !c.URLSet {
		return invalid("the webhook needs a URL")
	}
	if w.URL != "" {
		if err := ValidateWebhookURL(w.URL); err != nil {
			return err
		}
	}
	if w.Secret != "" && len(w.Secret) < MinWebhookSecret {
		return invalid("the signing secret must have at least %d characters", MinWebhookSecret)
	}
	return nil
}

// MinWebhookSecret is the shortest signing secret accepted. The hub makes one
// of 64 characters when a channel is made without.
const MinWebhookSecret = 16

// ValidateWebhookURL accepts an https URL with a host and no credentials in it.
func ValidateWebhookURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || strings.ContainsAny(raw, "\r\n \x00") {
		return invalid("the webhook URL is not a URL")
	}
	if u.Scheme != "https" {
		return invalid("the webhook URL must be https")
	}
	if u.User != nil {
		return invalid("the webhook URL must not carry a user name or password: use the signing secret")
	}
	return nil
}

// parseAddress accepts a bare address ("a@b.example") or one with a name
// ("Name <a@b.example>"), and nothing with a line break.
func parseAddress(s string) (*mail.Address, error) {
	if strings.ContainsAny(s, "\r\n\x00") {
		return nil, errors.New("control character")
	}
	return mail.ParseAddress(s)
}

func (c Channel) validateTelegram() error {
	t := c.Telegram
	if t == nil {
		return invalid("a telegram channel needs its bot token")
	}
	if t.BotToken == "" && !c.TokenSet {
		return invalid("the telegram bot token must not be empty")
	}
	if strings.ContainsAny(t.BotToken, " \r\n\x00") {
		return invalid("the telegram bot token contains invalid characters")
	}
	if t.BaseURL != "" {
		u, err := url.Parse(t.BaseURL)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return invalid("the telegram base URL is not a valid URL")
		}
	}
	if strings.ContainsAny(t.ChatID, "\r\n\x00") {
		return invalid("the telegram chat id contains invalid characters")
	}
	return nil
}
