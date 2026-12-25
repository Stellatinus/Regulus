package hub

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/protocol"
	"github.com/CodexCircle/Regulus/internal/storage"
)

func TestProtectionStoreAndEventBroadcast(t *testing.T) {
	db, err := storage.OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	srv := newAgentServer(slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv.protection = newProtectionStore(db, "sqlite")
	sess := srv.register("node-1", &agentv1.Hello{
		ProtocolVersion: protocol.MinSupported,
		AgentVersion:    "1.0.0",
	}, protocol.MinSupported, "", false)
	defer srv.unregister(sess)

	sub, unsub := srv.events.subscribe()
	defer unsub()

	now := time.Now().UTC()
	states := []*agentv1.ManagerState{
		{
			Manager:         "intrusion",
			Backend:         "fail2ban",
			Version:         "1.0.2",
			State:           "active",
			ObservationJson: `{"jails":["sshd"],"current_bans":3}`,
		},
		{
			Manager: "malware",
			State:   "absent",
		},
	}

	srv.noteManagers(sess, states, now)

	// Verify protection.changed was published.
	var got protectionChangedEvent
	select {
	case raw := <-sub:
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("expected protection.changed event")
	}
	if got.Type != "protection.changed" || got.ID != "node-1" || len(got.Managers) != 2 {
		t.Fatalf("unexpected event: %+v", got)
	}

	// Identical repeat must not re-publish.
	srv.noteManagers(sess, states, now.Add(time.Second))
	select {
	case raw := <-sub:
		t.Fatalf("unexpected duplicate event: %s", string(raw))
	case <-time.After(30 * time.Millisecond):
	}

	// Verify persisted in protection_states table.
	var backend, obs string
	if err := db.QueryRow(`SELECT backend, observation_json FROM protection_states WHERE node_id = ? AND manager = ?`, "node-1", "intrusion").Scan(&backend, &obs); err != nil {
		t.Fatal(err)
	}
	if backend != "fail2ban" || obs != `{"jails":["sshd"],"current_bans":3}` {
		t.Fatalf("persisted row = %q %q", backend, obs)
	}
}

func TestOlderAgentWithoutManagersStillConnects(t *testing.T) {
	db, err := storage.OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	srv := newAgentServer(slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv.protection = newProtectionStore(db, "sqlite")
	sess := srv.register("old-node", &agentv1.Hello{
		ProtocolVersion: protocol.MinSupported,
		AgentVersion:    "0.8.0",
	}, protocol.MinSupported, "", false)
	defer srv.unregister(sess)

	// Heartbeat with empty Managers (older agent) is a clean no-op.
	srv.noteManagers(sess, nil, time.Now().UTC())
	if got := srv.protection.Get("old-node"); len(got) != 0 {
		t.Fatalf("expected nil protection state for older agent, got %+v", got)
	}
}
