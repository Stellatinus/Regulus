package notify

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// ntfyServer is an ntfy server that keeps what is published and the headers.
type ntfyServer struct {
	*httptest.Server
	mu    sync.Mutex
	got   []ntfyMessage
	auth  []string
	paths []string
	code  int
}

func newNtfyServer(t *testing.T) *ntfyServer {
	t.Helper()
	s := &ntfyServer{code: http.StatusOK}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.auth = append(s.auth, r.Header.Get("Authorization"))
		s.paths = append(s.paths, r.URL.Path+"?"+r.URL.RawQuery)
		if s.code != http.StatusOK {
			http.Error(w, "no", s.code)
			return
		}
		var m ntfyMessage
		if err := json.Unmarshal(body, &m); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		s.got = append(s.got, m)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *ntfyServer) count() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.got) }

const testTopic = "regulus-0123456789abcdefghij"

func ntfyChannel(server string) Channel {
	return Channel{Name: "phone", Kind: KindNtfy, Enabled: true, Events: []string{EventAlerts}, Language: LangEN,
		Ntfy: &NtfyConfig{Server: server, Topic: testTopic, Token: "tk_secret-token"}}
}

func TestAnNtfyMessageGoesToTheServerWithTheTokenAndTheTopicInTheBody(t *testing.T) {
	srv := newNtfyServer(t)
	store := newStore(t)
	if _, err := store.Create(t.Context(), ntfyChannel(srv.URL), "test"); err != nil {
		t.Fatal(err)
	}
	d := NewDispatcher(store, quiet(), WithHTTPClient(srv.Client()))
	run(t, d)
	m := msg("alert.opened")
	m.Level = LevelCritical
	d.Send(m)
	eventually(t, "the message", func() bool { return srv.count() == 1 })
	got := srv.got[0]
	if got.Topic != testTopic || got.Title != "[Regulus] alert.opened" || got.Message != "English body" || got.Priority != 5 {
		t.Errorf("published %+v", got)
	}
	if srv.auth[0] != "Bearer tk_secret-token" {
		t.Errorf("Authorization = %q", srv.auth[0])
	}
	if strings.Contains(srv.paths[0], testTopic) {
		t.Errorf("the topic is in the URL: %s", srv.paths[0])
	}
}

func TestAnNtfyChannelUsesItsLanguageAndMapsLevelsToPriorities(t *testing.T) {
	c := ntfyChannel("https://ntfy.example.test")
	cases := []struct {
		kind, level, lang string
		priority          int
		title             string
	}{
		{"alert.opened", LevelWarning, LangIT, 4, "[Regulus] alert.opened (it)"},
		{"alert.opened", LevelCritical, LangEN, 5, "[Regulus] alert.opened"},
		{"alert.resolved", LevelCritical, LangEN, 3, "[Regulus] alert.resolved"},
		{"alert.opened", "", LangEN, 3, "[Regulus] alert.opened"},
	}
	for _, tc := range cases {
		m := msg(tc.kind)
		m.Level = tc.level
		got := ntfyBody(*c.Ntfy, tc.lang, m)
		if got.Priority != tc.priority || got.Title != tc.title {
			t.Errorf("%+v: got %d %q", tc, got.Priority, got.Title)
		}
	}
}

func TestAMinimalNtfyChannelLeavesTheDetailOut(t *testing.T) {
	n := NtfyConfig{Server: "https://ntfy.example.test", Topic: testTopic, Minimal: true}
	m := msg("alert.opened")
	m.Texts[LangEN] = Text{"[Regulus] Disk full — nas01", "Disk of nas01 is 97% full"}
	got := ntfyBody(n, LangEN, m)
	if strings.Contains(got.Title+got.Message, "nas01") || strings.Contains(got.Message, "97") {
		t.Errorf("a minimal message carries detail: %+v", got)
	}
	if it := ntfyBody(n, LangIT, m); it.Message != "Qualcosa richiede la tua attenzione." {
		t.Errorf("Italian = %q", it.Message)
	}
	// A test message says what it is: the person pressed the button.
	test := msg("test")
	if ntfyBody(n, LangEN, test).Message != "English body" {
		t.Error("a minimal channel hid the test message")
	}
}

func TestALongNtfyMessageIsCutOnACharacter(t *testing.T) {
	m := msg("alert.opened")
	m.Texts[LangEN] = Text{strings.Repeat("é", 400), strings.Repeat("è", 3000)}
	got := ntfyBody(NtfyConfig{Topic: testTopic}, LangEN, m)
	if len(got.Title) > ntfyMaxTitle || len(got.Message) > ntfyMaxMessage || !json.Valid([]byte(`"`+got.Message+`"`)) {
		t.Errorf("lengths %d %d", len(got.Title), len(got.Message))
	}
}

func TestAnNtfyFailureNamesNeitherTheServerNorTheTopicNorTheToken(t *testing.T) {
	srv := newNtfyServer(t)
	srv.code = http.StatusForbidden
	d := NewDispatcher(newStore(t), quiet(), WithHTTPClient(srv.Client()))
	err := d.SendTest(t.Context(), ntfyChannel(srv.URL))
	if err == nil || !strings.Contains(err.Error(), "refused the access token") {
		t.Fatalf("err = %v", err)
	}
	for _, secret := range []string{srv.URL, testTopic, "tk_secret-token", strings.TrimPrefix(srv.URL, "https://")} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("the error shows %q: %v", secret, err)
		}
	}
	srv.Close()
	err = d.SendTest(t.Context(), ntfyChannel(srv.URL))
	if err == nil || strings.Contains(err.Error(), testTopic) || strings.Contains(err.Error(), "127.0.0.1") {
		t.Errorf("unreachable server: %v", err)
	}
}

func TestTheNtfyServerNeverRedirects(t *testing.T) {
	other := newNtfyServer(t)
	redirect := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirect.Close)
	d := NewDispatcher(newStore(t), quiet(), WithHTTPClient(redirect.Client()))
	if err := d.SendTest(t.Context(), ntfyChannel(redirect.URL)); err == nil {
		t.Error("a redirect counted as delivered")
	}
	if other.count() != 0 {
		t.Error("the message followed a redirect to another server")
	}
}

func TestANtfyChannelGetsARandomTopicAndKeepsItsSecretsSealed(t *testing.T) {
	store := newStore(t)
	c := ntfyChannel("https://ntfy.example.test")
	c.Ntfy.Topic = ""
	made, err := store.Create(t.Context(), c, "test")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(made.Ntfy.Topic, "regulus-") || len(made.Ntfy.Topic) < MinNtfyTopic {
		t.Errorf("made topic = %q", made.Ntfy.Topic)
	}
	other, _ := store.Create(t.Context(), Channel{Name: "second", Kind: KindNtfy, Enabled: true, Events: []string{EventAlerts}, Language: LangEN, Ntfy: &NtfyConfig{Server: "https://ntfy.example.test"}}, "test")
	if other.Ntfy.Topic == made.Ntfy.Topic {
		t.Error("two channels got the same topic")
	}
	rows, err := store.db.Query(`SELECT config, secrets FROM notify_channels`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var cfg, sealed string
		_ = rows.Scan(&cfg, &sealed)
		for _, secret := range []string{made.Ntfy.Topic, "tk_secret-token"} {
			if strings.Contains(cfg, secret) || strings.Contains(sealed, secret) {
				t.Errorf("a secret is readable: %s | %s", cfg, sealed)
			}
		}
	}
	_ = rows.Close()
	list, _ := store.List(t.Context())
	if list[0].Ntfy.Topic != "" || list[0].Ntfy.Token != "" || !list[0].TopicSet || !list[0].TokenSet || list[0].Ntfy.Server != "https://ntfy.example.test" {
		t.Errorf("listing = %+v", list[0].Ntfy)
	}
	// An update that leaves the secrets empty keeps them.
	upd := list[0]
	upd.Ntfy = &NtfyConfig{Server: "https://ntfy2.example.test", Minimal: true}
	if err := store.Update(t.Context(), upd, "test"); err != nil {
		t.Fatal(err)
	}
	full, _ := store.Get(t.Context(), made.ID)
	if full.Ntfy.Topic != made.Ntfy.Topic || full.Ntfy.Token != "tk_secret-token" || full.Ntfy.Server != "https://ntfy2.example.test" || !full.Ntfy.Minimal {
		t.Errorf("after the update: %+v", full.Ntfy)
	}
}

func TestValidateNtfy(t *testing.T) {
	good := ntfyChannel("https://ntfy.example.test")
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := map[string]func(*Channel){
		"http server":          func(c *Channel) { c.Ntfy.Server = "http://ntfy.example.test" },
		"credentials":          func(c *Channel) { c.Ntfy.Server = "https://u:p@ntfy.example.test" },
		"query":                func(c *Channel) { c.Ntfy.Server = "https://ntfy.example.test/?auth=x" },
		"not an address":       func(c *Channel) { c.Ntfy.Server = "ntfy" },
		"a guessable topic":    func(c *Channel) { c.Ntfy.Topic = "alerts" },
		"a topic with a slash": func(c *Channel) { c.Ntfy.Topic = "regulus-0123456789/abcdef" },
		"a token with a space": func(c *Channel) { c.Ntfy.Token = "tk x" },
		"no ntfy part":         func(c *Channel) { c.Ntfy = nil },
	}
	for name, mutate := range bad {
		c := ntfyChannel("https://ntfy.example.test")
		mutate(&c)
		if err := c.Validate(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// An http server is accepted only when the administrator accepted the risk, and
// the acceptance is kept with the channel.
func TestNtfyHTTPNeedsTheExplicitAcceptance(t *testing.T) {
	c := ntfyChannel("http://ntfy.internal.test:8080")
	if err := c.Validate(); err == nil {
		t.Fatal("an http server was accepted without the acceptance")
	}
	c.Ntfy.AllowHTTP = true
	if err := c.Validate(); err != nil {
		t.Fatalf("an accepted http server was refused: %v", err)
	}
	for _, raw := range []string{"ftp://ntfy.example.test", "ntfy.example.test", "http://u:p@ntfy.example.test"} {
		if err := ValidateNtfyServerFor(raw, true); err == nil {
			t.Errorf("%q was accepted", raw)
		}
	}
	// The acceptance does not make an https address any less strict.
	if err := ValidateNtfyServerFor("https://ntfy.example.test/?auth=x", true); err == nil {
		t.Error("a query was accepted")
	}
}
