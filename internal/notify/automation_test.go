package notify

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestAChannelCanTakeAutomationsButOnlyKnownEvents(t *testing.T) {
	c := webhookChannel("https://hook.example.test/x")
	c.Events = []string{EventAlerts, EventAutomations}
	if err := c.Validate(); err != nil {
		t.Fatalf("automations refused: %v", err)
	}
	c.Events = []string{"nonsense"}
	if err := c.Validate(); err == nil {
		t.Fatal("an unknown kind of event was accepted")
	}
}

func TestAChannelThatTakesAutomationsGetsTheNotifyMessageAndOneThatDoesNotGetsNone(t *testing.T) {
	store := newStore(t)
	yes, no := newReceiver(t, "a-signing-secret-long-enough"), newReceiver(t, "a-signing-secret-long-enough")
	mk := func(name, url string, events ...string) {
		c := webhookChannel(url)
		c.Name, c.Events = name, events
		if _, err := store.Create(t.Context(), c, "test"); err != nil {
			t.Fatal(err)
		}
	}
	mk("yes", yes.URL, EventAlerts, EventAutomations)
	// A channel made before the kind existed: it takes alerts only (UPD-2).
	mk("old", no.URL, EventAlerts)
	d := NewDispatcher(store, quiet(), WithHTTPClient(yes.Client()))
	run(t, d)
	d.SendAutomation("backup check", "Backup of nas01 is late")
	eventually(t, "the channel that takes automations", func() bool { return yes.received() == 1 })
	time.Sleep(50 * time.Millisecond)
	if no.received() != 0 {
		t.Errorf("a channel that does not take automations got %d messages", no.received())
	}
	body := string(yes.bodies[0])
	for _, want := range []string{`"event":"automations"`, `"kind":"automation.notify"`, "Backup of nas01 is late", "backup check"} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %s: %s", want, body)
		}
	}
}

func TestAnAutomationMessageHasBothLanguagesAndTheDetail(t *testing.T) {
	m := AutomationMessage("night job", "All done")
	if m.Event != EventAutomations {
		t.Fatalf("event = %q", m.Event)
	}
	if !strings.Contains(m.Texts[LangEN].Body, "All done") || !strings.Contains(m.Texts[LangIT].Body, "All done") {
		t.Errorf("detail missing: %+v", m.Texts)
	}
	if !strings.Contains(m.Texts[LangIT].Subject, "Automazione") || !strings.Contains(m.Texts[LangEN].Subject, "Automation") {
		t.Errorf("subjects: %+v", m.Texts)
	}
}

func TestAMinimalNtfyChannelShowsNoDetailOfAnAutomation(t *testing.T) {
	n := NtfyConfig{Server: "https://ntfy.example.test", Topic: testTopic, Minimal: true}
	for _, lang := range []string{LangEN, LangIT} {
		got := ntfyBody(n, lang, AutomationMessage("secret-name", "secret-detail"))
		if strings.Contains(got.Title+got.Message, "secret") {
			t.Errorf("%s: a minimal message carries detail: %+v", lang, got)
		}
	}
}

func TestAFailedAutomationDeliveryDoesNotPutTheDetailInTheLog(t *testing.T) {
	store := newStore(t)
	c := webhookChannel("https://127.0.0.1:1/x")
	c.Events = []string{EventAutomations}
	if _, err := store.Create(t.Context(), c, "test"); err != nil {
		t.Fatal(err)
	}
	var logs strings.Builder
	failed := make(chan Failure, 1)
	d := NewDispatcher(store, slog.New(slog.NewTextHandler(&logs, nil)), WithRetryDelays(), OnFailure(func(f Failure) { failed <- f }))
	run(t, d)
	d.SendAutomation("job", "TOPSECRETDETAIL")
	select {
	case <-failed:
	case <-time.After(5 * time.Second):
		t.Fatal("no failure reported")
	}
	if strings.Contains(logs.String(), "TOPSECRETDETAIL") {
		t.Errorf("the detail is in the log: %s", logs.String())
	}
}
