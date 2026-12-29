package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/CodexCircle/Regulus/internal/apps"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

// appAPIFixture is an app API with one token, called from loopback.
type appAPIFixture struct {
	t      *testing.T
	tokens *apps.TokenStore
	state  *appAPIState
	h      http.Handler
	tok    string
}

func newAppAPIFixture(t *testing.T) *appAPIFixture {
	t.Helper()
	db := storagetest.Open(t, t.TempDir())
	f := &appAPIFixture{t: t, tokens: apps.NewTokenStore(db, db), state: newAppAPIState()}
	f.tokens.OnChange(f.state.purge)
	tok, err := f.tokens.Issue(context.Background(), "ntfy", "node-a")
	if err != nil {
		t.Fatal(err)
	}
	f.tok = tok
	f.h = NewHandler(Deps{AppTokenVerifier: f.tokens, AppAPI: f.state})
	return f
}

func (f *appAPIFixture) post(endpoint, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/api/app/v1/"+endpoint, bytes.NewBufferString(body))
	r.Header.Set("Authorization", "Bearer "+f.tok)
	r.RemoteAddr = "127.0.0.1:1234"
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

func TestRelayAppCallRefusesTheTokenOfAnotherNode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := startRemoteHub(t)
	mine := enrollNew(t, h, "mine")
	other := enrollNew(t, h, "other")
	tok, err := h.appTokens.Issue(ctx, "radarr", other.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := mine.Dial(h.AgentAddr())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	resp, err := agentv1.NewAgentServiceClient(conn).RelayAppCall(ctx, &agentv1.AppRelayRequest{
		Endpoint: "health", BearerToken: tok, Body: []byte(`{"status":"ok"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.GetStatusCode() != http.StatusUnauthorized {
		t.Fatalf("relayed status = %d, want 401", resp.GetStatusCode())
	}
	if _, ok := h.appAPI.Health("radarr", other.AgentID); ok {
		t.Fatal("a refused call must record nothing")
	}
}

func TestAppTokensGoWithTheNode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := startRemoteHub(t)
	creds := enrollNew(t, h, "web")
	if _, err := h.appTokens.Issue(ctx, "radarr", creds.AgentID); err != nil {
		t.Fatal(err)
	}
	id := apps.AppIdentity{AppID: "radarr", NodeID: creds.AgentID}
	if _, ok := h.appAPI.recordHealth(id, "ok", ""); !ok {
		t.Fatal("recordHealth")
	}
	if err := h.RevokeAgent(ctx, "admin", creds.AgentID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := h.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM app_tokens`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("tokens left after revoke: %d, %v", n, err)
	}
	if _, ok := h.appAPI.Health("radarr", creds.AgentID); ok {
		t.Fatal("the health of a revoked node must be forgotten")
	}
	// A token that exists anyway for a revoked node is refused.
	tok, err := h.appTokens.Issue(ctx, "radarr", creds.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := h.appTokens.Verify(ctx, tok); ok {
		t.Fatal("the token of a revoked node must be refused")
	}
	if err := h.ForgetAgent(ctx, "admin", creds.AgentID, "web"); err != nil {
		t.Fatal(err)
	}
	if err := h.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM app_tokens`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("tokens left after forget: %d, %v", n, err)
	}
}

func TestAppAPIRefusesPlainHTTPFromOutside(t *testing.T) {
	t.Parallel()
	f := newAppAPIFixture(t)
	call := func(target, remote string) int {
		r := httptest.NewRequest(http.MethodPost, target, strings.NewReader(`{"status":"ok"}`))
		r.Header.Set("Authorization", "Bearer "+f.tok)
		r.Header.Set("X-Forwarded-Proto", "https") // from anyone: not believed
		r.RemoteAddr = remote
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		return w.Code
	}
	if c := call("http://hub/api/app/v1/health", "192.0.2.7:1000"); c != http.StatusForbidden {
		t.Errorf("plain HTTP from outside = %d, want 403", c)
	}
	if c := call("https://hub/api/app/v1/health", "192.0.2.7:1000"); c != http.StatusOK {
		t.Errorf("HTTPS from outside = %d, want 200", c)
	}
	if c := call("http://hub/api/app/v1/health", "[::1]:1000"); c != http.StatusOK {
		t.Errorf("loopback = %d, want 200", c)
	}
}

func TestAppAPINotificationWithoutSinkIsNotAccepted(t *testing.T) {
	t.Parallel()
	f := newAppAPIFixture(t)
	w := f.post("notifications", `{"title":"a","body":"b"}`)
	if w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "accepted") {
		t.Fatalf("no sink = %d %q, want 503", w.Code, w.Body.String())
	}
}

func TestAppAPIBounds(t *testing.T) {
	t.Parallel()
	f := newAppAPIFixture(t)
	var got []AppNotification
	f.state.onNotify = func(_ context.Context, n AppNotification) error { got = append(got, n); return nil }
	id := apps.AppIdentity{AppID: "ntfy", NodeID: "node-a"}
	long := strings.Repeat("é", 1500) // 3000 bytes, two per rune

	truncated := func(w *httptest.ResponseRecorder) bool {
		t.Helper()
		var out struct {
			Truncated bool `json:"truncated"`
		}
		if w.Code != http.StatusOK {
			t.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Truncated
	}
	check := func(name, v string, limit int) {
		t.Helper()
		if len(v) > limit || !utf8.ValidString(v) || strings.ContainsRune(v, utf8.RuneError) {
			t.Errorf("%s: %d bytes (limit %d), valid=%v", name, len(v), limit, utf8.ValidString(v))
		}
	}

	if !truncated(f.post("health", `{"status":"ok","message":`+jsonString("a"+long)+`}`)) {
		t.Error("health: truncation not said")
	}
	rep, _ := f.state.Health("ntfy", "node-a")
	check("health message", rep.Message, appMaxHealthMessage)

	if !truncated(f.post("events", `{"kind":"k","message":`+jsonString("a"+long)+`}`)) {
		t.Error("event: truncation not said")
	}
	check("event message", f.state.events[id].items[0].Message, appMaxEventMessage)
	if w := f.post("events", `{"kind":`+jsonString(strings.Repeat("k", appMaxKind+1))+`}`); w.Code != http.StatusBadRequest {
		t.Errorf("long kind = %d, want 400", w.Code)
	}

	if !truncated(f.post("notifications", `{"title":`+jsonString("a"+long[:600])+`,"body":`+jsonString("a"+long)+`}`)) {
		t.Error("notification: truncation not said")
	}
	check("title", got[0].Title, appMaxTitle)
	check("body", got[0].Body, appMaxNotifyBody)
	if w := f.post("notifications", `{"title":"a","body":"b","severity":"panic"}`); w.Code != http.StatusBadRequest {
		t.Errorf("unknown severity = %d, want 400", w.Code)
	}

	w := f.post("logs", `{"lines":[`+jsonString("a"+long)+`]}`)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"truncated_lines":1`) {
		t.Fatalf("logs = %d %s", w.Code, w.Body.String())
	}
	check("log line", f.state.logs[id].items[0], appMaxLogLine)

	// The stored bytes of one app are bounded, logs and events alike, and the
	// answer says what was discarded.
	line := jsonString(strings.Repeat("x", appMaxLogLine))
	said := false
	for i := 0; i < 8; i++ {
		w = f.post("logs", `{"lines":[`+strings.TrimSuffix(strings.Repeat(line+",", 14), ",")+`]}`)
		if w.Code != http.StatusOK {
			t.Fatalf("logs %d: %s", i, w.Body.String())
		}
		said = said || !strings.Contains(w.Body.String(), `"discarded":0`)
	}
	if !said {
		t.Error("discarded lines not said")
	}
	total := 0
	for _, l := range f.state.logs[id].items {
		total += len(l)
	}
	if total > appMaxStoredLogBytes {
		t.Errorf("stored log bytes = %d", total)
	}
	f.state.now = func() time.Time { return time.Now().Add(time.Hour) } // a fresh rate window
	for i := 0; i < 50; i++ {
		f.post("events", `{"kind":"k`+strconv.Itoa(i)+`","message":`+jsonString(long)+`}`)
	}
	f.state.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	for i := 0; i < 50; i++ {
		f.post("events", `{"kind":"k","message":`+jsonString(long)+`}`)
	}
	total = 0
	for _, e := range f.state.events[id].items {
		total += len(e.Kind) + len(e.Message)
	}
	if total > appMaxStoredEventBytes {
		t.Errorf("stored event bytes = %d", total)
	}
}

func TestAppAPIStateIsPurgedAndIdleRatesExpire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAppAPIFixture(t)
	id := apps.AppIdentity{AppID: "ntfy", NodeID: "node-a"}
	fill := func() {
		t.Helper()
		for ep, body := range map[string]string{"health": `{"status":"ok"}`, "logs": `{"lines":["a"]}`, "events": `{"kind":"k"}`} {
			if w := f.post(ep, body); w.Code != http.StatusOK {
				t.Fatalf("%s = %d", ep, w.Code)
			}
		}
	}
	empty := func(when string) {
		t.Helper()
		s := f.state
		if len(s.health)+len(s.logs)+len(s.events)+len(s.rates) != 0 {
			t.Errorf("after %s: health=%d logs=%d events=%d rates=%d", when, len(s.health), len(s.logs), len(s.events), len(s.rates))
		}
	}
	fill()
	if err := f.tokens.Revoke(ctx, id.AppID, id.NodeID); err != nil {
		t.Fatal(err)
	}
	empty("revoke")
	var err error
	if f.tok, err = f.tokens.Issue(ctx, id.AppID, id.NodeID); err != nil {
		t.Fatal(err)
	}
	fill()
	if f.tok, err = f.tokens.Issue(ctx, id.AppID, id.NodeID); err != nil {
		t.Fatal(err)
	}
	empty("issue")

	// A full rate table makes room once its entries are idle.
	start := time.Now()
	f.state.now = func() time.Time { return start }
	for i := 0; i < appAPIMaxTrackedApps; i++ {
		if !f.state.checkRate(apps.AppIdentity{AppID: strconv.Itoa(i), NodeID: "n"}) {
			t.Fatal("rate")
		}
	}
	if f.state.checkRate(id) {
		t.Fatal("a newcomer over the cap must be refused")
	}
	f.state.now = func() time.Time { return start.Add(2 * appAPIRateWindow) }
	if !f.state.checkRate(id) || len(f.state.rates) != 1 {
		t.Fatalf("idle entries not expired: %d", len(f.state.rates))
	}
}
