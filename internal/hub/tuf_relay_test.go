package hub

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

func TestFetchTufMetadataRPC(t *testing.T) {
	active := startRemoteHub(t)
	creds := enrollNew(t, active, "offline-agent")

	tufDir := filepath.Join(active.cfg.DataDir, "tuf")
	if err := os.MkdirAll(filepath.Join(tufDir, "targets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tufDir, "1.root.json"), []byte(`{"signed":{"version":1}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tufDir, "targets", "trusted_root.json"), []byte(`{"mediaType":"test"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	conn, err := creds.Dial(active.AgentAddr())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer func() { _ = conn.Close() }()

	resp, err := agentv1.NewAgentServiceClient(conn).FetchTufMetadata(context.Background(), &agentv1.FetchTufMetadataRequest{})
	if err != nil {
		t.Fatalf("FetchTufMetadata: %v", err)
	}
	if len(resp.GetFiles()) != 2 {
		t.Fatalf("expected 2 TUF files, got %d", len(resp.GetFiles()))
	}
}
