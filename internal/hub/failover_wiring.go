package hub

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/notify"
)

const (
	failoverStateFileName = "failover-state.json"
	maxFailoverStateFile  = 64 << 10
	maxReportClockSkew    = 2 * time.Minute
)

// LoadFailoverState reads failover-state.json from dataDir. If the file does
// not exist, it returns a zero FailoverState and nil error. Unknown JSON fields
// are ignored (UPD-4).
func LoadFailoverState(dataDir string) (FailoverState, error) {
	if dataDir == "" {
		return FailoverState{}, nil
	}
	path := filepath.Join(dataDir, failoverStateFileName)
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return FailoverState{}, nil
		}
		return FailoverState{}, fmt.Errorf("open failover state: %w", err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxFailoverStateFile+1))
	if err != nil {
		return FailoverState{}, fmt.Errorf("read failover state: %w", err)
	}
	if len(data) > maxFailoverStateFile {
		return FailoverState{}, errors.New("failover state file exceeds size limit")
	}
	var st FailoverState
	if err := json.Unmarshal(data, &st); err != nil {
		return FailoverState{}, fmt.Errorf("decode failover state: %w", err)
	}
	return st, nil
}

// SaveFailoverState atomically writes st to failover-state.json in dataDir.
func SaveFailoverState(dataDir string, st FailoverState) error {
	if dataDir == "" {
		return errors.New("data_dir is required to save failover state")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("create data_dir: %w", err)
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("encode failover state: %w", err)
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dataDir, failoverStateFileName+".tmp.*")
	if err != nil {
		return fmt.Errorf("create temp failover state: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp failover state: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp failover state: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp failover state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp failover state: %w", err)
	}
	dst := filepath.Join(dataDir, failoverStateFileName)
	if err := os.Rename(tmpPath, dst); err != nil {
		return fmt.Errorf("rename failover state: %w", err)
	}
	cleanup = false
	return nil
}

// SignedFailoverReport is an authenticated, replay-proof report from an agent
// stating that it cannot reach the active hub (#1088, decision 0108).
type SignedFailoverReport struct {
	AgentID       string `json:"agent_id"`
	Term          uint64 `json:"term"`
	ObservedHubID string `json:"observed_hub_id"`
	TimestampUnix int64  `json:"timestamp_unix"`
	Nonce         string `json:"nonce"`
	Signature     []byte `json:"signature"`
}

// CanonicalPayload returns the domain-separated bytes signed by the agent.
func (r SignedFailoverReport) CanonicalPayload() []byte {
	s := fmt.Sprintf("regulus-failover-report-v1\x00%s\x00%d\x00%s\x00%d\x00%s",
		r.AgentID, r.Term, r.ObservedHubID, r.TimestampUnix, r.Nonce)
	return []byte(s)
}

// SignFailoverReport signs r with key (ECDSA or Ed25519).
func SignFailoverReport(r *SignedFailoverReport, key crypto.Signer) error {
	if r == nil || key == nil {
		return errors.New("report and signing key are required")
	}
	payload := r.CanonicalPayload()
	switch k := key.(type) {
	case *ecdsa.PrivateKey:
		sum := sha256.Sum256(payload)
		sig, err := ecdsa.SignASN1(nil, k, sum[:])
		if err != nil {
			return err
		}
		r.Signature = sig
		return nil
	case ed25519.PrivateKey:
		r.Signature = ed25519.Sign(k, payload)
		return nil
	default:
		sum := sha256.Sum256(payload)
		sig, err := key.Sign(nil, sum[:], crypto.SHA256)
		if err != nil {
			return err
		}
		r.Signature = sig
		return nil
	}
}

// FailoverReportVerifier verifies signature, freshness, and replay protection
// before forwarding an agent report to FailoverDetector.
type FailoverReportVerifier struct {
	mu sync.Mutex
	// nonces maps a seen nonce to when its timestamp stops being accepted.
	nonces map[string]time.Time
}

// NewFailoverReportVerifier creates a bounded replay-protection verifier.
func NewFailoverReportVerifier() *FailoverReportVerifier {
	return &FailoverReportVerifier{nonces: make(map[string]time.Time)}
}

// VerifyAndRecord verifies that report was signed by pub for authAgentID,
// is within maxReportClockSkew of now, and has a fresh nonce, then records it
// in d.
func (v *FailoverReportVerifier) VerifyAndRecord(d *FailoverDetector, authAgentID string, pub crypto.PublicKey, report SignedFailoverReport, now time.Time) error {
	if d == nil {
		return errors.New("failover detector not initialized")
	}
	if authAgentID == "" || report.AgentID != authAgentID {
		return errors.New("agent id mismatch")
	}
	if report.Nonce == "" {
		return errors.New("missing nonce")
	}
	ts := time.Unix(report.TimestampUnix, 0).UTC()
	if diff := now.Sub(ts); diff < -maxReportClockSkew || diff > maxReportClockSkew {
		return errors.New("stale report timestamp")
	}
	if !verifyReportSig(pub, report.CanonicalPayload(), report.Signature) {
		return errors.New("invalid report signature")
	}

	nonceKey := authAgentID + "\x00" + report.Nonce
	v.mu.Lock()
	if _, seen := v.nonces[nonceKey]; seen {
		v.mu.Unlock()
		return errors.New("replayed report nonce")
	}
	if len(v.nonces) >= maxFailoverNonces {
		for k, expires := range v.nonces {
			if now.After(expires) {
				delete(v.nonces, k)
			}
		}
		if len(v.nonces) >= maxFailoverNonces {
			v.mu.Unlock()
			return errors.New("failover nonce cache full")
		}
	}
	v.nonces[nonceKey] = ts.Add(maxReportClockSkew)
	v.mu.Unlock()

	d.RecordAgentReport(authAgentID, report.ObservedHubID, report.Term, now)
	return nil
}

func verifyReportSig(pub crypto.PublicKey, payload, sig []byte) bool {
	if pub == nil || len(sig) == 0 {
		return false
	}
	switch k := pub.(type) {
	case *ecdsa.PublicKey:
		sum := sha256.Sum256(payload)
		return ecdsa.VerifyASN1(k, sum[:], sig)
	case ed25519.PublicKey:
		return ed25519.Verify(k, payload, sig)
	default:
		return false
	}
}

func hubFailoverConfig(cfg config.FailoverConfig) FailoverConfig {
	auto := true
	if cfg.Automatic != nil {
		auto = *cfg.Automatic
	}
	return FailoverConfig{
		OutageTime:   cfg.OutageTime,
		ReportWindow: cfg.ReportWindow,
		HoldDown:     cfg.HoldDown,
		Automatic:    auto,
		FlapLimit:    cfg.FlapLimit,
		FlapWindow:   cfg.FlapWindow,
	}.withDefaults()
}

// initFailover builds the detector. Without a stable, persisted hub identity
// that is not the active hub's, failover stays disabled (SEC-1).
func (h *Hub) initFailover() error {
	node, ok, err := noderole.NewStore(h.cfg.DataDir).Load()
	if err != nil {
		if h.log != nil {
			h.log.Warn("failover disabled: cannot read the node state", "err", err)
		}
		return nil
	}
	self := node.SelfHubID
	if !ok || self == "" || self == h.hubID() {
		if node.Role == noderole.RoleHubRedundant && h.log != nil {
			h.log.Warn("failover disabled: this redundant hub has no identity of its own in " + noderole.StateFileName)
		}
		return nil
	}
	st, err := LoadFailoverState(h.cfg.DataDir)
	if err != nil {
		return err
	}
	// The node state is written first on a term change, so it wins.
	if node.Term >= st.Term && node.ActiveHubID != "" {
		st.ActiveHubID = node.ActiveHubID
	}
	st.Term = max(st.Term, node.Term)

	save := func(next FailoverState) error { return SaveFailoverState(h.cfg.DataDir, next) }
	d := NewFailoverDetector(self, st, hubFailoverConfig(h.cfg.Failover), save)
	d.commit = h.commitFailover
	d.SetHooks(
		func(ctx context.Context, actor, event, detail string) {
			h.auditFailover(ctx, actor, event, self, detail)
		},
		func(reason string, term uint64, yes, total int) {
			if h.log != nil {
				h.log.Warn("failover notification", "reason", reason, "term", term, "yes", yes, "total", total)
			}
			if h.notifier != nil {
				h.notifier.Send(failoverNotification(reason, term, yes, total))
			}
		},
	)
	h.failover = d
	h.failoverVerifier = NewFailoverReportVerifier()
	return nil
}

func (h *Hub) auditFailover(ctx context.Context, actor, event, target, detail string) {
	if h.auth != nil {
		// The entry outlives a request that was canceled.
		h.auth.Record(context.WithoutCancel(ctx), actor, event, target, detail)
	}
}

// failoverNotification is the out-of-band message of a failover decision.
func failoverNotification(reason string, term uint64, yes, total int) notify.Message {
	en, it := "Reason: "+reason+".", "Motivo: "+reason+"."
	if total > 0 {
		en += fmt.Sprintf(" Nodes reporting the active hub unreachable: %d of %d.", yes, total)
		it += fmt.Sprintf(" Nodi che segnalano l'hub attivo irraggiungibile: %d su %d.", yes, total)
	}
	return notify.FailoverMessage("failover."+reason, term, en, it)
}

func (h *Hub) isRedundantHub() bool {
	st, ok, err := noderole.NewStore(h.cfg.DataDir).Load()
	return err == nil && ok && st.Role == noderole.RoleHubRedundant
}

// commitFailover persists a term change: the node state (transition T7) and then
// failover-state.json. If either write fails the activation fails, and the node
// state is put back, so that the two do not diverge.
func (h *Hub) commitFailover(_, next FailoverState) (err error) {
	defer func() {
		if err != nil && h.log != nil {
			h.log.Error("cannot persist the failover activation", "err", err)
		}
	}()
	store := noderole.NewStore(h.cfg.DataDir)
	prev, ok, err := store.Load()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("no node state record")
	}
	node, err := noderole.CheckTransition(prev, noderole.TransitionRequest{Transition: noderole.T7, Term: next.Term, PureHub: prev.PureHub})
	if err != nil {
		return err
	}
	node.ActiveHubID = next.ActiveHubID
	if err := store.Save(node); err != nil {
		return err
	}
	if err := SaveFailoverState(h.cfg.DataDir, next); err != nil {
		return errors.Join(err, store.Save(prev))
	}
	// The activation is already persisted: a registry that cannot be written
	// does not undo it, and the next start writes it again.
	ctx, cancel := context.WithTimeout(context.Background(), clusterStateTimeout)
	if err := h.syncClusterRegistry(ctx, node); err != nil && h.log != nil {
		h.log.Warn("cluster registry not updated after the failover", "err", err)
	}
	cancel()
	if h.agents != nil {
		// Not on this goroutine: the detector's lock is held.
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), clusterStateTimeout)
			defer cancel()
			h.agents.pushClusterState(ctx)
		}()
	}
	return nil
}

// RecordReplicationPing records the outcome of a replication channel ping on a
// redundant hub and evaluates Policy B when the channel fails.
func (h *Hub) RecordReplicationPing(ctx context.Context, ok bool, remoteTerm uint64) FailoverDecision {
	if h.failover == nil {
		return FailoverDecision{}
	}
	now := time.Now().UTC()
	cur := h.failover.State()
	if remoteTerm > cur.Term {
		h.failover.RecordHigherTerm(remoteTerm)
	}
	if ok {
		h.failover.RecordChannelHeartbeat()
		return FailoverDecision{NewTerm: h.failover.State().Term, Reason: "active_hub_reachable", At: now}
	}
	h.failover.RecordChannelFailure(now)

	if !h.isRedundantHub() {
		return FailoverDecision{NewTerm: h.failover.State().Term, Reason: "not_redundant_hub", At: now}
	}

	var registered []string
	if h.fleet != nil {
		if agents, err := h.Registry(ctx); err == nil {
			for _, a := range agents {
				if !a.Revoked {
					registered = append(registered, a.ID)
				}
			}
		}
	}
	return h.failover.Evaluate(now, registered)
}
