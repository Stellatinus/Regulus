package hub

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/alerts"
	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/notify"
	"github.com/CodexCircle/Regulus/internal/notify/notifytest"
)

const hookSecret = "a-signing-secret-long-enough"

// webhookSink is a TLS webhook receiver that checks the signature.
type webhookSink struct {
	*httptest.Server
	mu     sync.Mutex
	kinds  []string
	fail   atomic.Int32
	hang   chan struct{}
	forged atomic.Int32
}

func newWebhookSink(t *testing.T) *webhookSink {
	t.Helper()
	s := &webhookSink{}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.hang != nil {
			select {
			case <-s.hang:
			case <-r.Context().Done():
				return
			}
		}
		body, _ := io.ReadAll(r.Body)
		if !notify.Verify(hookSecret, r.Header.Get(notify.HeaderTimestamp), body, r.Header.Get(notify.HeaderSignature)) {
			s.forged.Add(1)
			http.Error(w, "forged", http.StatusUnauthorized)
			return
		}
		if s.fail.Add(-1) >= 0 {
			http.Error(w, "later", http.StatusServiceUnavailable)
			return
		}
		var m struct {
			Kind string `json:"kind"`
			Data struct {
				Alert alerts.Alert `json:"alert"`
			} `json:"data"`
		}
		_ = json.Unmarshal(body, &m)
		s.mu.Lock()
		s.kinds = append(s.kinds, m.Kind+":"+string(m.Data.Alert.Condition))
		s.mu.Unlock()
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *webhookSink) got() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.kinds...)
}

// deliveryHub is a hub whose alerts go to a mail server and a webhook the test
// controls, with short retries. The hub's own delivery runs with its timers.
func deliveryHub(t *testing.T, hook *webhookSink, smtp *notifytest.FakeSMTP, retries ...time.Duration) *Hub {
	t.Helper()
	h := startHubWithConfig(t, config.Default(), withNotifyOptions(notify.WithHTTPClient(hook.Client()), notify.WithTLSConfig(smtp.ClientTLS()), notify.WithRetryDelays(retries...)))
	ctx := context.Background()
	if _, err := h.notifyStore.Create(ctx, notify.Channel{Name: "hook", Kind: notify.KindWebhook, Enabled: true, Events: []string{notify.EventAlerts}, Language: notify.LangEN,
		Webhook: &notify.WebhookConfig{URL: hook.URL, Secret: hookSecret}}, "test"); err != nil {
		t.Fatal(err)
	}
	host, port := smtp.Addr()
	if _, err := h.notifyStore.Create(ctx, notify.Channel{Name: "mail", Kind: notify.KindEmail, Enabled: true, Events: []string{notify.EventAlerts}, Language: notify.LangIT,
		Email: &notify.EmailConfig{Host: host, Port: port, Security: notify.SecurityStartTLS, Username: smtp.User, Password: smtp.Pass, From: "regulus@example.test", To: []string{"ops@example.test"}}}, "test"); err != nil {
		t.Fatal(err)
	}
	rules, _ := h.Alerts().Rules(ctx)
	for _, r := range rules {
		if r.Condition == alerts.DiskFull {
			r.Duration = 0
			if err := h.Alerts().SetRule(ctx, r, "test"); err != nil {
				t.Fatal(err)
			}
		}
	}
	return h
}

func diskSnapshot(now time.Time, usedPercent uint64) alerts.Snapshot {
	return alerts.Snapshot{Now: now, Agents: []alerts.Agent{{
		ID: "a1", Name: "db1", Connected: true, Reporting: true, LastSeen: now,
		Disks: []alerts.Disk{{Mount: "/", TotalBytes: 100, UsedBytes: usedPercent}},
	}}}
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// An alert that opens, rises and resolves sends one email and one signed
// webhook for each of the three changes, and the evaluation does not wait (#414).
func TestAnAlertThatOpensRisesAndResolvesIsDeliveredByEmailAndWebhook(t *testing.T) {
	t.Parallel()
	hook, smtp := newWebhookSink(t), notifytest.New(t, false)
	h := deliveryHub(t, hook, smtp, time.Millisecond)
	ctx := context.Background()
	t0 := time.Now()

	start := time.Now()
	for _, step := range []struct {
		at   time.Duration
		used uint64
	}{{0, 92}, {time.Minute, 98}, {2 * time.Minute, 50}, {3*time.Minute + time.Second, 50}} {
		if err := h.Alerts().Evaluate(ctx, diskSnapshot(t0.Add(step.at), step.used)); err != nil {
			t.Fatal(err)
		}
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("four evaluations took %v: they waited for the delivery", took)
	}

	waitUntil(t, "three webhooks and three emails", func() bool { return len(hook.got()) == 3 && len(smtp.Sent()) == 3 })
	time.Sleep(100 * time.Millisecond) // nothing more is coming
	// The dispatcher delivers with several workers, so the order of arrival is
	// not the order of the changes: compare the set.
	gotHooks := hook.got()
	sort.Strings(gotHooks)
	if got := strings.Join(gotHooks, " "); got != "alert.escalated:disk_full alert.opened:disk_full alert.resolved:disk_full" {
		t.Errorf("webhooks = %s", got)
	}
	if hook.forged.Load() != 0 {
		t.Error("a webhook was not signed correctly")
	}
	if len(hook.got()) != 3 || len(smtp.Sent()) != 3 {
		t.Errorf("%d webhooks and %d emails, want 3 and 3", len(hook.got()), len(smtp.Sent()))
	}
	// The channel is Italian: the mail says so, and carries the server and the disk.
	// The mails also arrive in any order: the one that opened the alert says "aperto".
	var opened string
	for _, m := range smtp.Sent() {
		if strings.Contains(decodeQP(m.Data), "aperto") {
			opened = m.Data
			break
		}
	}
	if opened == "" {
		t.Fatalf("no email says \"aperto\":\n%s", smtp.Sent()[0].Data)
	}
	for _, want := range []string{"Disco pieno", "db1"} {
		if !strings.Contains(decodeQP(opened), want) {
			t.Errorf("the opening email lacks %q:\n%s", want, opened)
		}
	}
	if smtp.Plain != 0 {
		t.Error("an email crossed a connection without TLS")
	}
}

func decodeQP(s string) string {
	r := strings.NewReplacer("=\r\n", "", "=C3=A8", "è", "=C3=A0", "à")
	return r.Replace(s)
}

func TestAFailingWebhookIsRetriedThroughTheHub(t *testing.T) {
	t.Parallel()
	hook, smtp := newWebhookSink(t), notifytest.New(t, false)
	hook.fail.Store(2)
	h := deliveryHub(t, hook, smtp, time.Millisecond, time.Millisecond, time.Millisecond)
	if err := h.Alerts().Evaluate(context.Background(), diskSnapshot(time.Now(), 92)); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the webhook after two failures", func() bool { return len(hook.got()) == 1 })
	time.Sleep(50 * time.Millisecond)
	if len(hook.got()) != 1 {
		t.Errorf("delivered %d times", len(hook.got()))
	}
	if contains(auditEvents(t, h), auth.EventAlertDeliveryFailed) {
		t.Error("a delivery that succeeded on a retry was reported as failed")
	}
}

func TestADeliveryThatGivesUpIsAuditedWithoutItsReason(t *testing.T) {
	t.Parallel()
	hook, smtp := newWebhookSink(t), notifytest.New(t, false)
	hook.fail.Store(1000)
	h := deliveryHub(t, hook, smtp, time.Millisecond, time.Millisecond)
	if err := h.Alerts().Evaluate(context.Background(), diskSnapshot(time.Now(), 92)); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "alert_delivery_failed", func() bool { return contains(auditEvents(t, h), auth.EventAlertDeliveryFailed) })
	entries, _ := h.auth.Audit(context.Background(), 100)
	for _, e := range entries {
		if e.Event == auth.EventAlertDeliveryFailed {
			if e.Actor != auth.SystemActor || e.Args["channel"] != "hook" || e.Args["attempts"] != "3" || strings.Contains(e.Detail, hook.URL) {
				t.Errorf("entry = %+v", e)
			}
		}
	}
	// The email, on the other channel, went through. The channels are delivered
	// in parallel and the webhook gives up after a few milliseconds, while the
	// email goes through STARTTLS: wait for it instead of reading it at once.
	waitUntil(t, "the email", func() bool { return len(smtp.Sent()) >= 1 })
	if len(smtp.Sent()) != 1 {
		t.Errorf("%d emails, want 1", len(smtp.Sent()))
	}
}

func TestAHangingReceiverDoesNotHoldTheEvaluation(t *testing.T) {
	t.Parallel()
	hook, smtp := newWebhookSink(t), notifytest.New(t, false)
	hook.hang = make(chan struct{})
	t.Cleanup(func() { close(hook.hang) })
	h := deliveryHub(t, hook, smtp, time.Hour)
	ctx := context.Background()
	t0 := time.Now()
	start := time.Now()
	for i := range 20 {
		if err := h.Alerts().Evaluate(ctx, diskSnapshot(t0.Add(time.Duration(i)*time.Second), 92)); err != nil {
			t.Fatal(err)
		}
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the evaluations waited for the receiver: %v", took)
	}
	// The other channel is not held up by it either.
	waitUntil(t, "the email", func() bool { return len(smtp.Sent()) == 1 })
}
