package notify

import (
	"context"
	"testing"
)

func TestChannelVerifiedLifecycle(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)

	ok, err := st.HasVerifiedExternalChannel(ctx)
	if err != nil || ok {
		t.Fatalf("expected no verified channel initially, got ok=%v err=%v", ok, err)
	}

	ch, err := st.Create(ctx, Channel{
		Name:     "ops-webhook",
		Kind:     KindWebhook,
		Enabled:  true,
		Events:   []string{EventAlerts},
		Language: LangEN,
		Webhook:  &WebhookConfig{URL: "https://hooks.example.com/1"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}

	if ok, err := st.HasVerifiedExternalChannel(ctx); err != nil || ok {
		t.Fatalf("untested channel must not satisfy guard: ok=%v err=%v", ok, err)
	}

	if _, err := st.MarkVerified(ctx, ch.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.HasVerifiedExternalChannel(ctx); err != nil || !ok {
		t.Fatalf("verified enabled channel should satisfy guard: ok=%v err=%v", ok, err)
	}

	got, err := st.Get(ctx, ch.ID)
	if err != nil || !got.Verified || got.VerifiedAt == "" {
		t.Fatalf("expected Verified=true, got %+v err=%v", got, err)
	}

	// Modifying the channel resets verification.
	got.Enabled = true
	got.Name = "ops-webhook-2"
	if err := st.Update(ctx, got, "admin"); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.HasVerifiedExternalChannel(ctx); err != nil || ok {
		t.Fatalf("updated channel must require re-verification: ok=%v err=%v", ok, err)
	}
}
