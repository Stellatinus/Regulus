package hub

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/update"
)

// FetchTufMetadata relays the hub's cached Sigstore TUF metadata files over the
// mTLS agent connection so offline agents can verify root rotations against
// their embedded TUF root (#363, decision 0214).
func (s *agentServer) FetchTufMetadata(ctx context.Context, _ *agentv1.FetchTufMetadataRequest) (*agentv1.FetchTufMetadataResponse, error) {
	if _, ok := identityFrom(ctx); !ok {
		return nil, status.Error(codes.Unauthenticated, "agent identity required")
	}
	if s.tufDir == "" {
		return &agentv1.FetchTufMetadataResponse{}, nil
	}
	files, err := update.CollectTufMetadata(s.tufDir)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "read tuf metadata: %v", err)
	}
	out := make([]*agentv1.TufMetadataFile, 0, len(files))
	for _, f := range files {
		out = append(out, &agentv1.TufMetadataFile{
			Path: f.Path,
			Data: f.Data,
		})
	}
	return &agentv1.FetchTufMetadataResponse{Files: out}, nil
}
