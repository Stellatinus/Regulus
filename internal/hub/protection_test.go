package hub

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/protocol"
	"github.com/CodexCircle/Regulus/internal/storage"
)

func protectionServer(t *testing.T) *agentServer {
	t.Helper()
	db, err := storage.OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	srv := newAgentServer(slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv.protection = newProtectionStore(db)
	return srv
}

func connectProtection(srv *agentServer, id string) *session {
	return srv.register(id, &agentv1.Hello{ProtocolVersion: protocol.MinSupported, AgentVersion: "1.0.0"}, protocol.MinSupported, "", false)
}

func TestProtectionStoreAndEventBroadcast(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := protectionServer(t)
	sess := connectProtection(srv, "node-1")
	defer srv.unregister(sess)

	sub, unsub := srv.events.subscribe()
	defer unsub()

	states := []*agentv1.ManagerState{
		{Manager: "malware", State: "absent"},
		{Manager: "intrusion", Backend: "fail2ban", Version: "1.0.2", State: "active", ObservationJson: `{"jails":["sshd"],"current_bans":3}`},
	}
	srv.noteManagers(sess, states, time.Now())

	var raw []byte
	select {
	case raw = <-sub:
	case <-time.After(time.Second):
		t.Fatal("expected protection.changed event")
	}
	var got protectionChangedEvent
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Type != "protection.changed" || got.ID != "node-1" || len(got.Managers) != 2 {
		t.Fatalf("unexpected event: %+v", got)
	}
	if strings.Contains(string(raw), "sshd") {
		t.Fatalf("the event carries observation data: %s", raw)
	}

	// An identical repeat must not publish again.
	srv.noteManagers(sess, states, time.Now())
	select {
	case raw := <-sub:
		t.Fatalf("unexpected duplicate event: %s", raw)
	case <-time.After(30 * time.Millisecond):
	}

	stored, err := srv.protection.Get(ctx, "node-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 2 || stored[0].Backend != "fail2ban" || stored[0].ObservationJSON != `{"jails":["sshd"],"current_bans":3}` {
		t.Fatalf("stored = %+v", stored)
	}

	// Another manager in place of the two: the old rows go (bounded rows).
	srv.noteManagers(sess, []*agentv1.ManagerState{{Manager: "other", State: "active"}}, time.Now())
	if stored, _ = srv.protection.Get(ctx, "node-1"); len(stored) != 1 || stored[0].Manager != "other" {
		t.Fatalf("stored after replace = %+v", stored)
	}
}

// An agent that reconnects without sending managers (an older release, or
// detection turned off) is "not reported", not what it said before (UPD-2).
func TestAgentWithoutManagersIsNotReported(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := protectionServer(t)
	sess := connectProtection(srv, "node-1")
	srv.noteManagers(sess, []*agentv1.ManagerState{{Manager: "malware", State: "absent"}}, time.Now())
	srv.unregister(sess)
	if got, err := srv.protection.Get(ctx, "node-1"); err != nil || len(got) != 1 {
		t.Fatalf("an offline server keeps its last states: %+v, %v", got, err)
	}

	sess = connectProtection(srv, "node-1")
	defer srv.unregister(sess)
	srv.noteManagers(sess, nil, time.Now())
	if got, err := srv.protection.Get(ctx, "node-1"); err != nil || len(got) != 0 {
		t.Fatalf("states = %+v, %v", got, err)
	}
}

func TestSanitizeManagerStatesBounds(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", maxManagerName+1)
	in := []*agentv1.ManagerState{
		{Manager: "a", State: "active", ObservationJson: "not json"},
		{Manager: "a", State: "absent"},
		{Manager: long},
		{Manager: "b", Backend: long},
		{Manager: "c", ObservationJson: `"` + strings.Repeat("y", maxManagerObsBytes) + `"`},
		{Manager: ""},
	}
	out, truncated := sanitizeManagerStates(in)
	if !truncated || len(out) != 2 || out[0].ObservationJSON != "" || out[1].ObservationJSON != "" {
		t.Fatalf("out = %+v, truncated = %v", out, truncated)
	}
	many := make([]*agentv1.ManagerState, maxReportedManagers+5)
	for i := range many {
		many[i] = &agentv1.ManagerState{Manager: strings.Repeat("m", i+1)}
	}
	if out, truncated = sanitizeManagerStates(many); !truncated || len(out) != maxReportedManagers {
		t.Fatalf("%d managers, truncated = %v", len(out), truncated)
	}
}

func TestConfirmedBackendsStoredInHub(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := protectionServer(t)
	if err := srv.protection.SetConfirmedBackend(ctx, "node-1", "firewall", "nftables", time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := srv.protection.ConfirmedBackends(ctx, "node-1")
	if err != nil {
		t.Fatal(err)
	}
	if got["firewall"] != "nftables" {
		t.Fatalf("ConfirmedBackends = %+v, want firewall=nftables", got)
	}
	// Updating overwrites cleanly.
	if err := srv.protection.SetConfirmedBackend(ctx, "node-1", "firewall", "ufw", time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err = srv.protection.ConfirmedBackends(ctx, "node-1")
	if err != nil || got["firewall"] != "ufw" {
		t.Fatalf("ConfirmedBackends after update = %+v err=%v", got, err)
	}
}
