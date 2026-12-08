package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"
)

// The levels of a message, which an ntfy channel turns into a priority. A
// message with no level is informational.
const (
	LevelInfo     = "info"
	LevelWarning  = "warning"
	LevelCritical = "critical"
)

// Limits of ntfy's publish API: the server cuts a message at 4096 bytes and a
// title at 250. They are kept here so that a long text is shortened by us, on a
// character boundary, and never refused.
const (
	ntfyMaxMessage = 4000
	ntfyMaxTitle   = 250
)

// Bounds of the topic, which is a secret (see NtfyConfig).
const (
	MinNtfyTopic = 16
	MaxNtfyTopic = 64
)

// NtfyConfig is where a push message goes: an ntfy server, a topic and,
// optionally, an access token.
//
// The topic is a **secret**: on a server with no access control anybody who
// knows the topic reads the messages, so it must not be a word anybody can
// guess. It is stored encrypted, never returned, and made by the hub (long and
// random) when the channel is created without one. The token is a secret too.
// The topic is sent in the body of the request, never in the URL, so it does not
// end up in the access log of a reverse proxy.
type NtfyConfig struct {
	// Server is the address of the ntfy server, https, with no user name or
	// password in it (an access token is the credential).
	Server string `json:"server"`
	// Minimal sends a message that says only that something needs attention, with
	// no server name, no number and no detail: for a server the administrator
	// does not run, since whoever runs it reads every message.
	Minimal bool `json:"minimal,omitempty"`
	// AllowHTTP lets Server be a plain http address. It is the administrator's
	// explicit acceptance of a risk, never a default: the topic and the access
	// token then cross the network in clear text. The dashboard asks for it with a
	// second step (the word "http" typed again), and the API refuses an http
	// address without it.
	AllowHTTP bool `json:"allow_http,omitempty"`
	// Topic and Token are secrets: stored encrypted and never returned.
	Topic string `json:"-"`
	Token string `json:"-"`
}

// NewNtfyTopic makes a topic: 120 random bits in base32, lower case. ntfy accepts
// letters, digits, underscore and hyphen, up to 64 characters.
func NewNtfyTopic() (string, error) {
	b := make([]byte, 15)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "regulus-" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)), nil
}

func (c Channel) validateNtfy() error {
	n := c.Ntfy
	if n == nil {
		return invalid("an ntfy channel needs its server")
	}
	if err := ValidateNtfyServerFor(n.Server, n.AllowHTTP); err != nil {
		return err
	}
	if n.Topic == "" && !c.TopicSet {
		return invalid("the ntfy channel needs a topic")
	}
	if n.Topic != "" {
		if len(n.Topic) < MinNtfyTopic || len(n.Topic) > MaxNtfyTopic {
			return invalid("the topic must have %d to %d characters: it is a secret, not a name", MinNtfyTopic, MaxNtfyTopic)
		}
		for _, r := range n.Topic {
			isLetter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
			if !isLetter && (r < '0' || r > '9') && r != '_' && r != '-' {
				return invalid("the topic may only have letters, digits, hyphens and underscores")
			}
		}
	}
	if strings.ContainsAny(n.Token, "\r\n \x00") {
		return invalid("the access token is not a token")
	}
	return nil
}

// ValidateNtfyServer accepts an https address with a host and no credentials, no
// query and no fragment in it.
func ValidateNtfyServer(raw string) error { return ValidateNtfyServerFor(raw, false) }

// ValidateNtfyServerFor is ValidateNtfyServer that also accepts an http address
// when allowHTTP is true (see NtfyConfig.AllowHTTP).
func ValidateNtfyServerFor(raw string, allowHTTP bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || strings.ContainsAny(raw, "\r\n \x00") {
		return invalid("the ntfy server is not an address")
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && allowHTTP:
	case u.Scheme == "http":
		return invalid("the ntfy server must be https unless http is explicitly accepted")
	default:
		return invalid("the ntfy server must be https")
	}
	if u.User != nil {
		return invalid("the ntfy server must not carry a user name or password: use an access token")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return invalid("the ntfy server must be an address with no query or fragment")
	}
	return nil
}

// ntfyMessage is the JSON ntfy takes at the root of the server.
type ntfyMessage struct {
	Topic    string   `json:"topic"`
	Title    string   `json:"title"`
	Message  string   `json:"message"`
	Priority int      `json:"priority"`
	Tags     []string `json:"tags,omitempty"`
}

// ntfyBody builds what is published for a message in the channel's language.
func ntfyBody(c NtfyConfig, lang string, m Message) ntfyMessage {
	text, ok := m.Texts[lang]
	if !ok {
		text = m.Texts[LangEN]
	}
	out := ntfyMessage{Topic: c.Topic, Title: text.Subject, Message: text.Body, Priority: 3}
	resolved := strings.HasSuffix(m.Kind, ".resolved")
	switch {
	case resolved:
		out.Tags = []string{"white_check_mark"}
	case m.Level == LevelCritical:
		out.Priority, out.Tags = 5, []string{"rotating_light"}
	case m.Level == LevelWarning:
		out.Priority, out.Tags = 4, []string{"warning"}
	}
	if c.Minimal && m.Kind != "test" {
		out.Title = "Regulus"
		out.Message = map[string]string{LangEN: "Something needs your attention.", LangIT: "Qualcosa richiede la tua attenzione."}[lang]
		if out.Message == "" {
			out.Message = "Something needs your attention."
		}
	}
	out.Title, out.Message = cut(out.Title, ntfyMaxTitle), cut(out.Message, ntfyMaxMessage)
	return out
}

// cut shortens s to at most n bytes without splitting a character.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// postNtfy publishes one message. Any answer but 2xx is an error; the error
// never names the server or the topic, which are secrets of the channel.
func postNtfy(ctx context.Context, client *http.Client, c NtfyConfig, lang string, m Message) error {
	body, err := json.Marshal(ntfyBody(c, lang, m))
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Server, bytes.NewReader(body))
	if err != nil {
		return errors.New("the ntfy server address is not usable")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Regulus-notify")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("the ntfy server could not be reached: " + shortErr(err))
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.CopyN(io.Discard, resp.Body, 4096)
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode <= 299:
		return nil
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("the ntfy server refused the access token (%d)", resp.StatusCode)
	}
	return fmt.Errorf("the ntfy server answered %d", resp.StatusCode)
}
