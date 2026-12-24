package hub

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/update"
)

// tufRelay gives the Sigstore TUF files the hub relays (update.TufMirror).
type tufRelay interface {
	Files(ctx context.Context) ([]update.TufFile, error)
}

// FetchTufMetadata relays the Sigstore TUF metadata the hub fetched over the
// mTLS agent connection, so offline agents can verify root rotations against
// their embedded TUF root (#363, decision 0214). A hub that cannot fetch it
// answers with nothing, and the agent uses its embedded snapshot.
func (s *agentServer) FetchTufMetadata(ctx context.Context, _ *agentv1.FetchTufMetadataRequest) (*agentv1.FetchTufMetadataResponse, error) {
	id, ok := identityFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "agent identity required")
	}
	out := &agentv1.FetchTufMetadataResponse{}
	if s.tuf == nil {
		return out, nil
	}
	files, err := s.tuf.Files(ctx)
	if err != nil {
		s.log.Warn("no Sigstore TUF metadata to relay to the agent", "agent", id.ID, "err", err)
		return out, nil
	}
	for _, f := range files {
		out.Files = append(out.Files, &agentv1.TufMetadataFile{Path: f.Path, Data: f.Data})
	}
	return out, nil
}
