package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTelegramProviderSendReceiveAndRedaction(t *testing.T) {
	const secretToken = "123456:ABC-DEF-SECRET-TOKEN"
	var sentText atomic.Value
	var pollCount atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bot" + secretToken + "/sendMessage":
			var body struct {
				ChatID string `json:"chat_id"`
				Text   string `json:"text"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			sentText.Store(body.ChatID + ":" + body.Text)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/bot" + secretToken + "/getUpdates":
			n := pollCount.Add(1)
			w.Header().Set("Content-Type", "application/json")
			if n == 1 {
				_, _ = w.Write([]byte(`{"ok":true,"result":[{"update_id":10,"message":{"from":{"id":987654321},"chat":{"id":987654321},"text":"status"}}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ch := Channel{
		Name:     "tg",
		Kind:     KindTelegram,
		Enabled:  true,
		Events:   []string{EventFailover},
		Language: LangEN,
		Telegram: &TelegramConfig{
			BaseURL:  srv.URL,
			ChatID:   "987654321",
			BotToken: secretToken,
		},
	}
	if err := ch.Validate(); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}

	p := ch.Provider(srv.Client(), nil, time.Now)
	if p == nil {
		t.Fatal("Provider returned nil")
	}
	if !p.Health(t.Context()).OK {
		t.Fatalf("Health = %+v, want OK", p.Health(t.Context()))
	}
	msg := Message{
		Event: EventFailover,
		Texts: map[string]Text{LangEN: {Subject: "Failover", Body: "Hub switched"}},
	}
	if err := p.Send(t.Context(), msg, LangEN); err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if got, _ := sentText.Load().(string); got != "987654321:Failover\nHub switched" {
		t.Fatalf("sent = %q", got)
	}

	recv, ok := p.(Receiver)
	if !ok {
		t.Fatal("telegramProvider must implement Receiver")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	cmds, err := recv.Receive(ctx)
	if err != nil {
		t.Fatalf("Receive failed: %v", err)
	}
	select {
	case cmd := <-cmds:
		if cmd.SenderID != "987654321" || cmd.Text != "status" {
			t.Fatalf("unexpected command: %+v", cmd)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for incoming Telegram command")
	}

	// Token must never leak in error strings or Health().LastError (SEC-6).
	bad := newTelegramProvider(TelegramConfig{BaseURL: "http://127.0.0.1:1", ChatID: "1", BotToken: secretToken}, srv.Client(), time.Now)
	err = bad.Send(t.Context(), msg, LangEN)
	if err == nil {
		t.Fatal("expected error for unreachable server")
	}
	if strings.Contains(err.Error(), secretToken) || strings.Contains(bad.Health(t.Context()).LastError, secretToken) {
		t.Fatalf("bot token leaked in error/health: %v / %v", err, bad.Health(t.Context()).LastError)
	}
}
