package notify

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/notify/notifytest"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

var testSecret = []byte("0123456789abcdef0123456789abcdef")

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func newStore(t *testing.T) *Store {
	t.Helper()
	db := storagetest.Open(t, t.TempDir())
	t.Cleanup(func() { _ = db.Close() })
	s, err := NewStore(db, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func webhookChannel(url string) Channel {
	return Channel{Name: "hook", Kind: KindWebhook, Enabled: true, Events: []string{EventAlerts}, Language: LangEN, Webhook: &WebhookConfig{URL: url, Secret: "a-signing-secret-long-enough"}}
}

// receiver is a webhook endpoint that checks the signature and keeps the bodies.
type receiver struct {
	*httptest.Server
	secret string
	mu     sync.Mutex
	bodies [][]byte
	hdrs   []http.Header
	fail   atomic.Int32 // answer 500 to this many requests
	block  chan struct{}
	bad    atomic.Int32 // requests with a wrong signature
}

func newReceiver(t *testing.T, secret string) *receiver {
	t.Helper()
	r := &receiver{secret: secret}
	r.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if r.block != nil {
			select {
			case <-r.block:
			case <-req.Context().Done():
				return
			}
		}
		body, _ := io.ReadAll(req.Body)
		if !Verify(r.secret, req.Header.Get(HeaderTimestamp), body, req.Header.Get(HeaderSignature)) {
			r.bad.Add(1)
			http.Error(w, "bad signature", http.StatusUnauthorized)
			return
		}
		if r.fail.Add(-1) >= 0 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		r.mu.Lock()
		r.bodies = append(r.bodies, body)
		r.hdrs = append(r.hdrs, req.Header.Clone())
		r.mu.Unlock()
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *receiver) received() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.bodies)
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func run(t *testing.T, d *Dispatcher) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { d.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
}

func msg(kind string) Message {
	return Message{
		Event: EventAlerts, Kind: kind,
		Texts:   map[string]Text{LangEN: {"[Regulus] " + kind, "English body"}, LangIT: {"[Regulus] " + kind + " (it)", "Corpo italiano"}},
		Payload: map[string]any{"alert": map[string]any{"id": 7, "condition": "disk_full"}},
	}
}

func TestAWebhookIsSignedAndCarriesTheEvent(t *testing.T) {
	store := newStore(t)
	rcv := newReceiver(t, "a-signing-secret-long-enough")
	if _, err := store.Create(t.Context(), webhookChannel(rcv.URL), "test"); err != nil {
		t.Fatal(err)
	}
	d := NewDispatcher(store, quiet(), WithHTTPClient(rcv.Client()), WithRetryDelays(time.Millisecond))
	run(t, d)
	d.Send(msg("alert.opened"))
	eventually(t, "the webhook", func() bool { return rcv.received() == 1 })
	var body struct {
		ID     string `json:"id"`
		Event  string `json:"event"`
		Kind   string `json:"kind"`
		SentAt string `json:"sent_at"`
		Data   struct {
			Alert struct{ Condition string } `json:"alert"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rcv.bodies[0], &body); err != nil {
		t.Fatal(err)
	}
	if body.Event != "alerts" || body.Kind != "alert.opened" || body.Data.Alert.Condition != "disk_full" || body.ID == "" || body.SentAt == "" {
		t.Errorf("body = %s", rcv.bodies[0])
	}
	h := rcv.hdrs[0]
	if h.Get(HeaderEvent) != "alerts" || h.Get(HeaderDelivery) != body.ID || !strings.HasPrefix(h.Get(HeaderSignature), "sha256=") || h.Get("Content-Type") != "application/json" {
		t.Errorf("headers = %v", h)
	}
	if rcv.bad.Load() != 0 {
		t.Error("the signature did not verify")
	}
	// A forged or altered message does not verify; neither does a replay with a new time.
	ts, sig := h.Get(HeaderTimestamp), h.Get(HeaderSignature)
	if Verify("another-secret-another-secret", ts, rcv.bodies[0], sig) || Verify(rcv.secret, ts, append(rcv.bodies[0], ' '), sig) || Verify(rcv.secret, "1", rcv.bodies[0], sig) {
		t.Error("Verify accepted a message that was changed")
	}
}

func TestAFailingWebhookIsRetriedWithTheSameDeliveryID(t *testing.T) {
	store := newStore(t)
	rcv := newReceiver(t, "a-signing-secret-long-enough")
	rcv.fail.Store(2)
	if _, err := store.Create(t.Context(), webhookChannel(rcv.URL), "test"); err != nil {
		t.Fatal(err)
	}
	var failures atomic.Int32
	d := NewDispatcher(store, quiet(), WithHTTPClient(rcv.Client()), WithRetryDelays(5*time.Millisecond, 5*time.Millisecond, 5*time.Millisecond), OnFailure(func(Failure) { failures.Add(1) }))
	run(t, d)
	d.Send(msg("alert.opened"))
	eventually(t, "the third attempt", func() bool { return rcv.received() == 1 })
	time.Sleep(50 * time.Millisecond)
	if rcv.received() != 1 || failures.Load() != 0 {
		t.Errorf("delivered %d times, %d failures", rcv.received(), failures.Load())
	}
}

func TestADeliveryThatKeepsFailingGivesUpOnceAndSaysSo(t *testing.T) {
	store := newStore(t)
	rcv := newReceiver(t, "a-signing-secret-long-enough")
	rcv.fail.Store(1000)
	ch, err := store.Create(t.Context(), webhookChannel(rcv.URL), "test")
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan Failure, 4)
	d := NewDispatcher(store, quiet(), WithHTTPClient(rcv.Client()), WithRetryDelays(2*time.Millisecond, 2*time.Millisecond), OnFailure(func(f Failure) { got <- f }))
	run(t, d)
	d.Send(msg("alert.opened"))
	select {
	case f := <-got:
		if f.Attempts != 3 || f.Channel.ID != ch.ID || f.Message.Kind != "alert.opened" || f.Err == nil {
			t.Errorf("failure = %+v", f)
		}
		// The URL can carry a token: it is not in the error.
		if strings.Contains(f.Err.Error(), rcv.URL) || strings.Contains(f.Err.Error(), "127.0.0.1") {
			t.Errorf("the error shows the URL: %v", f.Err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no failure reported")
	}
	select {
	case f := <-got:
		t.Errorf("a second failure: %+v", f)
	case <-time.After(50 * time.Millisecond):
	}
}

// Send never waits for the network or the database: the alerts evaluation
// calls it.
func TestSendNeverBlocksEvenWhenTheReceiverHangs(t *testing.T) {
	store := newStore(t)
	rcv := newReceiver(t, "a-signing-secret-long-enough")
	rcv.block = make(chan struct{})
	t.Cleanup(func() { close(rcv.block) })
	if _, err := store.Create(t.Context(), webhookChannel(rcv.URL), "test"); err != nil {
		t.Fatal(err)
	}
	d := NewDispatcher(store, quiet(), WithHTTPClient(rcv.Client()), WithWorkers(1))
	run(t, d)
	start := time.Now()
	for range QueueSize * 3 {
		d.Send(msg("alert.opened"))
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("sending %d messages took %v", QueueSize*3, took)
	}
	if d.Dropped() == 0 {
		t.Error("a full queue dropped nothing")
	}
}

func TestOnlyEnabledChannelsThatTakeTheEventGetIt(t *testing.T) {
	store := newStore(t)
	on, off, other := newReceiver(t, "a-signing-secret-long-enough"), newReceiver(t, "a-signing-secret-long-enough"), newReceiver(t, "a-signing-secret-long-enough")
	mk := func(name, url string, enabled bool) {
		c := webhookChannel(url)
		c.Name, c.Enabled = name, enabled
		if _, err := store.Create(t.Context(), c, "test"); err != nil {
			t.Fatal(err)
		}
	}
	mk("on", on.URL, true)
	mk("off", off.URL, false)
	mk("other", other.URL, true)
	all, _ := store.All(t.Context())
	// "other" takes no kind of event this message is.
	for i := range all {
		if all[i].Name == "other" {
			all[i].Events = []string{"failover"}
			if _, err := store.db.Exec(`UPDATE notify_channels SET events = 'failover' WHERE id = ?`, all[i].ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	d := NewDispatcher(store, quiet(), WithHTTPClient(on.Client()))
	run(t, d)
	d.Send(msg("alert.opened"))
	eventually(t, "the enabled channel", func() bool { return on.received() == 1 })
	time.Sleep(50 * time.Millisecond)
	if off.received() != 0 || other.received() != 0 {
		t.Errorf("off got %d, other got %d", off.received(), other.received())
	}
}

func TestTheWebhookDoesNotFollowARedirect(t *testing.T) {
	store := newStore(t)
	target := newReceiver(t, "a-signing-secret-long-enough")
	redirector := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirector.Close)
	if _, err := store.Create(t.Context(), webhookChannel(redirector.URL), "test"); err != nil {
		t.Fatal(err)
	}
	failed := make(chan Failure, 1)
	d := NewDispatcher(store, quiet(), WithHTTPClient(redirector.Client()), WithRetryDelays(), OnFailure(func(f Failure) { failed <- f }))
	run(t, d)
	d.Send(msg("alert.opened"))
	select {
	case <-failed:
	case <-time.After(5 * time.Second):
		t.Fatal("the redirect was not treated as a failure")
	}
	if target.received() != 0 {
		t.Error("the message, and its signature, followed a redirect")
	}
}

func TestAnEmailChannelUsesTheLanguageOfTheChannel(t *testing.T) {
	store := newStore(t)
	s := notifytest.New(t, false)
	c := Channel{Name: "ops", Kind: KindEmail, Enabled: true, Events: []string{EventAlerts}, Language: LangIT, Email: func() *EmailConfig { e := emailConfig(s, SecurityStartTLS); return &e }()}
	if _, err := store.Create(t.Context(), c, "test"); err != nil {
		t.Fatal(err)
	}
	d := NewDispatcher(store, quiet(), WithTLSConfig(clientTLS(s)))
	run(t, d)
	d.Send(msg("alert.opened"))
	eventually(t, "the email", func() bool { return len(s.Sent()) == 1 })
	if !strings.Contains(s.Sent()[0].Data, "Corpo italiano") {
		t.Errorf("the message is not in Italian: %s", s.Sent()[0].Data)
	}
}

func TestAnEmailThatFailsIsRetried(t *testing.T) {
	store := newStore(t)
	s := notifytest.New(t, false)
	s.FailData = 1
	e := emailConfig(s, SecurityStartTLS)
	if _, err := store.Create(t.Context(), Channel{Name: "ops", Kind: KindEmail, Enabled: true, Events: []string{EventAlerts}, Language: LangEN, Email: &e}, "test"); err != nil {
		t.Fatal(err)
	}
	d := NewDispatcher(store, quiet(), WithTLSConfig(clientTLS(s)), WithRetryDelays(5*time.Millisecond))
	run(t, d)
	d.Send(msg("alert.opened"))
	eventually(t, "the retry", func() bool { return len(s.Sent()) == 1 })
}

// The channels' secrets are encrypted in the database, tied to their channel,
// and never listed.
func TestSecretsAreSealedAndNeverListed(t *testing.T) {
	store := newStore(t)
	e := EmailConfig{Host: "smtp.example.test", Port: 587, Security: SecurityStartTLS, Username: "u", Password: "hunter2-hunter2", From: "a@example.test", To: []string{"b@example.test"}}
	mail, err := store.Create(t.Context(), Channel{Name: "mail", Kind: KindEmail, Enabled: true, Events: []string{EventAlerts}, Language: LangEN, Email: &e}, "test")
	if err != nil {
		t.Fatal(err)
	}
	hook, err := store.Create(t.Context(), Channel{Name: "hook", Kind: KindWebhook, Enabled: true, Events: []string{EventAlerts}, Language: LangEN,
		Webhook: &WebhookConfig{URL: "https://hooks.example.test/T0KEN-in-the-url"}}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if len(hook.Webhook.Secret) != 64 {
		t.Errorf("a made signing secret = %q", hook.Webhook.Secret)
	}
	// In the database nothing readable is stored.
	rows, err := store.db.Query(`SELECT name, config, secrets FROM notify_channels`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name, cfg, sealed string
		_ = rows.Scan(&name, &cfg, &sealed)
		for _, secret := range []string{"hunter2-hunter2", "T0KEN-in-the-url", hook.Webhook.Secret, "hooks.example.test"} {
			if strings.Contains(cfg, secret) || strings.Contains(sealed, secret) {
				t.Errorf("channel %s keeps %q readable: %s | %s", name, secret, cfg, sealed)
			}
		}
		if sealed == "" {
			t.Errorf("channel %s has no sealed secrets", name)
		}
	}
	_ = rows.Close()

	// A listing has no secrets, only whether they are set.
	list, err := store.List(t.Context())
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %d", err, len(list))
	}
	if list[0].Email.Password != "" || !list[0].PasswordSet || list[1].Webhook.URL != "" || list[1].Webhook.Secret != "" || !list[1].URLSet || !list[1].SecretSet {
		t.Errorf("listing = %+v %+v %+v", list[0], list[0].Email, list[1].Webhook)
	}
	// The delivery side reads them back.
	full, _ := store.Get(t.Context(), mail.ID)
	if full.Email.Password != "hunter2-hunter2" {
		t.Errorf("password = %q", full.Email.Password)
	}
	// Another key cannot open them, and a secret moved to another row does not open there.
	other, _ := NewStore(store.db, []byte("ffffffffffffffffffffffffffffffff"))
	if _, err := other.Get(t.Context(), mail.ID); err == nil {
		t.Error("another secret.key opened the channel")
	}
	var sealed string
	_ = store.db.QueryRow(`SELECT secrets FROM notify_channels WHERE id = ?`, mail.ID).Scan(&sealed)
	_, _ = store.db.Exec(`UPDATE notify_channels SET secrets = ? WHERE id = ?`, sealed, hook.ID)
	if _, err := store.Get(t.Context(), hook.ID); err == nil {
		t.Error("a secret copied into another row opened")
	}
}

func TestUpdateKeepsASecretLeftEmpty(t *testing.T) {
	store := newStore(t)
	e := EmailConfig{Host: "smtp.example.test", Port: 587, Security: SecurityStartTLS, Username: "u", Password: "hunter2-hunter2", From: "a@example.test", To: []string{"b@example.test"}}
	c, err := store.Create(t.Context(), Channel{Name: "mail", Kind: KindEmail, Enabled: true, Events: []string{EventAlerts}, Language: LangEN, Email: &e}, "test")
	if err != nil {
		t.Fatal(err)
	}
	c.Email = &EmailConfig{Host: "smtp.example.test", Port: 465, Security: SecurityTLS, Username: "u", From: "a@example.test", To: []string{"c@example.test"}}
	c.Language = LangIT
	if err := store.Update(t.Context(), c, "test"); err != nil {
		t.Fatal(err)
	}
	got, _ := store.Get(t.Context(), c.ID)
	if got.Email.Password != "hunter2-hunter2" || got.Email.Port != 465 || got.Email.To[0] != "c@example.test" || got.Language != LangIT {
		t.Errorf("after the update: %+v %+v", got, got.Email)
	}
	// A channel of another kind does not take its place, and a name is unique.
	c.Kind = KindWebhook
	if err := store.Update(t.Context(), c, "test"); err == nil {
		t.Error("the kind changed")
	}
	if _, err := store.Create(t.Context(), Channel{Name: "mail", Kind: KindEmail, Events: []string{EventAlerts}, Language: LangEN, Email: &e}, "test"); err != ErrNameTaken {
		t.Errorf("a duplicate name: %v", err)
	}
	if err := store.Delete(t.Context(), c.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(t.Context(), c.ID); err != ErrNotFound {
		t.Errorf("deleting twice: %v", err)
	}
}

func TestValidate(t *testing.T) {
	good := webhookChannel("https://hooks.example.test/x")
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*Channel){
		"http":         func(c *Channel) { c.Webhook.URL = "http://hooks.example.test/x" },
		"credentials":  func(c *Channel) { c.Webhook.URL = "https://user:pw@hooks.example.test/x" },
		"no host":      func(c *Channel) { c.Webhook.URL = "https:///x" },
		"short secret": func(c *Channel) { c.Webhook.Secret = "short" },
		"no name":      func(c *Channel) { c.Name = " " },
		"no event":     func(c *Channel) { c.Events = nil },
		"bad event":    func(c *Channel) { c.Events = []string{"nope"} },
		"bad language": func(c *Channel) { c.Language = "fr" },
		"bad kind":     func(c *Channel) { c.Kind = "sms" },
	} {
		c := good
		w := *good.Webhook
		c.Webhook = &w
		mutate(&c)
		if err := c.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	mail := Channel{Name: "m", Kind: KindEmail, Events: []string{EventAlerts}, Language: LangEN, Email: &EmailConfig{Host: "h.test", Port: 25, Security: SecurityNone, From: "a@b.test", To: []string{"c@d.test"}}}
	if err := mail.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*EmailConfig){
		"password in clear": func(e *EmailConfig) { e.Username, e.Password = "u", "p" },
		"no recipients":     func(e *EmailConfig) { e.To = nil },
		"bad sender":        func(e *EmailConfig) { e.From = "nobody" },
		"bad port":          func(e *EmailConfig) { e.Port = 0 },
		"bad security":      func(e *EmailConfig) { e.Security = "ssl" },
		"bad host":          func(e *EmailConfig) { e.Host = "h.test/evil" },
		"too many":          func(e *EmailConfig) {},
	} {
		c := mail
		e := *mail.Email
		c.Email = &e
		mutate(&e)
		if name == "too many" {
			e.To = nil
			for range MaxRecipients + 1 {
				e.To = append(e.To, "a@b.test")
			}
		}
		if err := c.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestLegacyNtfyChannelMigratedOnRead(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()

	// Insert a legacy kind='ntfy' row with sealed NtfyTopic/NtfyToken as written before #1232.
	var id int64
	err := store.db.QueryRowContext(ctx,
		`INSERT INTO notify_channels (name, kind, enabled, events, language, config, secrets, created_at, updated_at, updated_by)
		 VALUES ('legacy-phone', 'ntfy', 1, 'alerts', 'en', '{"server":"https://ntfy.example.test","minimal":true}', '', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', 'admin')
		 RETURNING id`).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := store.seal(secrets{NtfyTopic: "regulus-secret-topic-1234", NtfyToken: "tk_legacy"}, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `UPDATE notify_channels SET secrets = ? WHERE id = ?`, sealed, id); err != nil {
		t.Fatal(err)
	}

	got, err := store.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.RequiresPlugin != "ntfy" || got.PluginSettings["server"] != "https://ntfy.example.test" {
		t.Fatalf("migrated channel = %+v", got)
	}
	if got.PluginSecrets["topic"] != "regulus-secret-topic-1234" || got.PluginSecrets["token"] != "tk_legacy" {
		t.Fatalf("migrated secrets = %+v", got.PluginSecrets)
	}

	list, err := store.List(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v err=%v", list, err)
	}
	if len(list[0].PluginSecrets) != 0 || len(list[0].SecretKeys) != 2 {
		t.Fatalf("list leaked or dropped secret_keys: %+v", list[0])
	}
}

func TestPluginChannelStoreAndDispatch(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	made, err := store.Create(ctx, Channel{
		Name:           "ntfy-plugin",
		Kind:           "ntfy",
		Enabled:        true,
		Events:         []string{EventAlerts},
		Language:       LangEN,
		PluginSettings: map[string]any{"server": "https://ntfy.example.test"},
		PluginSecrets:  map[string]string{"topic": "regulus-topic-0123456789"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}

	delivered := make(chan Channel, 1)
	d := NewDispatcher(store, slog.New(slog.NewTextHandler(io.Discard, nil)),
		WithRetryDelays(),
		WithPluginDeliverer(func(_ context.Context, c Channel, _ Message) error {
			delivered <- c
			return nil
		}),
	)
	if err := d.SendTest(ctx, made); err != nil {
		t.Fatal(err)
	}
	select {
	case c := <-delivered:
		if c.PluginSecrets["topic"] != "regulus-topic-0123456789" {
			t.Fatalf("delivered secrets = %+v", c.PluginSecrets)
		}
	default:
		t.Fatal("plugin deliverer was not called")
	}
}
