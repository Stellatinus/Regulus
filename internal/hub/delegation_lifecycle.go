package hub

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/pki"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// Audit events for delegation lifecycle (#1075).
const (
	EventDelegationRenewed = "delegation_renewed"
	EventDelegationRevoked = "delegation_revoked"
)

// RevokeDelegation signs a root-backed revocation statement for the delegation
// serialHex of the redundant hub hubID, stops pairing with that hub (so it gets
// no new delegation), keeps the statement in the node state record and audits
// it under the actor by (#1075). The statement is not sent to agents yet, and
// no route or command calls this.
func (h *Hub) RevokeDelegation(ctx context.Context, by, hubID, serialHex, reason string) (*pki.SignedDelegationRevocation, error) {
	if hubID == "" || serialHex == "" {
		return nil, errors.New("hub id and delegation serial_hex are required")
	}
	term := h.currentTerm()
	signed, err := pki.SignDelegationRevocation(pki.DelegationRevocation{
		SerialHex: serialHex,
		Term:      term,
		IssuedAt:  time.Now().UTC(),
	}, h.fleet.CA())
	if err != nil {
		return nil, fmt.Errorf("sign delegation revocation: %w", err)
	}
	if err := storage.UnpairReplicationPeer(ctx, h.db, hubID); err != nil {
		return nil, fmt.Errorf("unpair the revoked hub: %w", err)
	}
	if _, err := noderole.NewStore(h.cfg.DataDir).ApplyRevocations([]noderole.RevokedDelegation{{
		SerialHex: serialHex,
		Term:      term,
		Payload:   signed.Payload,
		Signature: signed.Signature,
	}}); err != nil {
		return nil, fmt.Errorf("persist delegation revocation: %w", err)
	}
	h.auth.Record(ctx, by, EventDelegationRevoked, hubID, fmt.Sprintf("delegation_serial=%s, term=%d, reason=%s", serialHex, term, reason))
	return signed, nil
}

// VerifyRestoredRootCA loads the cluster root CA from the pki/ directory of a
// restored dataDir, never creating one, checks that it can sign delegations
// and, when expected is not empty, that it has that fingerprint. It returns the
// SHA-256 fingerprint (#1075).
func VerifyRestoredRootCA(dataDir, expected string, now time.Time) (string, error) {
	if dataDir == "" {
		return "", errors.New("data_dir is required")
	}
	ca, err := pki.Load(filepath.Join(dataDir, "pki"))
	if err != nil {
		return "", fmt.Errorf("load restored root CA: %w", err)
	}
	if !now.Before(ca.NotAfter()) {
		return "", fmt.Errorf("the restored root CA expired on %s", ca.NotAfter().UTC().Format(time.DateOnly))
	}
	if expected != "" {
		want, err := pki.ParseFingerprint(expected)
		if err != nil {
			return "", err
		}
		if want != ca.Fingerprint() {
			return "", fmt.Errorf("the restored root CA is %s, not the expected %s", ca.Fingerprint(), want)
		}
	}
	// Signing checks that the key belongs to the certificate.
	_, csr, err := pki.NewDelegationKey("probe")
	if err != nil {
		return "", fmt.Errorf("probe delegation key: %w", err)
	}
	if _, _, err := ca.SignDelegation(csr, "probe", now); err != nil {
		return "", fmt.Errorf("restored CA cannot sign delegations: %w", err)
	}
	return ca.Fingerprint(), nil
}
