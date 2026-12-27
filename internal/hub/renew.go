package hub

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/CodexCircle/Regulus/internal/fleet"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// RenewCertificate gives the calling agent a new client certificate before the
// one it holds ends (#128). The interceptor has already checked the caller's
// certificate against the database, so a revoked or unknown agent never gets
// here; the in-process connection of the built-in agent has no certificate and
// is told so.
func (s *agentServer) RenewCertificate(ctx context.Context, req *agentv1.RenewCertificateRequest) (*agentv1.RenewCertificateResponse, error) {
	who, ok := identityFrom(ctx)
	if !ok || s.renew == nil {
		return nil, status.Error(codes.FailedPrecondition, "this agent has no certificate to renew")
	}
	if len(req.GetCsrDer()) == 0 || len(req.GetCsrDer()) > 4096 {
		return nil, status.Error(codes.InvalidArgument, "a certificate request is needed")
	}
	res, err := s.renew(ctx, who, req.GetCsrDer())
	var reqErr *fleet.RequestError
	switch {
	case err == nil:
		s.log.Info("an agent certificate was renewed", "agent", who.ID, "valid_until", res.NotAfter.UTC().Format("2006-01-02"))
		return &agentv1.RenewCertificateResponse{CertificateDer: res.CertificateDER, NotAfter: timestamppb.New(res.NotAfter)}, nil
	case errors.Is(err, fleet.ErrNotDue):
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, fleet.ErrRevoked), errors.Is(err, fleet.ErrNotFound):
		s.log.Warn("refusing to renew the certificate of an agent", "agent", who.ID, "err", err)
		return nil, status.Error(codes.PermissionDenied, "this certificate cannot be renewed: it was replaced, or the agent was revoked")
	case errors.As(err, &reqErr):
		return nil, status.Error(codes.InvalidArgument, err.Error())
	default:
		s.log.Error("renewing an agent certificate", "agent", who.ID, "err", err)
		return nil, status.Error(codes.Internal, "cannot renew the certificate")
	}
}

// PairReplication exchanges a single-use promotion token for a hub-delegation
// intermediate and a replication channel certificate (#1073).
func (s *agentServer) PairReplication(ctx context.Context, req *agentv1.PairReplicationRequest) (*agentv1.PairReplicationResponse, error) {
	if s.pairReplication == nil {
		return nil, status.Error(codes.FailedPrecondition, "replication pairing is not available")
	}
	return s.pairReplication(ctx, req)
}

// RequestPromotion registers a candidate's pending promotion request (#105).
func (s *agentServer) RequestPromotion(ctx context.Context, req *agentv1.RequestPromotionRequest) (*agentv1.RequestPromotionResponse, error) {
	who, ok := identityFrom(ctx)
	if !ok || s.promote == nil {
		return nil, status.Error(codes.FailedPrecondition, "promotion requests are not available")
	}
	var exp = req.GetExpiresAt().AsTime()
	if !req.GetExpiresAt().IsValid() {
		exp = s.promote.now().Add(MaxPromotionTTL)
	}
	p, err := s.promote.Request(ctx, who.ID, "", req.GetTokenHash(), exp)
	if err != nil {
		return &agentv1.RequestPromotionResponse{
			Accepted: false,
			Reason:   err.Error(),
		}, nil
	}
	return &agentv1.RequestPromotionResponse{
		Accepted:  true,
		ExpiresAt: timestamppb.New(p.ExpiresAt),
	}, nil
}

// CancelPromotion cancels a candidate's pending promotion request (#105).
func (s *agentServer) CancelPromotion(ctx context.Context, _ *agentv1.CancelPromotionRequest) (*agentv1.CancelPromotionResponse, error) {
	who, ok := identityFrom(ctx)
	if !ok || s.promote == nil {
		return nil, status.Error(codes.FailedPrecondition, "promotion requests are not available")
	}
	return &agentv1.CancelPromotionResponse{
		Cancelled: s.promote.CancelByAgent(ctx, who.ID),
	}, nil
}
