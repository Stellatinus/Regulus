package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/notify"
	"github.com/CodexCircle/Regulus/internal/storage"
)

func TestNotificationRelayAppAndNodeWithLimitsAndDrops(t *testing.T) {
	t.Parallel()
	db, err := storage.OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	store, err := notify.NewStore(db, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var received []string
	ntfySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		received = append(received, string(body))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer ntfySrv.Close()

	ch, err := store.Create(context.Background(), notify.Channel{
		Name:           "radarr-ntfy",
		Kind:           "ntfy",
		Enabled:        true,
		Language:       notify.LangEN,
		Events:         []string{notify.EventRelay},
		PluginSettings: map[string]any{"server": ntfySrv.URL, "allow_http": true},
		PluginSecrets:  map[string]string{"topic": "regulus-relay-test-topic-01"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	disp := notify.NewDispatcher(store, log, notify.WithPluginDeliverer(func(ctx context.Context, c notify.Channel, m notify.Message) error {
		t := m.Texts[notify.LangEN]
		body, _ := json.Marshal(map[string]any{
			"topic":   c.PluginSecrets["topic"],
			"title":   t.Subject,
			"message": t.Body,
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, ntfySrv.URL, bytes.NewReader(body))
		if err != nil {
			return err
		}
		resp, err := ntfySrv.Client().Do(req)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		return nil
	}))
	dctx, dcancel := context.WithCancel(context.Background())
	defer dcancel()
	go disp.Run(dctx)

	relay := NewNotificationRelay(disp)
	relay.RateLimit = 2
	relay.RateWindow = time.Minute
	relay.SourceChannels["app:node-1/radarr"] = []string{fmt.Sprint(ch.ID)}
	relay.SourceAllowed = func(sourceType, sourceID string) bool {
		return sourceID != "node-blocked"
	}

	var drops []string
	relay.OnDrop = func(_ context.Context, sourceType, sourceID, reason string, _ int) {
		drops = append(drops, sourceType+":"+sourceID+":"+reason)
	}

	// 1. App message reaches channel through the relay.
	res, err := relay.Publish(context.Background(), RelayRequest{
		SourceType: "app",
		SourceID:   "node-1/radarr",
		Title:      "Movie downloaded",
		Body:       "Ready to watch",
		Severity:   "info",
	})
	if err != nil || !res.Accepted {
		t.Fatalf("expected app notification accepted, got %+v err=%v", res, err)
	}

	// 2. Node message via AgentService notification relay.
	srv := newAgentServer(log)
	srv.notifyRelay = relay
	// Without mTLS identity, PublishNotification must refuse unauthenticated callers.
	if _, err := srv.PublishNotification(context.Background(), &agentv1.PublishNotificationRequest{Title: "x"}); err == nil {
		t.Fatal("expected unauthenticated PublishNotification to fail")
	}
	rpcResp := srv.publishNodeNotification(context.Background(), "node-2", &agentv1.PublishNotificationRequest{
		Title:    "SMART warning",
		Body:     "Disk sda temperature high",
		Severity: "warning",
	})
	if !rpcResp.GetAccepted() {
		t.Fatalf("expected node notification accepted, got %+v", rpcResp)
	}

	// Wait for async dispatcher delivery.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(received)
		mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	gotCount := len(received)
	mu.Unlock()
	if gotCount != 2 {
		t.Fatalf("expected 2 delivered messages at ntfy server, got %d", gotCount)
	}

	// 3. Rate limit drop is counted and audited.
	_, _ = relay.Publish(context.Background(), RelayRequest{SourceType: "app", SourceID: "node-1/radarr", Title: "2", Body: "ok"})
	resRate, err := relay.Publish(context.Background(), RelayRequest{SourceType: "app", SourceID: "node-1/radarr", Title: "3", Body: "dropped"})
	if err == nil || resRate.Accepted || resRate.Reason != "rate_limit" {
		t.Fatalf("expected rate_limit drop, got %+v err=%v", resRate, err)
	}

	// 4. Size limit drop is counted and audited.
	resSize, err := relay.Publish(context.Background(), RelayRequest{
		SourceType: "app",
		SourceID:   "node-1/other",
		Title:      "huge",
		Body:       strings.Repeat("x", maxRelayInputBytes+10),
	})
	if err == nil || resSize.Accepted || resSize.Reason != "size_limit" {
		t.Fatalf("expected size_limit drop, got %+v err=%v", resSize, err)
	}

	// 5. Permission denied drop is counted and audited.
	resDenied, err := relay.Publish(context.Background(), RelayRequest{
		SourceType: "node",
		SourceID:   "node-blocked",
		Title:      "nope",
		Body:       "denied",
	})
	if err == nil || resDenied.Accepted || resDenied.Reason != "denied" {
		t.Fatalf("expected denied drop, got %+v err=%v", resDenied, err)
	}

	st := relay.Stats()
	if st.Delivered != 3 || st.DroppedRate != 1 || st.DroppedSize != 1 || st.DroppedDenied != 1 {
		t.Fatalf("unexpected relay stats: %+v", st)
	}
	if len(drops) != 3 {
		t.Fatalf("expected 3 audited drops, got %v", drops)
	}
}

func TestNotificationRelayNeedsAChannelThatTakesIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := storage.OpenSQLite(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	store, err := notify.NewStore(db, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	add := func(name string, enabled bool, event string) string {
		t.Helper()
		ch, err := store.Create(ctx, notify.Channel{
			Name: name, Kind: "ntfy", Enabled: enabled, Language: notify.LangEN, Events: []string{event},
			PluginSettings: map[string]any{"server": "https://ntfy.example.org"},
			PluginSecrets:  map[string]string{"topic": "regulus-relay-test-topic-01"},
		}, "admin")
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(ch.ID)
	}
	off := add("off", false, notify.EventRelay)
	alertsOnly := add("alerts", true, notify.EventAlerts)

	disp := notify.NewDispatcher(store, slog.New(slog.NewTextHandler(io.Discard, nil))) // not run: nothing leaves the queue
	relay := NewNotificationRelay(disp)
	req := RelayRequest{SourceType: "node", SourceID: "node-1", Title: "t", Body: "b"}
	refused := func(reason string) {
		t.Helper()
		res, err := relay.Publish(ctx, req)
		if err == nil || res.Accepted || res.Reason != reason {
			t.Fatalf("want %s, got %+v err=%v", reason, res, err)
		}
	}
	refused("no_channel")
	// Naming a channel does not get past its switch or its kinds of event.
	relay.SourceChannels["node:node-1"] = []string{off, alertsOnly}
	refused("no_channel")
	delete(relay.SourceChannels, "node:node-1")

	// A source cannot fill the queue the hub's own alerts use.
	add("on", true, notify.EventRelay)
	relay.RateLimit = notify.QueueSize
	for range notify.QueueSize / 2 {
		if res, err := relay.Publish(ctx, req); err != nil {
			t.Fatalf("publish: %+v %v", res, err)
		}
	}
	refused("unavailable")
	if got := relay.Stats().DroppedUndone; got != 3 {
		t.Fatalf("dropped = %d, want 3", got)
	}
}

func TestNotificationRelayAuditsOncePerWindowAndForgetsIdleSources(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	relay := NewNotificationRelay(notify.NewDispatcher(nil, slog.New(slog.NewTextHandler(io.Discard, nil))))
	relay.Now = func() time.Time { return now }
	var audited []int
	relay.OnDrop = func(_ context.Context, _, _, _ string, dropped int) { audited = append(audited, dropped) }
	huge := RelayRequest{SourceType: "node", SourceID: "node-1", Title: "t", Category: strings.Repeat("c", maxRelayInputBytes+1)}
	for range 100 {
		_, _ = relay.Publish(context.Background(), huge)
	}
	now = now.Add(2 * time.Minute)
	_, _ = relay.Publish(context.Background(), huge)
	if len(audited) != 2 || audited[0] != 1 || audited[1] != 100 {
		t.Fatalf("audited = %v, want [1 100]", audited)
	}

	for i := range maxRelaySourceTracked {
		relay.allowRate(fmt.Sprint(i))
	}
	if relay.allowRate("newcomer") {
		t.Fatal("a newcomer over the cap was let in")
	}
	now = now.Add(2 * time.Minute)
	if !relay.allowRate("newcomer") {
		t.Fatal("idle sources still hold their places")
	}
}
