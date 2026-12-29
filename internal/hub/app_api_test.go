package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CodexCircle/Regulus/internal/apps"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

func TestAppAPITokenHealthLogsNotificationsEventsAndRelay(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := storagetest.Open(t, t.TempDir())
	tokens := apps.NewTokenStore(db, db)
	state := newAppAPIState()
	var notified []AppNotification
	state.onNotify = func(_ context.Context, n AppNotification) error {
		notified = append(notified, n)
		return nil
	}

	tok, err := tokens.Issue(ctx, "ntfy", "node-a")
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	// Token is stored hashed, never in plaintext.
	var storedHash string
	if err := db.QueryRowContext(ctx, `SELECT token_hash FROM app_tokens WHERE app_id = 'ntfy' AND node_id = 'node-a'`).Scan(&storedHash); err != nil {
		t.Fatalf("query token_hash: %v", err)
	}
	if storedHash == tok || strings.Contains(storedHash, "rgl_app_") {
		t.Fatal("token must be stored hashed, never plaintext")
	}

	// Read-only credential files written with strict modes.
	credDir := filepath.Join(t.TempDir(), "creds")
	if err := apps.WriteAppCredentialsFiles(credDir, tok, []byte("CA-PEM")); err != nil {
		t.Fatalf("WriteAppCredentialsFiles: %v", err)
	}
	if fi, err := os.Stat(filepath.Join(credDir, "token")); err != nil || fi.Mode().Perm() != 0o400 {
		t.Fatalf("expected 0400 token file, got %v err=%v", fi.Mode().Perm(), err)
	}

	h := NewHandler(Deps{AppTokenVerifier: tokens, AppAPI: state})

	// 1. Wrong token is refused with 401.
	req := httptest.NewRequest(http.MethodPost, "/api/app/v1/health", bytes.NewBufferString(`{"status":"ok"}`))
	req.Header.Set("Authorization", "Bearer wrong")
	req.RemoteAddr = "127.0.0.1:1234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong token, got %d", rec.Code)
	}

	// 2. Valid token reports health, logs, notifications, and events.
	post := func(path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
		r.Header.Set("Authorization", "Bearer "+tok)
		r.Header.Set("Content-Type", "application/json")
		r.RemoteAddr = "127.0.0.1:1234"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := post("/api/app/v1/health", `{"status":"ok","message":"ready"}`); w.Code != http.StatusOK {
		t.Fatalf("health = %d: %s", w.Code, w.Body.String())
	}
	if rep, ok := state.Health("ntfy", "node-a"); !ok || rep.Status != "ok" {
		t.Fatalf("unexpected health state: ok=%v rep=%+v", ok, rep)
	}
	if w := post("/api/app/v1/logs", `{"lines":["started","listening"]}`); w.Code != http.StatusOK {
		t.Fatalf("logs = %d: %s", w.Code, w.Body.String())
	}
	if w := post("/api/app/v1/notifications", `{"title":"Disk","body":"Full","severity":"warning"}`); w.Code != http.StatusOK {
		t.Fatalf("notifications = %d: %s", w.Code, w.Body.String())
	}
	if len(notified) != 1 || notified[0].AppID != "ntfy" {
		t.Fatalf("unexpected notifications: %+v", notified)
	}
	if w := post("/api/app/v1/events", `{"kind":"backup_done","message":"ok"}`); w.Code != http.StatusOK {
		t.Fatalf("events = %d: %s", w.Code, w.Body.String())
	}

	// 3. Revoked token is refused.
	if err := tokens.Revoke(ctx, "ntfy", "node-a"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if w := post("/api/app/v1/health", `{"status":"ok"}`); w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after revoke, got %d", w.Code)
	}

	// 4. Remote node agent relays App API call over mTLS.
	active := startRemoteHub(t)
	creds := enrollNew(t, active, "remote-node")
	remoteTok, err := active.appTokens.Issue(ctx, "radarr", creds.AgentID)
	if err != nil {
		t.Fatalf("Issue remote token: %v", err)
	}
	conn, err := creds.Dial(active.AgentAddr())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer func() { _ = conn.Close() }()
	resp, err := agentv1.NewAgentServiceClient(conn).RelayAppCall(ctx, &agentv1.AppRelayRequest{
		Endpoint:    "health",
		BearerToken: remoteTok,
		Body:        []byte(`{"status":"degraded","message":"slow"}`),
	})
	if err != nil {
		t.Fatalf("RelayAppCall: %v", err)
	}
	if resp.GetStatusCode() != http.StatusOK {
		t.Fatalf("relayed status = %d: %s", resp.GetStatusCode(), string(resp.GetBody()))
	}
	if rep, ok := active.appAPI.Health("radarr", creds.AgentID); !ok || rep.Status != "degraded" {
		t.Fatalf("unexpected relayed health: ok=%v rep=%+v", ok, rep)
	}

	// Decode check for JSON response.
	var decoded AppHealthReport
	if err := json.Unmarshal(resp.GetBody(), &decoded); err != nil || decoded.Status != "degraded" {
		t.Fatalf("decode relayed body: %v %+v", err, decoded)
	}
}
