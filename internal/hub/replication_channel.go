package hub

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/CodexCircle/Regulus/internal/auth"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/pki"
	"github.com/CodexCircle/Regulus/internal/storage"
)

const (
	// PromotionTokenTTL is the maximum lifetime of a promotion token (#103, #107).
	PromotionTokenTTL = 6 * time.Hour
	// MaxPendingPromotionTokens caps concurrent pending promotion tokens (ENG-6).
	MaxPendingPromotionTokens = 16
	// MaxPromotionTokenAttempts caps failed attempts before a token is invalidated (ENG-6).
	MaxPromotionTokenAttempts = 5
	// MaxPullLogEntries caps the number of replication_log entries returned per PullLog call (ENG-6).
	MaxPullLogEntries = 500
)

// Audit events for hub-to-redundant-hub pairing and channel credential rotation.
const (
	EventReplicationTokenRegistered    = "replication_token_registered"
	EventReplicationPaired             = "replication_paired"
	EventReplicationCredentialsRotated = "replication_credentials_rotated"
)

// PromotionMaterial holds the candidate hub's freshly generated keys, CSRs,
// and single-use promotion token (#105, #1073). Private keys never leave the
// candidate.
type PromotionMaterial struct {
	Token          string
	KeyFingerprint string
	VisualCode     string
	DelegationKey  *ecdsa.PrivateKey
	DelegationCSR  []byte
	ReplicationKey *ecdsa.PrivateKey
	ReplicationCSR []byte
}

// NewPromotionMaterial generates a 192-bit promotion token, a delegation key
// + CSR, and a replication channel key + CSR bound to agentID.
func NewPromotionMaterial(agentID string) (*PromotionMaterial, error) {
	delKey, delCSR, err := pki.NewDelegationKey(agentID)
	if err != nil {
		return nil, fmt.Errorf("delegation key: %w", err)
	}
	repKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("replication key: %w", err)
	}
	repCSR, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: agentID},
	}, repKey)
	if err != nil {
		return nil, fmt.Errorf("replication csr: %w", err)
	}
	fp, err := KeyFingerprintOfPublicKey(&delKey.PublicKey)
	if err != nil {
		return nil, err
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return nil, fmt.Errorf("promotion token: %w", err)
	}
	return &PromotionMaterial{
		Token:          base64.RawURLEncoding.EncodeToString(raw),
		KeyFingerprint: fp,
		VisualCode:     VisualCodeFromFingerprint(fp),
		DelegationKey:  delKey,
		DelegationCSR:  delCSR,
		ReplicationKey: repKey,
		ReplicationCSR: repCSR,
	}, nil
}

// KeyFingerprintOfPublicKey returns the lower-case SHA-256 hex fingerprint of
// a public key's PKIX SubjectPublicKeyInfo DER encoding.
func KeyFingerprintOfPublicKey(pub any) (string, error) {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return "", fmt.Errorf("marshal public key: %w", err)
	}
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:]), nil
}

// VisualCodeFromFingerprint formats the leading bytes of a key fingerprint as
// a short code for visual comparison on both hubs (#107, section 5).
func VisualCodeFromFingerprint(fp string) string {
	fp = strings.ToUpper(strings.ReplaceAll(fp, ":", ""))
	if len(fp) < 8 {
		return fp
	}
	return fp[:4] + "-" + fp[4:8]
}

type pendingPromotionToken struct {
	hash           [32]byte
	agentID        string
	keyFingerprint string
	expiresAt      time.Time
	attempts       int
}

type promotionTokenStore struct {
	mu     sync.Mutex
	tokens map[string]*pendingPromotionToken // keyed by agentID
}

func newPromotionTokenStore() *promotionTokenStore {
	return &promotionTokenStore{tokens: make(map[string]*pendingPromotionToken)}
}

var (
	errPromotionCap      = errors.New("too many pending promotion tokens")
	errPromotionInvalid  = errors.New("invalid, expired, or mismatched promotion token")
	errPromotionBadInput = errors.New("agent_id, token, and key_fingerprint are required")
)

func (s *promotionTokenStore) Register(agentID, token, keyFingerprint string, now time.Time) error {
	agentID = strings.TrimSpace(agentID)
	token = strings.TrimSpace(token)
	keyFingerprint = strings.ToLower(strings.TrimSpace(keyFingerprint))
	if agentID == "" || len(token) < 16 || len(keyFingerprint) != 64 {
		return errPromotionBadInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, t := range s.tokens {
		if !now.Before(t.expiresAt) {
			delete(s.tokens, id)
		}
	}
	if _, exists := s.tokens[agentID]; !exists && len(s.tokens) >= MaxPendingPromotionTokens {
		return errPromotionCap
	}
	s.tokens[agentID] = &pendingPromotionToken{
		hash:           sha256.Sum256([]byte(token)),
		agentID:        agentID,
		keyFingerprint: keyFingerprint,
		expiresAt:      now.Add(PromotionTokenTTL),
	}
	return nil
}

func (s *promotionTokenStore) Consume(agentID, token, keyFingerprint string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tokens[agentID]
	if !ok {
		return errPromotionInvalid
	}
	if !now.Before(t.expiresAt) {
		delete(s.tokens, agentID)
		return errPromotionInvalid
	}
	t.attempts++
	if t.attempts > MaxPromotionTokenAttempts {
		delete(s.tokens, agentID)
		return errPromotionInvalid
	}
	gotHash := sha256.Sum256([]byte(token))
	tokenOK := subtle.ConstantTimeCompare(t.hash[:], gotHash[:]) == 1
	fpOK := subtle.ConstantTimeCompare([]byte(t.keyFingerprint), []byte(strings.ToLower(keyFingerprint))) == 1
	if !tokenOK || !fpOK {
		if t.attempts >= MaxPromotionTokenAttempts {
			delete(s.tokens, agentID)
		}
		return errPromotionInvalid
	}
	delete(s.tokens, agentID)
	return nil
}

// RegisterPromotionToken registers a candidate's single-use promotion token
// bound to agentID and keyFingerprint, and records an audit entry (SEC-4, SEC-12).
func (h *Hub) RegisterPromotionToken(ctx context.Context, by, agentID, token, keyFingerprint string) error {
	if h.promotionTokens == nil {
		return errors.New("promotion token store not initialized")
	}
	if err := h.promotionTokens.Register(agentID, token, keyFingerprint, time.Now()); err != nil {
		return err
	}
	h.auth.Record(ctx, by, EventReplicationTokenRegistered, agentID, "fields: agent_id, key_fingerprint")
	return nil
}

func redundancyPairHandler(register func(ctx context.Context, by, agentID, token, keyFingerprint string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if register == nil {
			writeJSONError(w, http.StatusNotFound, "redundancy pairing is not available")
			return
		}
		var req struct {
			AgentID        string `json:"agent_id"`
			Token          string `json:"token"`
			KeyFingerprint string `json:"key_fingerprint"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		user, _ := auth.UserFrom(r.Context())
		err := register(r.Context(), user.Username, req.AgentID, req.Token, req.KeyFingerprint)
		switch {
		case err == nil:
			writeJSONBody(w, http.StatusOK, map[string]string{"status": "registered"})
		case errors.Is(err, errPromotionBadInput):
			writeJSONError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, errPromotionCap):
			writeJSONError(w, http.StatusTooManyRequests, err.Error())
		default:
			writeJSONError(w, http.StatusInternalServerError, "cannot register promotion token")
		}
	}
}

// pairReplication handles AgentService.PairReplication for an authenticated
// enrolled agent (#1073).
func (h *Hub) pairReplication(ctx context.Context, req *agentv1.PairReplicationRequest) (*agentv1.PairReplicationResponse, error) {
	id, ok := identityFrom(ctx)
	if !ok || id.Kind != pki.KindAgent {
		return nil, status.Error(codes.PermissionDenied, "an enrolled agent certificate is required")
	}
	if len(req.GetDelegationCsrDer()) == 0 || len(req.GetReplicationCsrDer()) == 0 {
		return nil, status.Error(codes.InvalidArgument, "delegation and replication CSRs are required")
	}
	delCSR, err := x509.ParseCertificateRequest(req.GetDelegationCsrDer())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid delegation CSR: %v", err)
	}
	if err := delCSR.CheckSignature(); err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid delegation CSR signature: %v", err)
	}
	fp, err := KeyFingerprintOfPublicKey(delCSR.PublicKey)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "delegation public key: %v", err)
	}
	now := time.Now()
	if h.promotionTokens == nil {
		return nil, status.Error(codes.FailedPrecondition, "pairing is not available")
	}
	if err := h.promotionTokens.Consume(id.ID, req.GetToken(), fp, now); err != nil {
		return nil, status.Error(codes.PermissionDenied, err.Error())
	}

	delCert, serial, err := h.fleet.CA().SignDelegation(req.GetDelegationCsrDer(), id.ID, now)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "sign delegation: %v", err)
	}
	repCert, _, err := h.fleet.CA().SignReplication(req.GetReplicationCsrDer(), id.ID, now)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "sign replication certificate: %v", err)
	}
	if err := storage.PairReplicationPeer(ctx, h.db, id.ID, now); err != nil {
		return nil, status.Errorf(codes.Internal, "pair replication peer: %v", err)
	}
	if h.cluster != nil {
		_, pureHub, _, _ := h.cluster.stateFor(ctx, id.ID)
		if err := h.SetNodeClusterRole(ctx, id.ID, noderole.RoleHubRedundant, pureHub); err != nil && h.log != nil {
			h.log.Warn("cluster registry role not updated on pairing", "agent", id.ID, "err", err)
		}
	}
	// The serial is what a revocation names (#1075).
	h.auth.Record(ctx, "", EventReplicationPaired, id.ID, "fields: delegation_cert, replication_cert; delegation_serial="+serial)

	return &agentv1.PairReplicationResponse{
		HubId:              h.hubID(),
		Term:               h.currentTerm(),
		DelegationCertDer:  delCert,
		ReplicationCertDer: repCert,
		CaCertDer:          h.fleet.CA().CertDER(),
	}, nil
}

func (h *Hub) hubID() string {
	return "hub"
}

func (h *Hub) currentTerm() uint64 {
	if h.cfg.DataDir != "" {
		if rec, ok, err := noderole.NewStore(h.cfg.DataDir).Load(); err == nil && ok && rec.Term > 0 {
			return rec.Term
		}
	}
	return 1
}

type replicationIdentityKey struct{}

func replicationIdentityFrom(ctx context.Context) (pki.Identity, bool) {
	id, ok := ctx.Value(replicationIdentityKey{}).(pki.Identity)
	return id, ok
}

func isReplicationMethod(fullMethod string) bool {
	return strings.HasPrefix(fullMethod, "/"+agentv1.ReplicationService_ServiceDesc.ServiceName+"/")
}

func (h *Hub) authorizeReplication(ctx context.Context) (context.Context, error) {
	// SEC-1: off until at least one redundant hub is paired.
	var pairedCount int
	if err := h.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM replication_peers`).Scan(&pairedCount); err != nil {
		return nil, status.Error(codes.Internal, "cannot check replication pairing state")
	}
	if pairedCount == 0 {
		return nil, status.Error(codes.PermissionDenied, "replication service is disabled until a redundant hub is paired")
	}

	p, found := peer.FromContext(ctx)
	if !found {
		return nil, status.Error(codes.Unauthenticated, "a client certificate is required")
	}
	info, found := p.AuthInfo.(credentials.TLSInfo)
	if !found {
		return nil, status.Error(codes.Unauthenticated, "TLS client certificate is required")
	}
	id, ok, err := pki.ReplicationIdentity(info.State)
	if err != nil {
		h.log.Warn("refusing non-replication certificate on replication service", "from", peerHost(ctx), "err", err)
		return nil, status.Error(codes.PermissionDenied, err.Error())
	}
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "a replication client certificate is required")
	}

	var exists int
	err = h.db.QueryRowContext(ctx, `SELECT 1 FROM replication_peers WHERE hub_id = ?`, id.ID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, status.Error(codes.PermissionDenied, "this hub is not a paired replication peer")
	}
	if err != nil {
		return nil, status.Error(codes.Internal, "cannot verify replication peer")
	}
	// A revoked or removed node gets nothing: no data and no new delegation.
	var revokedAt sql.NullString
	err = h.db.QueryRowContext(ctx, `SELECT revoked_at FROM agents WHERE id = ?`, id.ID).Scan(&revokedAt)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && revokedAt.Valid) {
		return nil, status.Error(codes.PermissionDenied, "this hub is not enrolled or was revoked")
	}
	if err != nil {
		return nil, status.Error(codes.Internal, "cannot verify replication peer")
	}
	return context.WithValue(ctx, replicationIdentityKey{}, id), nil
}

type replicationServer struct {
	agentv1.UnimplementedReplicationServiceServer
	hub *Hub
}

func (s replicationServer) Ping(ctx context.Context, _ *agentv1.ReplicationPingRequest) (*agentv1.ReplicationPingResponse, error) {
	if _, ok := replicationIdentityFrom(ctx); !ok {
		return nil, status.Error(codes.PermissionDenied, "replication certificate required")
	}
	var headSeq int64
	if err := s.hub.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM replication_log`).Scan(&headSeq); err != nil {
		return nil, status.Errorf(codes.Internal, "read replication head: %v", err)
	}
	return &agentv1.ReplicationPingResponse{
		HubId:   s.hub.hubID(),
		Term:    s.hub.currentTerm(),
		HeadSeq: headSeq,
	}, nil
}

func (s replicationServer) RotateCredentials(ctx context.Context, req *agentv1.RotateCredentialsRequest) (*agentv1.RotateCredentialsResponse, error) {
	id, ok := replicationIdentityFrom(ctx)
	if !ok {
		return nil, status.Error(codes.PermissionDenied, "replication certificate required")
	}
	if len(req.GetDelegationCsrDer()) == 0 || len(req.GetReplicationCsrDer()) == 0 {
		return nil, status.Error(codes.InvalidArgument, "delegation and replication CSRs are required")
	}
	now := time.Now()
	delCert, serial, err := s.hub.fleet.CA().SignDelegation(req.GetDelegationCsrDer(), id.ID, now)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "sign delegation: %v", err)
	}
	repCert, _, err := s.hub.fleet.CA().SignReplication(req.GetReplicationCsrDer(), id.ID, now)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "sign replication certificate: %v", err)
	}
	s.hub.auth.Record(ctx, "", EventReplicationCredentialsRotated, id.ID, "fields: delegation_cert, replication_cert")
	s.hub.auth.Record(ctx, "", EventDelegationRenewed, id.ID, "delegation_serial="+serial)
	return &agentv1.RotateCredentialsResponse{
		DelegationCertDer:  delCert,
		ReplicationCertDer: repCert,
		CaCertDer:          s.hub.fleet.CA().CertDER(),
	}, nil
}

func (s replicationServer) PullLog(ctx context.Context, req *agentv1.PullLogRequest) (*agentv1.PullLogResponse, error) {
	id, ok := replicationIdentityFrom(ctx)
	if !ok {
		return nil, status.Error(codes.PermissionDenied, "replication certificate required")
	}
	now := time.Now()
	if req.GetAckSeq() > 0 {
		if err := storage.AckReplicationPeer(ctx, s.hub.db, id.ID, req.GetAckSeq(), now); err != nil {
			return nil, status.Errorf(codes.Internal, "ack replication peer: %v", err)
		}
	}
	limit := int(req.GetLimit())
	if limit <= 0 || limit > MaxPullLogEntries {
		limit = MaxPullLogEntries
	}
	// After the ack, so that what this pull acknowledges does not count.
	if err := storage.EnforceLogAge(ctx, s.hub.db, storage.LogBounds{}, now); err != nil {
		return nil, status.Errorf(codes.Internal, "check replication log age: %v", err)
	}
	st, err := storage.ReadReplicationStatus(ctx, s.hub.db)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "read replication status: %v", err)
	}
	resyncNeeded := st.ResyncNeeded
	resyncReason := st.ResyncReason
	if !resyncNeeded {
		gap, gapReason, err := storage.DetectLogGap(ctx, s.hub.db, req.GetAfterSeq())
		if err != nil {
			return nil, status.Errorf(codes.Internal, "detect replication log gap: %v", err)
		}
		if gap {
			resyncNeeded = true
			resyncReason = gapReason
		}
	}
	entries, err := storage.ReadReplicationLog(ctx, s.hub.db, req.GetAfterSeq(), limit)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "read replication log: %v", err)
	}
	out := make([]*agentv1.ReplicationLogEntry, len(entries))
	for i, e := range entries {
		out[i] = &agentv1.ReplicationLogEntry{
			Seq:           e.Seq,
			Table:         e.Table,
			Op:            e.Op,
			RowKey:        e.RowKey,
			RowImage:      e.RowImage,
			Term:          e.Term,
			SchemaVersion: int32(e.SchemaVersion),
			ByteSize:      e.ByteSize,
			CreatedAt:     e.CreatedAt,
		}
	}
	return &agentv1.PullLogResponse{
		Entries:      out,
		ResyncNeeded: resyncNeeded,
		ResyncReason: resyncReason,
		Term:         s.hub.currentTerm(),
	}, nil
}

func (s replicationServer) Snapshot(_ *agentv1.SnapshotRequest, stream grpc.ServerStreamingServer[agentv1.SnapshotChunk]) error {
	ctx := stream.Context()
	if _, ok := replicationIdentityFrom(ctx); !ok {
		return status.Error(codes.PermissionDenied, "replication certificate required")
	}
	_, _, err := storage.ExportReplicatedSnapshot(ctx, s.hub.db, dbTypeFor(s.hub.db), storage.DefaultSnapshotChunkRows, func(b storage.SnapshotBatch) error {
		chunk := &agentv1.SnapshotChunk{
			Seq:           b.Seq,
			SchemaVersion: int32(b.SchemaVersion),
			Table:         b.Table,
			Done:          b.Done,
		}
		if len(b.Rows) > 0 {
			chunk.RowsJson = make([][]byte, 0, len(b.Rows))
			for _, row := range b.Rows {
				raw, err := storage.MarshalSnapshotRow(row)
				if err != nil {
					return err
				}
				chunk.RowsJson = append(chunk.RowsJson, raw)
			}
		}
		if len(b.Checksums) > 0 {
			chunk.Checksums = toProtoChecksums(b.Checksums)
		}
		return stream.Send(chunk)
	})
	if err != nil {
		return status.Errorf(codes.Internal, "export snapshot: %v", err)
	}
	return nil
}

func (s replicationServer) Checksums(ctx context.Context, _ *agentv1.ChecksumsRequest) (*agentv1.ChecksumsResponse, error) {
	if _, ok := replicationIdentityFrom(ctx); !ok {
		return nil, status.Error(codes.PermissionDenied, "replication certificate required")
	}
	seq, sums, err := storage.ReadReplicatedChecksums(ctx, s.hub.db, dbTypeFor(s.hub.db))
	if err != nil {
		return nil, status.Errorf(codes.Internal, "read checksums: %v", err)
	}
	return &agentv1.ChecksumsResponse{
		Seq:       seq,
		Checksums: toProtoChecksums(sums),
	}, nil
}

func toProtoChecksums(sums []storage.TableSum) []*agentv1.TableChecksum {
	out := make([]*agentv1.TableChecksum, len(sums))
	for i, s := range sums {
		out[i] = &agentv1.TableChecksum{
			Table:    s.Name,
			Rows:     s.Rows,
			Checksum: s.Checksum,
		}
	}
	return out
}

func dbTypeFor(db *sql.DB) string {
	if db != nil {
		t := reflect.TypeOf(db.Driver())
		for t != nil && t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t != nil {
			pkg := strings.ToLower(t.PkgPath())
			name := strings.ToLower(t.Name())
			if strings.Contains(pkg, "pgx") || strings.Contains(pkg, "postgres") || strings.Contains(pkg, "/pq") ||
				strings.Contains(name, "pgx") || strings.Contains(name, "postgres") {
				return storage.TypePostgres
			}
		}
	}
	return storage.TypeSQLite
}
