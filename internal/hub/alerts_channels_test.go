package hub

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/notify"
)

type fakeTester struct {
	err   error
	calls []notify.Channel
}

func (f *fakeTester) SendTest(_ context.Context, c notify.Channel) error {
	f.calls = append(f.calls, c)
	return f.err
}

// channelAPIs gives an admin, an operator and a viewer of one hub with the
// channel API on, over the hub's real store.
func channelAPIs(t *testing.T) (admin, operator, viewer *api, tester *fakeTester, h *Hub) {
	t.Helper()
	h = startHub(t)
	admin, operator, viewer = alertAPIs(t, h)
	tester = &fakeTester{}
	handler := NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth, Fleet: h, Updates: h.updates, Rollout: h, Plugins: h, Disks: h, Version: h.version, Certificates: h, Alerts: h.alertControl(), Channels: h.alertChannels(), ChannelTester: tester})
	for _, a := range []*api{admin, operator, viewer} {
		a.handler = handler
	}
	return
}

func TestChannelsAreForAlertsManageAndEveryChangeNeedsStepUp(t *testing.T) {
	admin, operator, viewer, _, _ := channelAPIs(t)
	for _, a := range []*api{operator, viewer} {
		for _, m := range [][2]string{{"GET", "/api/alerts/channels"}, {"POST", "/api/alerts/channels"}, {"PATCH", "/api/alerts/channels/1"}, {"DELETE", "/api/alerts/channels/1"}, {"POST", "/api/alerts/channels/1/test"}} {
			if rec := a.do(m[0], m[1], map[string]any{}); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s without the permission: %d", m[0], m[1], rec.Code)
			}
		}
	}
	// The step-up of every change is checked with the other step-up routes in apitoken_test.go.
	if rec := admin.do("GET", "/api/alerts/channels", nil); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("list: %d %s", rec.Code, rec.Body)
	}
}

func jsonOf[T any](t *testing.T, body string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return v
}

func TestAnAdminMakesChangesTestsAndDeletesChannelsWithoutAnySecretComingBack(t *testing.T) {
	admin, _, _, tester, h := channelAPIs(t)
	admin.reauth()

	// An email channel: the password is stored, never returned.
	rec := admin.do("POST", "/api/alerts/channels", map[string]any{
		"name": "ops mail", "kind": "email",
		"email": map[string]any{"host": "smtp.example.org", "port": 587, "security": "starttls", "username": "u", "password": "MAIL-PASSWORD-1", "from": "regulus@example.org", "to": []string{"ops@example.org"}},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("make email: %d %s", rec.Code, rec.Body)
	}
	mail := jsonOf[channelJSON](t, rec.Body.String())
	if mail.Email == nil || !mail.Email.PasswordSet || !mail.Enabled || mail.Language != "en" || len(mail.Events) != 1 || mail.GeneratedSecret != "" {
		t.Errorf("email channel = %+v", mail)
	}
	if strings.Contains(rec.Body.String(), "MAIL-PASSWORD-1") {
		t.Errorf("the password came back: %s", rec.Body)
	}

	// A webhook without a secret: the hub makes one and returns it once.
	rec = admin.do("POST", "/api/alerts/channels", map[string]any{"name": "hook", "kind": "webhook", "language": "it", "webhook": map[string]any{"url": "https://hooks.example.org/T0KEN-IN-THE-URL"}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("make webhook: %d %s", rec.Code, rec.Body)
	}
	hook := jsonOf[channelJSON](t, rec.Body.String())
	if len(hook.GeneratedSecret) < notify.MinWebhookSecret || hook.Webhook == nil || !hook.Webhook.URLSet || !hook.Webhook.SecretSet || strings.Contains(rec.Body.String(), "T0KEN-IN-THE-URL") {
		t.Errorf("webhook = %+v (%s)", hook, rec.Body)
	}
	secret := hook.GeneratedSecret

	// The list and a change never show a secret, and the generated one is not in them.
	for _, probe := range []string{"MAIL-PASSWORD-1", "T0KEN-IN-THE-URL", secret} {
		rec = admin.do("GET", "/api/alerts/channels", nil)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), probe) || len(jsonOf[[]channelJSON](t, rec.Body.String())) != 2 {
			t.Errorf("list leaks %q or is wrong: %d %s", probe, rec.Code, rec.Body)
		}
	}
	rec = admin.do("PATCH", "/api/alerts/channels/"+itoa(mail.ID), map[string]any{"enabled": false, "email": map[string]any{"to": []string{"a@example.org", "b@example.org"}}})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "MAIL-PASSWORD-1") {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	changed := jsonOf[channelJSON](t, rec.Body.String())
	if changed.Enabled || len(changed.Email.To) != 2 || !changed.Email.PasswordSet {
		t.Errorf("changed = %+v (the password must stay)", changed)
	}
	stored, err := h.notifyStore.Get(context.Background(), mail.ID)
	if err != nil || stored.Email.Password != "MAIL-PASSWORD-1" {
		t.Errorf("the stored password changed: %v %v", err, stored.Email)
	}

	// A test message goes through the channel even when it is off, and says what happened.
	rec = admin.do("POST", "/api/alerts/channels/"+itoa(mail.ID)+"/test", map[string]any{})
	if rec.Code != http.StatusOK || len(tester.calls) != 1 || tester.calls[0].Email == nil || tester.calls[0].Email.Password != "MAIL-PASSWORD-1" {
		t.Errorf("test: %d %s (calls %d)", rec.Code, rec.Body, len(tester.calls))
	}
	// A second one at once is refused (rate limit), with Retry-After.
	rec = admin.do("POST", "/api/alerts/channels/"+itoa(hook.ID)+"/test", map[string]any{})
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || len(tester.calls) != 1 {
		t.Errorf("second test: %d %v", rec.Code, rec.Header())
	}

	// Deleting it removes it.
	if rec := admin.do("DELETE", "/api/alerts/channels/"+itoa(hook.ID), map[string]any{}); rec.Code != http.StatusNoContent {
		t.Errorf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := admin.do("DELETE", "/api/alerts/channels/"+itoa(hook.ID), map[string]any{}); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "alert_channel_not_found") {
		t.Errorf("delete again: %d %s", rec.Code, rec.Body)
	}

	// The audit log has the four actions and no secret.
	entries, err := h.auth.Audit(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]bool{}
	for _, e := range entries {
		if e.Event != auth.EventAlertChannelChanged {
			continue
		}
		actions[e.Code] = true
		all := e.Detail + e.Target + e.Args["fields"] + e.Args["channel"]
		for _, probe := range []string{"MAIL-PASSWORD-1", "T0KEN-IN-THE-URL", secret} {
			if strings.Contains(all, probe) {
				t.Errorf("the audit entry %+v holds %q", e, probe)
			}
		}
	}
	for _, a := range []string{auth.CodeAlertChannelCreated, auth.CodeAlertChannelChanged, auth.CodeAlertChannelTestSent, auth.CodeAlertChannelDeleted} {
		if !actions[a] {
			t.Errorf("no audit event for %q (%v)", a, actions)
		}
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestChannelErrorsHaveCodesAndTheFailureOfATestSaysNothingAboutWhy(t *testing.T) {
	admin, _, _, tester, _ := channelAPIs(t)
	admin.reauth()
	cases := []struct {
		name   string
		body   map[string]any
		status int
		code   string
	}{
		{"no kind", map[string]any{"name": "x"}, 400, "alert_channel_invalid"},
		{"http webhook", map[string]any{"name": "x", "kind": "webhook", "webhook": map[string]any{"url": "http://x.example"}}, 400, "alert_channel_invalid"},
		{"short secret", map[string]any{"name": "x", "kind": "webhook", "webhook": map[string]any{"url": "https://x.example", "secret": "short"}}, 400, "alert_channel_invalid"},
		{"password without TLS", map[string]any{"name": "x", "kind": "email", "email": map[string]any{"host": "h.example", "port": 25, "security": "none", "username": "u", "password": "p", "from": "a@b.example", "to": []string{"c@d.example"}}}, 400, "alert_channel_invalid"},
	}
	for _, c := range cases {
		rec := admin.do("POST", "/api/alerts/channels", c.body)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.code) {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
	}
	good := map[string]any{"name": "dup", "kind": "webhook", "webhook": map[string]any{"url": "https://x.example/SECRET-PATH"}}
	if rec := admin.do("POST", "/api/alerts/channels", good); rec.Code != http.StatusCreated {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := admin.do("POST", "/api/alerts/channels", good); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "alert_channel_name_taken") {
		t.Errorf("duplicate: %d %s", rec.Code, rec.Body)
	}
	if rec := admin.do("PATCH", "/api/alerts/channels/1", map[string]any{"kind": "email"}); rec.Code != http.StatusBadRequest {
		t.Errorf("kind change: %d %s", rec.Code, rec.Body)
	}
	if rec := admin.do("POST", "/api/alerts/channels/999/test", map[string]any{}); rec.Code != http.StatusNotFound {
		t.Errorf("unknown channel: %d %s", rec.Code, rec.Body)
	}
	// A failed test is 502 with a code, and the reason (which names a host and the secret path) is nowhere.
	tester.err = errors.New("Post https://x.example/SECRET-PATH: connection refused")
	rec := admin.do("POST", "/api/alerts/channels/1/test", map[string]any{})
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "alert_channel_test_failed") || strings.Contains(rec.Body.String(), "SECRET-PATH") {
		t.Errorf("failed test: %d %s", rec.Code, rec.Body)
	}
}

func TestChannelsAnswer404WhenTheHubHasNone(t *testing.T) {
	h := startHub(t)
	admin, _, _ := alertAPIs(t, h)
	handler := NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth, Fleet: h, Updates: h.updates, Rollout: h, Plugins: h, Disks: h, Version: h.version, Certificates: h})
	admin.handler = handler
	if rec := admin.do("GET", "/api/alerts/channels", nil); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "alert_channels_unavailable") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

// An ntfy channel made without a topic gets a long random one, shown once (the
// phone subscribes to it), and neither the topic nor the token comes back in a
// list, a change or the audit log.
func TestAnNtfyChannelShowsItsGeneratedTopicOnceAndNoSecretComesBack(t *testing.T) {
	admin, _, _, tester, h := channelAPIs(t)
	admin.reauth()
	rec := admin.do("POST", "/api/alerts/channels", map[string]any{
		"name": "phone", "kind": "ntfy", "language": "it",
		"ntfy": map[string]any{"server": "https://ntfy.example.org", "token": "tk_NTFY-TOKEN-1"},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("make ntfy: %d %s", rec.Code, rec.Body)
	}
	made := jsonOf[channelJSON](t, rec.Body.String())
	topic := made.GeneratedTopic
	if len(topic) < notify.MinNtfyTopic || !strings.HasPrefix(topic, "regulus-") || made.Ntfy == nil || !made.Ntfy.TopicSet || !made.Ntfy.TokenSet || made.Ntfy.Server != "https://ntfy.example.org" {
		t.Fatalf("ntfy channel = %+v (%s)", made, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "tk_NTFY-TOKEN-1") {
		t.Errorf("the token came back: %s", rec.Body)
	}

	for _, probe := range []string{topic, "tk_NTFY-TOKEN-1"} {
		rec = admin.do("GET", "/api/alerts/channels", nil)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), probe) {
			t.Errorf("the list leaks %q: %s", probe, rec.Body)
		}
	}
	rec = admin.do("PATCH", "/api/alerts/channels/"+itoa(made.ID), map[string]any{"ntfy": map[string]any{"minimal": true}})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), topic) {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	stored, err := h.notifyStore.Get(context.Background(), made.ID)
	if err != nil || stored.Ntfy.Topic != topic || stored.Ntfy.Token != "tk_NTFY-TOKEN-1" || !stored.Ntfy.Minimal {
		t.Errorf("a change lost a secret: %v %+v", err, stored.Ntfy)
	}
	rec = admin.do("POST", "/api/alerts/channels/"+itoa(made.ID)+"/test", map[string]any{})
	if rec.Code != http.StatusOK || len(tester.calls) != 1 || tester.calls[0].Ntfy == nil || tester.calls[0].Ntfy.Topic != topic {
		t.Errorf("test: %d %s", rec.Code, rec.Body)
	}

	// An http server, or a topic that anybody could guess, is refused.
	for name, body := range map[string]map[string]any{
		"http":  {"name": "a", "kind": "ntfy", "ntfy": map[string]any{"server": "http://ntfy.example.org"}},
		"topic": {"name": "b", "kind": "ntfy", "ntfy": map[string]any{"server": "https://ntfy.example.org", "topic": "alerts"}},
	} {
		if rec := admin.do("POST", "/api/alerts/channels", body); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "alert_channel_invalid") {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// An http server is accepted only with the explicit acceptance, which the
	// API shows back.
	rec = admin.do("POST", "/api/alerts/channels", map[string]any{"name": "lan", "kind": "ntfy", "ntfy": map[string]any{"server": "http://ntfy.lan:8080", "allow_http": true}})
	var lan channelJSON
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("accepted http: %d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &lan); err != nil || lan.Ntfy == nil || !lan.Ntfy.AllowHTTP {
		t.Errorf("accepted http answer: %v %+v", err, lan.Ntfy)
	}
	entries, err := h.auth.Audit(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		all := e.Detail + e.Target + e.Args["fields"] + e.Args["channel"]
		if strings.Contains(all, topic) || strings.Contains(all, "tk_NTFY-TOKEN-1") {
			t.Errorf("the audit entry %+v holds a secret", e)
		}
	}
}

// A channel takes automations only when asked (#1171, SEC-1): the API shows the
// kind of event and a channel made without it takes alerts only.
func TestAChannelTakesAutomationsOnlyWhenAskedAndTheAPIShowsIt(t *testing.T) {
	admin, _, _, _, _ := channelAPIs(t)
	admin.reauth()
	rec := admin.do("POST", "/api/alerts/channels", map[string]any{
		"name": "plain", "kind": "ntfy", "ntfy": map[string]any{"server": "https://ntfy.example.org"},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("make: %d %s", rec.Code, rec.Body)
	}
	plain := jsonOf[channelJSON](t, rec.Body.String())
	if len(plain.Events) != 1 || plain.Events[0] != notify.EventAlerts {
		t.Errorf("a new channel takes %v, want alerts only", plain.Events)
	}
	rec = admin.do("PATCH", "/api/alerts/channels/"+itoa(plain.ID), map[string]any{"events": []string{"alerts", "automations"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	if got := jsonOf[channelJSON](t, rec.Body.String()); len(got.Events) != 2 || got.Events[1] != notify.EventAutomations {
		t.Errorf("events = %v", got.Events)
	}
	rec = admin.do("PATCH", "/api/alerts/channels/"+itoa(plain.ID), map[string]any{"events": []string{"bogus"}})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "alert_channel_invalid") {
		t.Errorf("a bogus event: %d %s", rec.Code, rec.Body)
	}
}
