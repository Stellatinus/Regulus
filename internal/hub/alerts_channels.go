package hub

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/notify"
	pluginv1 "github.com/Stellatinus/Regulus/sdk/gen/regulus/plugin/v1"
)

// The API of the delivery channels of the alerts (#650, docs/alerts.md): list,
// make, change and delete a channel, and send a test message. A channel decides
// where information about the servers goes, so every change needs
// `alerts.manage` and a recent proof of the password (step-up), and so does the
// test (an outbound connection a stolen session would like to have). A password,
// a webhook URL and a signing secret are never returned: the list says only
// that they are set; a webhook made without a secret returns the generated one
// once, in the answer that makes it.

// AlertChannels is what the API needs from the channel store; *notify.Store is it.
type AlertChannels interface {
	List(ctx context.Context) ([]notify.Channel, error)
	Get(ctx context.Context, id int64) (notify.Channel, error)
	Create(ctx context.Context, c notify.Channel, by string) (notify.Channel, error)
	Update(ctx context.Context, c notify.Channel, by string) error
	Delete(ctx context.Context, id int64) error
}

// ChannelVerifier records a successful test-notification delivery (#1346).
type ChannelVerifier interface {
	MarkVerified(ctx context.Context, id int64) (time.Time, error)
}

// ChannelTester sends one test message through a channel; *notify.Dispatcher is it.
type ChannelTester interface {
	SendTest(ctx context.Context, c notify.Channel) error
}

const (
	codeChannelNotFound    = "alert_channel_not_found"
	codeChannelInvalid     = "alert_channel_invalid"
	codeChannelNameTaken   = "alert_channel_name_taken"
	codeChannelTestFailed  = "alert_channel_test_failed"
	codeChannelsUnavail    = "alert_channels_unavailable"
	codeChannelTestLimited = "alert_channel_test_limited"
)

// testEvery is the least time between two test messages, for the hub as a
// whole: one is a connection to a host the administrator named.
const testEvery = 10 * time.Second

type channelHandlers struct {
	channels AlertChannels
	tester   ChannelTester
	auth     *auth.Service
	log      *slog.Logger

	mu       sync.Mutex
	lastTest time.Time
	now      func() time.Time
}

type emailJSON struct {
	Host        string   `json:"host"`
	Port        int      `json:"port"`
	Security    string   `json:"security"`
	Username    string   `json:"username,omitempty"`
	From        string   `json:"from"`
	To          []string `json:"to"`
	PasswordSet bool     `json:"password_set"`
}

type webhookJSON struct {
	URLSet    bool `json:"url_set"`
	SecretSet bool `json:"secret_set"`
}

// channelJSON is a channel as the API shows it: no secret in it.
type channelJSON struct {
	ID             int64          `json:"id"`
	Name           string         `json:"name"`
	Kind           string         `json:"kind"`
	Enabled        bool           `json:"enabled"`
	Events         []string       `json:"events"`
	Language       string         `json:"language"`
	Email          *emailJSON     `json:"email,omitempty"`
	Webhook        *webhookJSON   `json:"webhook,omitempty"`
	Settings       map[string]any `json:"settings,omitempty"`
	SecretKeys     []string       `json:"secret_keys,omitempty"`
	RequiresPlugin string         `json:"requires_plugin,omitempty"`
	// GeneratedSecret is the signing secret the hub made for a webhook created
	// without one. It is in the answer that creates the channel and never again.
	GeneratedSecret string `json:"generated_secret,omitempty"`
	Verified        bool   `json:"verified"`
	VerifiedAt      string `json:"verified_at,omitempty"`
}

func toChannelJSON(c notify.Channel) channelJSON {
	out := channelJSON{
		ID:             c.ID,
		Name:           c.Name,
		Kind:           c.Kind,
		Enabled:        c.Enabled,
		Events:         c.Events,
		Language:       c.Language,
		Settings:       c.PluginSettings,
		SecretKeys:     c.SecretKeys,
		RequiresPlugin: c.RequiresPlugin,
		Verified:       c.Verified,
		VerifiedAt:     c.VerifiedAt,
	}
	if out.Events == nil {
		out.Events = []string{}
	}
	if e := c.Email; e != nil {
		to := e.To
		if to == nil {
			to = []string{}
		}
		out.Email = &emailJSON{Host: e.Host, Port: e.Port, Security: e.Security, Username: e.Username, From: e.From, To: to, PasswordSet: c.PasswordSet}
	}
	if c.Webhook != nil {
		out.Webhook = &webhookJSON{URLSet: c.URLSet, SecretSet: c.SecretSet}
	}
	return out
}

// emailIn and webhookIn are what a request may carry; the secrets are here.
type emailIn struct {
	Host     *string   `json:"host"`
	Port     *int      `json:"port"`
	Security *string   `json:"security"`
	Username *string   `json:"username"`
	From     *string   `json:"from"`
	To       *[]string `json:"to"`
	Password *string   `json:"password"`
}

type webhookIn struct {
	URL    *string `json:"url"`
	Secret *string `json:"secret"`
}

type channelIn struct {
	Name     *string           `json:"name"`
	Kind     *string           `json:"kind"`
	Enabled  *bool             `json:"enabled"`
	Events   *[]string         `json:"events"`
	Language *string           `json:"language"`
	Email    *emailIn          `json:"email"`
	Webhook  *webhookIn        `json:"webhook"`
	Settings map[string]any    `json:"settings"`
	Secrets  map[string]string `json:"secrets"`
}

func (h *channelHandlers) available(w http.ResponseWriter) bool {
	if h.channels == nil {
		writeJSONErrorCode(w, http.StatusNotFound, "alert channels are not available", codeChannelsUnavail)
		return false
	}
	return true
}

func (h *channelHandlers) record(r *http.Request, action string, c notify.Channel, fields []string) {
	if h.auth == nil {
		return
	}
	user, _ := auth.UserFrom(r.Context())
	code := map[string]string{
		"created": auth.CodeAlertChannelCreated, "changed": auth.CodeAlertChannelChanged, "deleted": auth.CodeAlertChannelDeleted,
		"test_sent": auth.CodeAlertChannelTestSent, "test_failed": auth.CodeAlertChannelTestFailed,
	}[action]
	detail := action + " " + c.Name + " (" + c.Kind + ")"
	args := []string{"channel", c.Name, "kind", c.Kind}
	if len(fields) > 0 {
		list := strings.Join(fields, ", ")
		detail += ": " + list
		args = append(args, "fields", list)
	}
	h.auth.RecordCode(r.Context(), user.Username, auth.EventAlertChannelChanged, c.Name, detail, code, args...)
}

// apply puts the fields a request carries on c and returns their names. A
// secret that is not sent is not touched (the store keeps the stored one).
func (in channelIn) apply(c *notify.Channel) []string {
	var fields []string
	if in.Name != nil {
		c.Name = *in.Name
		fields = append(fields, "name")
	}
	if in.Enabled != nil {
		c.Enabled = *in.Enabled
		fields = append(fields, "enabled")
	}
	if in.Events != nil {
		c.Events = *in.Events
		fields = append(fields, "events")
	}
	if in.Language != nil {
		c.Language = *in.Language
		fields = append(fields, "language")
	}
	if e := in.Email; e != nil {
		if c.Email == nil {
			c.Email = &notify.EmailConfig{}
		}
		if e.Host != nil {
			c.Email.Host = *e.Host
			fields = append(fields, "host")
		}
		if e.Port != nil {
			c.Email.Port = *e.Port
			fields = append(fields, "port")
		}
		if e.Security != nil {
			c.Email.Security = *e.Security
			fields = append(fields, "security")
		}
		if e.Username != nil {
			c.Email.Username = *e.Username
			fields = append(fields, "username")
		}
		if e.From != nil {
			c.Email.From = *e.From
			fields = append(fields, "from")
		}
		if e.To != nil {
			c.Email.To = *e.To
			fields = append(fields, "to")
		}
		if e.Password != nil {
			c.Email.Password = *e.Password
			fields = append(fields, "password")
		}
	}
	if wh := in.Webhook; wh != nil {
		if c.Webhook == nil {
			c.Webhook = &notify.WebhookConfig{}
		}
		if wh.URL != nil {
			c.Webhook.URL = *wh.URL
			fields = append(fields, "url")
		}
		if wh.Secret != nil {
			c.Webhook.Secret = *wh.Secret
			fields = append(fields, "secret")
		}
	}
	if in.Settings != nil {
		if c.PluginSettings == nil {
			c.PluginSettings = map[string]any{}
		}
		for k, v := range in.Settings {
			c.PluginSettings[k] = v
			fields = append(fields, k)
		}
	}
	if in.Secrets != nil {
		if c.PluginSecrets == nil {
			c.PluginSecrets = map[string]string{}
		}
		for k, v := range in.Secrets {
			c.PluginSecrets[k] = v
			fields = append(fields, k)
		}
	}
	return fields
}

// failChannel answers the error of the store.
func (h *channelHandlers) failChannel(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, notify.ErrNotFound):
		writeJSONErrorCode(w, http.StatusNotFound, "channel not found", codeChannelNotFound)
	case errors.Is(err, notify.ErrNameTaken):
		writeJSONErrorCode(w, http.StatusConflict, "another channel has that name", codeChannelNameTaken)
	case errors.Is(err, notify.ErrInvalid):
		// The validation messages are about what the person sent and name no secret.
		writeJSONBody(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "code": codeChannelInvalid, "args": map[string]any{"detail": err.Error()}})
	default:
		writeInternal(w)
	}
}

// list is GET /api/alerts/channels.
func (h *channelHandlers) list(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	list, err := h.channels.List(r.Context())
	if err != nil {
		writeInternal(w)
		return
	}
	out := make([]channelJSON, 0, len(list))
	for _, c := range list {
		out = append(out, toChannelJSON(c))
	}
	writeJSONBody(w, http.StatusOK, out)
}

// create is POST /api/alerts/channels. A channel is on and takes alerts unless
// the request says otherwise.
func (h *channelHandlers) create(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	var in channelIn
	if !decodeBody(w, r, &in) {
		return
	}
	c := notify.Channel{Enabled: true, Events: []string{notify.EventAlerts}, Language: notify.LangEN}
	if in.Kind != nil {
		c.Kind = *in.Kind
	}
	// A webhook without secrets in the request still needs its (empty) config.
	switch c.Kind {
	case notify.KindEmail:
		c.Email = &notify.EmailConfig{}
	case notify.KindWebhook:
		c.Webhook = &notify.WebhookConfig{}
	case notify.KindTelegram:
		c.Telegram = &notify.TelegramConfig{}
	default:
		if c.Kind != "" {
			c.PluginSettings = map[string]any{}
		}
	}
	fields := in.apply(&c)
	created, err := h.channels.Create(r.Context(), c, h.actor(r))
	if err != nil {
		h.failChannel(w, err)
		return
	}
	h.record(r, "created", created, fields)
	out := toChannelJSON(created)
	if created.Kind == notify.KindWebhook && created.Webhook != nil && (in.Webhook == nil || in.Webhook.Secret == nil || *in.Webhook.Secret == "") {
		out.GeneratedSecret = created.Webhook.Secret
	}
	// The store set the "set" flags of the stored copy; read it back so they are true.
	if got, err := h.channels.Get(r.Context(), created.ID); err == nil {
		g := toChannelJSON(got)
		g.GeneratedSecret = out.GeneratedSecret
		out = g
	}
	writeJSONBody(w, http.StatusCreated, out)
}

func (h *channelHandlers) actor(r *http.Request) string {
	user, _ := auth.UserFrom(r.Context())
	return user.Username
}

func channelID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

// change is PATCH /api/alerts/channels/{id}: the fields sent change; a secret
// that is not sent stays.
func (h *channelHandlers) change(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	id, ok := channelID(r)
	if !ok {
		writeJSONErrorCode(w, http.StatusNotFound, "channel not found", codeChannelNotFound)
		return
	}
	var in channelIn
	if !decodeBody(w, r, &in) {
		return
	}
	if in.Kind != nil {
		writeJSONBody(w, http.StatusBadRequest, map[string]any{"error": "the kind of a channel cannot change", "code": codeChannelInvalid, "args": map[string]any{"detail": "the kind of a channel cannot change"}})
		return
	}
	c, err := h.channels.Get(r.Context(), id)
	if err != nil {
		h.failChannel(w, err)
		return
	}
	// What is stored is not sent back to the store: empty means "keep".
	if c.Email != nil {
		e := *c.Email
		e.Password = ""
		c.Email = &e
	}
	if c.Webhook != nil {
		c.Webhook = &notify.WebhookConfig{}
	}
	c.PluginSecrets = nil
	fields := in.apply(&c)
	if err := h.channels.Update(r.Context(), c, h.actor(r)); err != nil {
		h.failChannel(w, err)
		return
	}
	h.record(r, "changed", c, fields)
	got, err := h.channels.Get(r.Context(), id)
	if err != nil {
		writeInternal(w)
		return
	}
	writeJSONBody(w, http.StatusOK, toChannelJSON(got))
}

// remove is DELETE /api/alerts/channels/{id}.
func (h *channelHandlers) remove(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	id, ok := channelID(r)
	if !ok {
		writeJSONErrorCode(w, http.StatusNotFound, "channel not found", codeChannelNotFound)
		return
	}
	c, err := h.channels.Get(r.Context(), id)
	if err != nil {
		h.failChannel(w, err)
		return
	}
	if err := h.channels.Delete(r.Context(), id); err != nil {
		h.failChannel(w, err)
		return
	}
	h.record(r, "deleted", c, nil)
	w.WriteHeader(http.StatusNoContent)
}

// test is POST /api/alerts/channels/{id}/test: one message, now, through the
// channel (even if it is off), and what happened. The reason of a failure is not
// in the answer or in the log: a mail server's or a receiver's own words can
// carry a host, a path or the secret URL.
func (h *channelHandlers) test(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	if h.tester == nil {
		writeJSONErrorCode(w, http.StatusNotFound, "alert channels are not available", codeChannelsUnavail)
		return
	}
	id, ok := channelID(r)
	if !ok {
		writeJSONErrorCode(w, http.StatusNotFound, "channel not found", codeChannelNotFound)
		return
	}
	c, err := h.channels.Get(r.Context(), id)
	if err != nil {
		h.failChannel(w, err)
		return
	}
	h.mu.Lock()
	now := time.Now()
	if h.now != nil {
		now = h.now()
	}
	wait := testEvery - now.Sub(h.lastTest)
	if wait > 0 {
		h.mu.Unlock()
		w.Header().Set("Retry-After", strconv.Itoa(int(wait/time.Second)+1))
		writeJSONErrorCode(w, http.StatusTooManyRequests, "wait a few seconds before the next test", codeChannelTestLimited)
		return
	}
	h.lastTest = now
	h.mu.Unlock()

	err = h.tester.SendTest(r.Context(), c)
	if err != nil && h.log != nil {
		h.log.Warn("a test message could not be delivered", "channel", c.Name, "kind", c.Kind)
	}
	if err == nil {
		h.record(r, "test_sent", c, nil)
	} else {
		h.record(r, "test_failed", c, nil)
	}
	if err != nil {
		writeJSONBody(w, http.StatusBadGateway, map[string]any{"error": "the test message could not be delivered", "code": codeChannelTestFailed, "args": map[string]any{"kind": c.Kind}})
		return
	}
	resp := map[string]any{"sent": true, "verified": true}
	if v, ok := h.channels.(ChannelVerifier); ok {
		if ts, verr := v.MarkVerified(r.Context(), c.ID); verr == nil {
			resp["verified_at"] = ts.UTC().Format(time.RFC3339)
		}
	}
	writeJSONBody(w, http.StatusOK, resp)
}

// deliverPluginChannel forwards a notification to a running notify.channel@1
// plugin (#718).
func (h *Hub) deliverPluginChannel(ctx context.Context, c notify.Channel, m notify.Message) error {
	if h == nil {
		return errors.New("notification channel plugin is unavailable")
	}
	r, _ := h.plugins.Load().(*pluginRunner)
	if r == nil || r.sup == nil {
		return errors.New("notification channel plugin is unavailable")
	}
	t := m.Texts[c.Language]
	if t.Subject == "" && t.Body == "" {
		t = m.Texts[notify.LangEN]
	}
	settingsJSON, err := json.Marshal(c.PluginSettings)
	if err != nil {
		return err
	}
	secretsJSON, err := json.Marshal(c.PluginSecrets)
	if err != nil {
		return err
	}
	return r.sup.DeliverChannel(ctx, c.Kind, &pluginv1.ChannelDeliverRequest{
		ChannelName:  c.Name,
		Subject:      t.Subject,
		Body:         t.Body,
		Level:        m.Level,
		Event:        m.Event,
		Language:     c.Language,
		SettingsJson: settingsJSON,
		SecretsJson:  secretsJSON,
	})
}
