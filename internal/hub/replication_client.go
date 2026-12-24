package hub

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"

	"github.com/CodexCircle/Regulus/internal/agent"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/pki"
	"github.com/CodexCircle/Regulus/internal/protocol"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// ErrResyncNeeded is returned by PullAndApply when the active hub indicates
// that incremental log entries are no longer sufficient and a snapshot resync
// is required (#1083).
var ErrResyncNeeded = errors.New("replication resync needed")

// renewTimeout bounds one renewal call, so a hub that does not answer does not
// hold the loop of Run.
const renewTimeout = 30 * time.Second

// ReplicationClientOptions configures the redundant hub's client channel to
// the active hub (#1073). Zero values fall back to protocol defaults.
type ReplicationClientOptions struct {
	KeepaliveTime    time.Duration
	KeepaliveTimeout time.Duration
	MinBackoff       time.Duration
	MaxBackoff       time.Duration
	PollInterval     time.Duration
	ChecksumInterval time.Duration
	// RenewMinBackoff and RenewMaxBackoff bound the wait after a failed
	// renewal of the delegation, which doubles at each failure.
	RenewMinBackoff time.Duration
	RenewMaxBackoff time.Duration
	// Log receives the failed renewals; nil is slog.Default().
	Log *slog.Logger
}

func (o ReplicationClientOptions) withDefaults() ReplicationClientOptions {
	if o.KeepaliveTime <= 0 {
		o.KeepaliveTime = protocol.KeepaliveTime
	}
	if o.KeepaliveTimeout <= 0 {
		o.KeepaliveTimeout = protocol.KeepaliveTimeout
	}
	if o.MinBackoff <= 0 {
		o.MinBackoff = 200 * time.Millisecond
	}
	if o.MaxBackoff <= 0 {
		o.MaxBackoff = 15 * time.Second
	}
	if o.PollInterval <= 0 {
		o.PollInterval = time.Second
	}
	if o.ChecksumInterval <= 0 {
		o.ChecksumInterval = 10 * time.Minute
	}
	if o.RenewMinBackoff <= 0 {
		o.RenewMinBackoff = time.Minute
	}
	if o.RenewMaxBackoff <= 0 {
		o.RenewMaxBackoff = time.Hour
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return o
}

// ReplicationClient manages the mTLS gRPC channel from a redundant hub to the
// active hub's ReplicationService (ARCH-5, #1073).
type ReplicationClient struct {
	addr            string
	agentID         string
	rootFingerprint string
	opts            ReplicationClientOptions

	mu                 sync.RWMutex
	delegationKey      *ecdsa.PrivateKey
	delegationCertDER  []byte
	replicationKey     *ecdsa.PrivateKey
	replicationCertDER []byte
	caCertDER          []byte
	conn               *grpc.ClientConn
	lastRenewalErr     string
	renewBackoff       time.Duration
	nextRenewal        time.Time
}

// PairWithActiveHub dials activeAddr using the candidate's enrolled agent
// credentials, exchanges the single-use promotion token in mat for a
// hub-delegation intermediate and a replication channel certificate, and returns
// a configured ReplicationClient.
func PairWithActiveHub(ctx context.Context, agentCreds *agent.Credentials, activeAddr string, mat *PromotionMaterial, opts ReplicationClientOptions) (*ReplicationClient, error) {
	if agentCreds == nil || mat == nil {
		return nil, errors.New("agent credentials and promotion material are required")
	}
	conn, err := agentCreds.Dial(activeAddr)
	if err != nil {
		return nil, fmt.Errorf("dial active hub for pairing: %w", err)
	}
	defer func() { _ = conn.Close() }()

	resp, err := agentv1.NewAgentServiceClient(conn).PairReplication(ctx, &agentv1.PairReplicationRequest{
		Token:             mat.Token,
		DelegationCsrDer:  mat.DelegationCSR,
		ReplicationCsrDer: mat.ReplicationCSR,
	})
	if err != nil {
		return nil, fmt.Errorf("pair replication: %w", err)
	}
	// Verify the returned delegation certificate chains to the pinned root.
	if _, err := pki.LoadDelegatedCA(resp.GetDelegationCertDer(), resp.GetCaCertDer(), mat.DelegationKey, time.Now()); err != nil {
		return nil, fmt.Errorf("verify delegation certificate: %w", err)
	}

	return &ReplicationClient{
		addr:               activeAddr,
		agentID:            agentCreds.AgentID,
		rootFingerprint:    pki.Fingerprint(agentCreds.CADER),
		opts:               opts.withDefaults(),
		delegationKey:      mat.DelegationKey,
		delegationCertDER:  resp.GetDelegationCertDer(),
		replicationKey:     mat.ReplicationKey,
		replicationCertDER: resp.GetReplicationCertDer(),
		caCertDER:          resp.GetCaCertDer(),
	}, nil
}

// Connect opens (or replaces) the mTLS gRPC connection using the replication
// client certificate and pinned root CA.
func (c *ReplicationClient) Connect() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
	tlsCert := tls.Certificate{
		Certificate: [][]byte{c.replicationCertDER},
		PrivateKey:  c.replicationKey,
	}
	tlsCfg, err := pki.PinnedClientTLS(c.rootFingerprint, &tlsCert)
	if err != nil {
		return err
	}
	conn, err := grpc.NewClient(c.addr,
		grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                c.opts.KeepaliveTime,
			Timeout:             c.opts.KeepaliveTimeout,
			PermitWithoutStream: true,
		}),
	)
	if err != nil {
		return err
	}
	c.conn = conn
	return nil
}

// Close closes the underlying gRPC connection.
func (c *ReplicationClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn = nil
	return err
}

func (c *ReplicationClient) client() (agentv1.ReplicationServiceClient, error) {
	c.mu.RLock()
	conn := c.conn
	c.mu.RUnlock()
	if conn == nil {
		if err := c.Connect(); err != nil {
			return nil, err
		}
		c.mu.RLock()
		conn = c.conn
		c.mu.RUnlock()
	}
	return agentv1.NewReplicationServiceClient(conn), nil
}

// Ping checks channel liveness against the active hub.
func (c *ReplicationClient) Ping(ctx context.Context) (*agentv1.ReplicationPingResponse, error) {
	cl, err := c.client()
	if err != nil {
		return nil, err
	}
	return cl.Ping(ctx, &agentv1.ReplicationPingRequest{HubId: c.agentID})
}

// PullAndApply fetches a bounded batch of log entries after afterSeq, applies
// them to dst in a single transaction, and acknowledges the highest applied seq.
func (c *ReplicationClient) PullAndApply(ctx context.Context, dst *sql.DB, afterSeq int64) (newAfterSeq int64, applied int, err error) {
	cl, err := c.client()
	if err != nil {
		return afterSeq, 0, err
	}
	resp, err := cl.PullLog(ctx, &agentv1.PullLogRequest{
		AfterSeq: afterSeq,
		Limit:    MaxPullLogEntries,
	})
	if err != nil {
		return afterSeq, 0, err
	}
	if resp.GetResyncNeeded() {
		return afterSeq, 0, fmt.Errorf("%w: %s", ErrResyncNeeded, resp.GetResyncReason())
	}
	pbEntries := resp.GetEntries()
	if len(pbEntries) == 0 {
		return afterSeq, 0, nil
	}
	entries := make([]storage.ReplicationEntry, len(pbEntries))
	for i, e := range pbEntries {
		entries[i] = storage.ReplicationEntry{
			Seq:           e.GetSeq(),
			Table:         e.GetTable(),
			Op:            e.GetOp(),
			RowKey:        e.GetRowKey(),
			RowImage:      e.GetRowImage(),
			Term:          e.GetTerm(),
			SchemaVersion: int(e.GetSchemaVersion()),
			ByteSize:      e.GetByteSize(),
			CreatedAt:     e.GetCreatedAt(),
		}
	}
	if err := storage.ApplyReplicationEntries(ctx, dst, entries); err != nil {
		return afterSeq, 0, err
	}
	highest := entries[len(entries)-1].Seq
	if _, err := cl.PullLog(ctx, &agentv1.PullLogRequest{
		AfterSeq: highest,
		Limit:    1,
		AckSeq:   highest,
	}); err != nil {
		return highest, len(entries), err
	}
	return highest, len(entries), nil
}

// ResyncSnapshot streams a full consistent snapshot at sequence N from the
// active hub, verifies its checksums in a staging database before touching dst
// (ENG-5), replaces dst atomically, and acknowledges sequence N.
func (c *ReplicationClient) ResyncSnapshot(ctx context.Context, dst *sql.DB) (int64, error) {
	cl, err := c.client()
	if err != nil {
		return 0, err
	}
	stream, err := cl.Snapshot(ctx, &agentv1.SnapshotRequest{})
	if err != nil {
		return 0, err
	}
	var batches []storage.SnapshotBatch
	var expectedSums []storage.TableSum
	var snapSeq int64
	var done bool
	for {
		chunk, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, err
		}
		snapSeq = chunk.GetSeq()
		if chunk.GetDone() {
			done = true
			for _, cs := range chunk.GetChecksums() {
				expectedSums = append(expectedSums, storage.TableSum{
					Name:     cs.GetTable(),
					Rows:     cs.GetRows(),
					Checksum: cs.GetChecksum(),
				})
			}
			continue
		}
		rows := make([]map[string]any, 0, len(chunk.GetRowsJson()))
		for _, raw := range chunk.GetRowsJson() {
			row, err := storage.UnmarshalSnapshotRow(raw)
			if err != nil {
				return 0, fmt.Errorf("decode snapshot row on %s: %w", chunk.GetTable(), err)
			}
			rows = append(rows, row)
		}
		batches = append(batches, storage.SnapshotBatch{
			Seq:           chunk.GetSeq(),
			SchemaVersion: int(chunk.GetSchemaVersion()),
			Table:         chunk.GetTable(),
			Rows:          rows,
		})
	}
	if !done {
		return 0, errors.New("incomplete snapshot stream: missing final chunk")
	}
	if err := storage.ApplyReplicatedSnapshot(ctx, dst, dbTypeFor(dst), batches, expectedSums, snapSeq); err != nil {
		return 0, err
	}
	if snapSeq > 0 {
		if _, err := cl.PullLog(ctx, &agentv1.PullLogRequest{
			AfterSeq: snapSeq,
			Limit:    1,
			AckSeq:   snapSeq,
		}); err != nil {
			return snapSeq, err
		}
	}
	return snapSeq, nil
}

// VerifyChecksums compares dst's replicated table checksums against the active
// hub's checksums at the same sequence number.
func (c *ReplicationClient) VerifyChecksums(ctx context.Context, dst *sql.DB) (bool, string, error) {
	cl, err := c.client()
	if err != nil {
		return false, "", err
	}
	resp, err := cl.Checksums(ctx, &agentv1.ChecksumsRequest{})
	if err != nil {
		return false, "", err
	}
	targetSeq := resp.GetSeq()
	curSeq, err := storage.ReadReplicationCursor(ctx, dst)
	if err != nil {
		return false, "", err
	}
	for curSeq < targetSeq {
		nextSeq, applied, err := c.PullAndApply(ctx, dst, curSeq)
		if err != nil {
			return false, "", err
		}
		curSeq = nextSeq
		if applied == 0 {
			break
		}
	}
	if curSeq != targetSeq {
		return false, fmt.Sprintf("sequence mismatch: local %d != remote %d", curSeq, targetSeq), nil
	}
	localSums, err := storage.ReplicatedTableSums(ctx, dst, dbTypeFor(dst))
	if err != nil {
		return false, "", err
	}
	remoteSums := make([]storage.TableSum, 0, len(resp.GetChecksums()))
	for _, cs := range resp.GetChecksums() {
		remoteSums = append(remoteSums, storage.TableSum{
			Name:     cs.GetTable(),
			Rows:     cs.GetRows(),
			Checksum: cs.GetChecksum(),
		})
	}
	ok, reason := storage.ChecksumsMatch(localSums, remoteSums)
	return ok, reason, nil
}

// RotateIfDue renews the delegation intermediate and replication client
// certificate when at most one third of DelegationValidity remains (or when
// force is true), and reconnects with the new certificate.
func (c *ReplicationClient) RotateIfDue(ctx context.Context, now time.Time, force bool) (bool, error) {
	c.mu.RLock()
	delDER := c.delegationCertDER
	c.mu.RUnlock()

	if !force {
		cert, err := x509.ParseCertificate(delDER)
		if err != nil {
			return false, err
		}
		if cert.NotAfter.Sub(now) > pki.DelegationValidity/3 {
			return false, nil
		}
	}

	delKey, delCSR, err := pki.NewDelegationKey(c.agentID)
	if err != nil {
		return false, err
	}
	repKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return false, err
	}
	repCSR, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: c.agentID},
	}, repKey)
	if err != nil {
		return false, err
	}

	cl, err := c.client()
	if err != nil {
		return false, err
	}
	resp, err := cl.RotateCredentials(ctx, &agentv1.RotateCredentialsRequest{
		DelegationCsrDer:  delCSR,
		ReplicationCsrDer: repCSR,
	})
	if err != nil {
		return false, err
	}
	if _, err := pki.LoadDelegatedCA(resp.GetDelegationCertDer(), resp.GetCaCertDer(), delKey, now); err != nil {
		return false, fmt.Errorf("verify rotated delegation: %w", err)
	}

	c.mu.Lock()
	c.delegationKey = delKey
	c.delegationCertDER = resp.GetDelegationCertDer()
	c.replicationKey = repKey
	c.replicationCertDER = resp.GetReplicationCertDer()
	c.caCertDER = resp.GetCaCertDer()
	c.mu.Unlock()

	if err := c.Connect(); err != nil {
		return true, err
	}
	return true, nil
}

// DelegationCertSerial returns the hex serial of the client's current delegation
// certificate.
func (c *ReplicationClient) DelegationCertSerial() (string, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	cert, err := x509.ParseCertificate(c.delegationCertDER)
	if err != nil {
		return "", err
	}
	return cert.SerialNumber.Text(16), nil
}

// DelegationStatus describes the health of the redundant hub's delegation
// certificate (#1075).
type DelegationStatus struct {
	SerialHex        string    `json:"serial_hex,omitempty"`
	NotAfter         time.Time `json:"not_after,omitzero"`
	NeedsRenewal     bool      `json:"needs_renewal"`
	Expired          bool      `json:"expired"`
	LastRenewalError string    `json:"last_renewal_error,omitempty"`
}

// DelegationHealth returns the current validity and renewal status of the
// client's delegation intermediate certificate.
func (c *ReplicationClient) DelegationHealth(now time.Time) DelegationStatus {
	c.mu.RLock()
	der := c.delegationCertDER
	lastErr := c.lastRenewalErr
	c.mu.RUnlock()
	if len(der) == 0 {
		return DelegationStatus{LastRenewalError: lastErr}
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return DelegationStatus{LastRenewalError: err.Error()}
	}
	return DelegationStatus{
		SerialHex:        cert.SerialNumber.Text(16),
		NotAfter:         cert.NotAfter,
		NeedsRenewal:     cert.NotAfter.Sub(now) <= pki.DelegationValidity/3,
		Expired:          !now.Before(cert.NotAfter),
		LastRenewalError: lastErr,
	}
}

// renewIfDue is RotateIfDue for the loop of Run: a failure is logged and kept
// for DelegationHealth, and the next attempt waits, twice as long each time.
func (c *ReplicationClient) renewIfDue(ctx context.Context, now time.Time) {
	c.mu.RLock()
	next := c.nextRenewal
	c.mu.RUnlock()
	if now.Before(next) {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, renewTimeout)
	defer cancel()
	_, err := c.RotateIfDue(rctx, now, false)

	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil {
		c.lastRenewalErr, c.renewBackoff, c.nextRenewal = "", 0, time.Time{}
		return
	}
	c.renewBackoff = min(max(2*c.renewBackoff, c.opts.RenewMinBackoff), c.opts.RenewMaxBackoff)
	c.nextRenewal = now.Add(c.renewBackoff)
	c.lastRenewalErr = err.Error()
	c.opts.Log.Warn("delegation renewal failed", "hub", c.agentID, "retry_in", c.renewBackoff, "err", err)
}

// Run maintains the channel to the active hub, detecting connection drops via
// keepalive/RPC errors and reconnecting with exponential back-off.
func (c *ReplicationClient) Run(ctx context.Context, dst *sql.DB, onDisconnect, onReconnect func()) error {
	var afterSeq int64
	var initialized bool
	if dst != nil {
		if cur, err := storage.ReadReplicationCursor(ctx, dst); err == nil && cur > 0 {
			afterSeq = cur
			initialized = true
		}
	}
	backoff := c.opts.MinBackoff
	wasDown := false
	lastChecksum := time.Now()

	for ctx.Err() == nil {
		pctx, pcancel := context.WithTimeout(ctx, 5*time.Second)
		_, err := c.Ping(pctx)
		pcancel()
		if err != nil {
			if !wasDown {
				wasDown = true
				if onDisconnect != nil {
					onDisconnect()
				}
			}
			_ = c.Close()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(backoff):
			}
			backoff *= 2
			if backoff > c.opts.MaxBackoff {
				backoff = c.opts.MaxBackoff
			}
			continue
		}
		if wasDown {
			wasDown = false
			backoff = c.opts.MinBackoff
			if onReconnect != nil {
				onReconnect()
			}
		}
		c.renewIfDue(ctx, time.Now())
		if dst != nil {
			if !initialized {
				if snapSeq, err := c.ResyncSnapshot(ctx, dst); err == nil {
					afterSeq = snapSeq
					initialized = true
					lastChecksum = time.Now()
				}
			} else {
				nextSeq, _, err := c.PullAndApply(ctx, dst, afterSeq)
				if errors.Is(err, ErrResyncNeeded) {
					if snapSeq, rerr := c.ResyncSnapshot(ctx, dst); rerr == nil {
						afterSeq = snapSeq
						lastChecksum = time.Now()
					}
				} else if err == nil {
					afterSeq = nextSeq
					if time.Since(lastChecksum) >= c.opts.ChecksumInterval {
						lastChecksum = time.Now()
						if ok, _, cerr := c.VerifyChecksums(ctx, dst); cerr == nil && !ok {
							if snapSeq, rerr := c.ResyncSnapshot(ctx, dst); rerr == nil {
								afterSeq = snapSeq
							}
						}
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(c.opts.PollInterval):
		}
	}
	return ctx.Err()
}
