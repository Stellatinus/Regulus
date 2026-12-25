package hub

import (
	"context"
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
		Name:     "radarr-ntfy",
		Kind:     notify.KindNtfy,
		Enabled:  true,
		Language: notify.LangEN,
		Events:   []string{notify.EventRelay},
		Ntfy:     &notify.NtfyConfig{Server: ntfySrv.URL, Topic: "regulus-relay-test-topic-01", AllowHTTP: true},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	disp := notify.NewDispatcher(store, log)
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
	relay.OnDrop = func(_ context.Context, sourceType, sourceID, reason string) {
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
