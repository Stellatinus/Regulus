package hub

import (
	"context"
	"os"
	"testing"

	"google.golang.org/protobuf/proto"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/update"
	"github.com/CodexCircle/Regulus/internal/update/tuftest"
)

type staticRelay []update.TufFile

func (s staticRelay) Files(context.Context) ([]update.TufFile, error) { return s, nil }

// fetchOverRPC asks the hub as an enrolled agent does, over mTLS.
func fetchOverRPC(t *testing.T, relay tufRelay) []update.TufFile {
	t.Helper()
	h := startRemoteHub(t)
	h.agents.tuf = relay
	conn, err := enrollNew(t, h, "offline-agent").Dial(h.AgentAddr())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	resp, err := agentv1.NewAgentServiceClient(conn).FetchTufMetadata(context.Background(), &agentv1.FetchTufMetadataRequest{})
	if err != nil {
		t.Fatalf("FetchTufMetadata: %v", err)
	}
	var out []update.TufFile
	for _, f := range resp.GetFiles() {
		out = append(out, update.TufFile{Path: f.GetPath(), Data: f.GetData()})
	}
	return out
}

func testTrustedRoot(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("../update/trusted_root.json")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Upstream repository, hub mirror, RPC, agent: across a root rotation.
func TestFetchTufMetadataAcrossARootRotation(t *testing.T) {
	t.Parallel()
	repo := tuftest.New(t, testTrustedRoot(t), false)
	files := fetchOverRPC(t, &update.TufMirror{Upstream: repo, BaseURL: tuftest.BaseURL, Root: repo.Root1, Floor: 1})
	tr, err := update.VerifyRelayedTrustedRoot(context.Background(), repo.Root1, files, t.TempDir())
	if err != nil || tr == nil {
		t.Fatalf("the agent refused what the hub relayed: %v", err)
	}
}

// A compromised hub relays a chain that does not start at the agent's root.
func TestFetchTufMetadataForgedChainIsRefusedByTheAgent(t *testing.T) {
	t.Parallel()
	repo := tuftest.New(t, testTrustedRoot(t), true)
	var forged staticRelay
	for name, data := range repo.Files {
		forged = append(forged, update.TufFile{Path: name, Data: data})
	}
	files := fetchOverRPC(t, forged)
	if len(files) == 0 {
		t.Fatal("nothing relayed")
	}
	if _, err := update.VerifyRelayedTrustedRoot(context.Background(), repo.Root1, files, ""); err == nil {
		t.Fatal("the agent accepted a forged chain")
	}
}

// The largest answer the bounds allow fits in gRPC's default receive limit.
func TestTufRelayBoundsFitAGRPCMessage(t *testing.T) {
	t.Parallel()
	resp := &agentv1.FetchTufMetadataResponse{}
	for range update.MaxTufFiles {
		resp.Files = append(resp.Files, &agentv1.TufMetadataFile{
			Path: "targets/" + string(make([]byte, 200)),
			Data: make([]byte, update.MaxTufTotalBytes/update.MaxTufFiles),
		})
	}
	const grpcDefault = 4 << 20
	if n := proto.Size(resp); n > grpcDefault-(256<<10) {
		t.Fatalf("worst case is %d bytes, too close to %d", n, grpcDefault)
	}
}
