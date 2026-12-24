package update

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore/pkg/signature"
	"github.com/theupdateframework/go-tuf/v2/metadata"
)

// buildFakeTufRepo creates a signed TUF repository with 1.root.json -> 2.root.json
// (key rotation) and a trusted_root.json target signed under the rotated targets key.
// If forgeRoot2 is true, 2.root.json is signed only by an untrusted key (breaking the chain).
func buildFakeTufRepo(t *testing.T, forgeRoot2 bool) (root1JSON []byte, files []TufFile) {
	t.Helper()
	now := time.Now().UTC()
	exp := now.Add(30 * 24 * time.Hour)

	genKey := func() (*ecdsa.PrivateKey, *metadata.Key, signature.Signer) {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatalf("GenerateKey: %v", err)
		}
		mk, err := metadata.KeyFromPublicKey(&k.PublicKey)
		if err != nil {
			t.Fatalf("KeyFromPublicKey: %v", err)
		}
		s, err := signature.LoadECDSASignerVerifier(k, crypto.SHA256)
		if err != nil {
			t.Fatalf("LoadECDSASignerVerifier: %v", err)
		}
		return k, mk, s
	}

	_, root1Pub, root1Signer := genKey()
	_, root2Pub, root2Signer := genKey()
	_, targetsPub, targetsSigner := genKey()
	_, snapshotPub, snapshotSigner := genKey()
	_, tsPub, tsSigner := genKey()
	_, roguePub, rogueSigner := genKey()

	// 1.root.json (embedded in the agent binary)
	r1 := metadata.Root(exp)
	r1.Signed.Version = 1
	r1.Signed.ConsistentSnapshot = false
	for _, role := range []string{"root", "targets", "snapshot", "timestamp"} {
		_ = r1.Signed.AddKey(root1Pub, role)
	}
	if _, err := r1.Sign(root1Signer); err != nil {
		t.Fatalf("sign root1: %v", err)
	}
	r1Bytes, err := json.Marshal(r1)
	if err != nil {
		t.Fatalf("marshal root1: %v", err)
	}

	// 2.root.json (rotated root: new keys for targets, snapshot, timestamp)
	r2 := metadata.Root(exp)
	r2.Signed.Version = 2
	r2.Signed.ConsistentSnapshot = false
	if forgeRoot2 {
		_ = r2.Signed.AddKey(roguePub, "root")
		_ = r2.Signed.AddKey(targetsPub, "targets")
		_ = r2.Signed.AddKey(snapshotPub, "snapshot")
		_ = r2.Signed.AddKey(tsPub, "timestamp")
		if _, err := r2.Sign(rogueSigner); err != nil {
			t.Fatalf("sign forged root2: %v", err)
		}
	} else {
		_ = r2.Signed.AddKey(root2Pub, "root")
		_ = r2.Signed.AddKey(targetsPub, "targets")
		_ = r2.Signed.AddKey(snapshotPub, "snapshot")
		_ = r2.Signed.AddKey(tsPub, "timestamp")
		// Threshold 1: must be signed by root1 (previous root) and root2 (new root).
		if _, err := r2.Sign(root1Signer); err != nil {
			t.Fatalf("sign root2 with root1: %v", err)
		}
		if _, err := r2.Sign(root2Signer); err != nil {
			t.Fatalf("sign root2 with root2: %v", err)
		}
	}
	r2Bytes, err := json.Marshal(r2)
	if err != nil {
		t.Fatalf("marshal root2: %v", err)
	}

	// Target: trusted_root.json
	sum := sha256.Sum256(trustedRootJSON)
	tf, err := metadata.TargetFile().FromBytes("trusted_root.json", trustedRootJSON, "sha256")
	if err != nil {
		t.Fatalf("TargetFile: %v", err)
	}
	_ = sum
	tg := metadata.Targets(exp)
	tg.Signed.Version = 1
	tg.Signed.Targets["trusted_root.json"] = tf
	if _, err := tg.Sign(targetsSigner); err != nil {
		t.Fatalf("sign targets: %v", err)
	}
	tgBytes, err := json.Marshal(tg)
	if err != nil {
		t.Fatalf("marshal targets: %v", err)
	}

	sn := metadata.Snapshot(exp)
	sn.Signed.Version = 1
	sn.Signed.Meta["targets.json"] = metadata.MetaFile(1)
	if _, err := sn.Sign(snapshotSigner); err != nil {
		t.Fatalf("sign snapshot: %v", err)
	}
	snBytes, err := json.Marshal(sn)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}

	ts := metadata.Timestamp(exp)
	ts.Signed.Version = 1
	ts.Signed.Meta["snapshot.json"] = metadata.MetaFile(1)
	if _, err := ts.Sign(tsSigner); err != nil {
		t.Fatalf("sign timestamp: %v", err)
	}
	tsBytes, err := json.Marshal(ts)
	if err != nil {
		t.Fatalf("marshal timestamp: %v", err)
	}

	return r1Bytes, []TufFile{
		{Path: "1.root.json", Data: r1Bytes},
		{Path: "2.root.json", Data: r2Bytes},
		{Path: "targets.json", Data: tgBytes},
		{Path: "snapshot.json", Data: snBytes},
		{Path: "timestamp.json", Data: tsBytes},
		{Path: "targets/trusted_root.json", Data: trustedRootJSON},
	}
}

func TestVerifyRelayedTrustedRootRotation(t *testing.T) {
	root1, files := buildFakeTufRepo(t, false)
	tr, err := VerifyRelayedTrustedRoot(context.Background(), root1, files, "")
	if err != nil {
		t.Fatalf("VerifyRelayedTrustedRoot across rotation: %v", err)
	}
	if tr == nil {
		t.Fatal("expected non-nil TrustedRoot")
	}
}

func TestVerifyRelayedTrustedRootRefusesForgedChain(t *testing.T) {
	root1, forgedFiles := buildFakeTufRepo(t, true)
	_, err := VerifyRelayedTrustedRoot(context.Background(), root1, forgedFiles, "")
	if err == nil {
		t.Fatal("expected forged 2.root.json not chaining from 1.root.json to be refused")
	}
}

func TestRelayedTrustSourceFallbackWhenEmpty(t *testing.T) {
	orig := fetchTrustedRootFunc
	fetchTrustedRootFunc = func(context.Context, string) (*root.TrustedRoot, error) {
		return nil, errors.New("offline")
	}
	defer func() { fetchTrustedRootFunc = orig }()

	var states []TrustState
	src := RelayedTrustSource("", func(context.Context) ([]TufFile, error) {
		return nil, nil
	}, func(st TrustState) {
		states = append(states, st)
	})
	mat, err := src(context.Background())
	if err != nil {
		t.Fatalf("RelayedTrustSource fallback: %v", err)
	}
	if mat == nil {
		t.Fatal("expected embedded fallback material")
	}
	if len(states) != 1 || !states[0].Embedded {
		t.Fatalf("expected Embedded=true fallback state, got %+v", states)
	}
}

func TestRelayFetcherBounds(t *testing.T) {
	tooMany := make([]TufFile, MaxTufFiles+1)
	for i := range tooMany {
		tooMany[i] = TufFile{Path: "1.root.json", Data: []byte("{}")}
	}
	if _, err := NewRelayFetcher(tooMany); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("expected file count bound error, got %v", err)
	}
	if _, err := NewRelayFetcher([]TufFile{{Path: "../etc/passwd.json", Data: []byte("{}")}}); err == nil {
		t.Fatal("expected path traversal refusal")
	}
	if _, err := NewRelayFetcher([]TufFile{{Path: "big.json", Data: make([]byte, MaxTufFileBytes+1)}}); err == nil {
		t.Fatal("expected file size bound error")
	}
}
