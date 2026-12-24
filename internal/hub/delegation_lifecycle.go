package hub

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/pki"
)

// Audit event names for delegation lifecycle (#1075).
const (
	EventDelegationRenewed = "delegation_renewed"
	EventDelegationRevoked = "delegation_revoked"
)

// RevokeDelegation signs a root-backed revocation statement for serialHex,
// records it in the node state store, and emits an audit entry (#1075).
func RevokeDelegation(ctx context.Context, rootCA *pki.CA, dataDir, serialHex, reason string, term uint64, audit func(ctx context.Context, actor, event, target, detail string)) (*pki.SignedDelegationRevocation, error) {
	if rootCA == nil {
		return nil, errors.New("root CA is required to sign a delegation revocation")
	}
	if serialHex == "" {
		return nil, errors.New("delegation serial_hex is required")
	}
	rev := pki.DelegationRevocation{
		SerialHex: serialHex,
		Term:      term,
		IssuedAt:  time.Now().UTC(),
	}
	signed, err := pki.SignDelegationRevocation(rev, rootCA)
	if err != nil {
		return nil, fmt.Errorf("sign delegation revocation: %w", err)
	}
	if dataDir != "" {
		store := noderole.NewStore(dataDir)
		if _, err := store.ApplyRevocations([]noderole.RevokedDelegation{{
			SerialHex: serialHex,
			Term:      term,
		}}); err != nil {
			return nil, fmt.Errorf("persist delegation revocation: %w", err)
		}
	}
	if audit != nil {
		audit(ctx, "", EventDelegationRevoked, serialHex, fmt.Sprintf("fields: serial_hex, term=%d, reason=%s", term, reason))
	}
	return signed, nil
}

// ClearDelegationMaterial removes any local intermediate delegation key and
// certificate files from a demoted or replaced redundant hub (NODE-2, #1075).
func ClearDelegationMaterial(dataDir string) error {
	if dataDir == "" {
		return nil
	}
	var firstErr error
	for _, rel := range []string{
		filepath.Join("pki", "delegation.key"),
		filepath.Join("pki", "delegation.crt"),
		filepath.Join("pki", "replication.key"),
		filepath.Join("pki", "replication.crt"),
	} {
		p := filepath.Join(dataDir, rel)
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// VerifyRestoredRootCA loads the cluster root CA from a restored dataDir's
// pki/ directory, verifies it is a root CA capable of issuing delegations,
// and returns its SHA-256 fingerprint (#1075).
func VerifyRestoredRootCA(dataDir string, now time.Time) (string, error) {
	if dataDir == "" {
		return "", errors.New("data_dir is required")
	}
	ca, err := pki.LoadOrCreate(filepath.Join(dataDir, "pki"), now)
	if err != nil {
		return "", fmt.Errorf("load restored root CA: %w", err)
	}
	_, csr, err := pki.NewDelegationKey("probe")
	if err != nil {
		return "", fmt.Errorf("probe delegation key: %w", err)
	}
	if _, _, err := ca.SignDelegation(csr, "probe", now); err != nil {
		return "", fmt.Errorf("restored CA cannot sign delegations: %w", err)
	}
	return ca.Fingerprint(), nil
}
