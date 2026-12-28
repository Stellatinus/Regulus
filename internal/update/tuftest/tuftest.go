// Package tuftest builds a small signed TUF repository for tests, shaped like
// Sigstore's: consistent snapshots, one root rotation and a trusted_root.json
// target. It does not build delegations or serve HTTP, and no program imports
// it outside tests.
package tuftest

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/sigstore/sigstore/pkg/signature"
	"github.com/theupdateframework/go-tuf/v2/metadata"
)

// BaseURL is the address the fake repository answers under.
const BaseURL = "https://tuf.test.invalid"

// Repo is a fake TUF repository. It is a go-tuf fetcher.
type Repo struct {
	// Root1 is the first root, the one a client is built with.
	Root1 []byte
	// Files are the published files under their request names.
	Files map[string][]byte

	timestamp key // signs timestamp.json
}

// PublishTimestamp replaces timestamp.json with the given version, signed by
// the key that the latest root names.
func (r *Repo) PublishTimestamp(t testing.TB, version int64) {
	t.Helper()
	ts := metadata.Timestamp(time.Now().UTC().Add(30 * 24 * time.Hour))
	ts.Signed.Version = version
	ts.Signed.Meta["snapshot.json"] = metadata.MetaFile(1)
	r.Files["timestamp.json"] = signed(t, ts, r.timestamp)
}

// DownloadFile implements fetcher.Fetcher.
func (r *Repo) DownloadFile(u string, _ int64, _ time.Duration) ([]byte, error) {
	if data, ok := r.Files[strings.TrimPrefix(u, BaseURL+"/")]; ok {
		return data, nil
	}
	return nil, &metadata.ErrDownloadHTTP{StatusCode: 404, URL: u}
}

type key struct {
	public *metadata.Key
	signer signature.Signer
}

func newKey(t testing.TB) key {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	public, err := metadata.KeyFromPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := signature.LoadECDSASignerVerifier(k, crypto.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	return key{public, signer}
}

func signed[T metadata.Roles](t testing.TB, m *metadata.Metadata[T], keys ...key) []byte {
	t.Helper()
	for _, k := range keys {
		if _, err := m.Sign(k.signer); err != nil {
			t.Fatal(err)
		}
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// New builds a repository whose root was rotated once (version 1 to 2, new keys
// for every role) with trustedRoot as the trusted_root.json target. With
// forgeRoot2, version 2 is signed only by its own new key, so it does not chain
// from version 1.
func New(t testing.TB, trustedRoot []byte, forgeRoot2 bool) *Repo {
	t.Helper()
	expires := time.Now().UTC().Add(30 * 24 * time.Hour)

	newRoot := func(version int64, root, targets, snapshot, timestamp key) *metadata.Metadata[metadata.RootType] {
		r := metadata.Root(expires)
		r.Signed.Version = version
		r.Signed.ConsistentSnapshot = true
		for role, k := range map[string]key{
			metadata.ROOT: root, metadata.TARGETS: targets,
			metadata.SNAPSHOT: snapshot, metadata.TIMESTAMP: timestamp,
		} {
			if err := r.Signed.AddKey(k.public, role); err != nil {
				t.Fatal(err)
			}
		}
		return r
	}

	root1, targets1, snapshot1, timestamp1 := newKey(t), newKey(t), newKey(t), newKey(t)
	root2, targets2, snapshot2, timestamp2 := newKey(t), newKey(t), newKey(t), newKey(t)

	root1JSON := signed(t, newRoot(1, root1, targets1, snapshot1, timestamp1), root1)
	signers := []key{root1, root2}
	if forgeRoot2 {
		signers = []key{root2}
	}
	root2JSON := signed(t, newRoot(2, root2, targets2, snapshot2, timestamp2), signers...)

	target, err := metadata.TargetFile().FromBytes("trusted_root.json", trustedRoot, "sha256")
	if err != nil {
		t.Fatal(err)
	}
	targets := metadata.Targets(expires)
	targets.Signed.Targets["trusted_root.json"] = target
	snapshot := metadata.Snapshot(expires)
	snapshot.Signed.Meta["targets.json"] = metadata.MetaFile(1)

	hash := hex.EncodeToString(target.Hashes["sha256"])
	repo := &Repo{
		timestamp: timestamp2,
		Root1:     root1JSON,
		Files: map[string][]byte{
			"2.root.json":                            root2JSON,
			"1.snapshot.json":                        signed(t, snapshot, snapshot2),
			"1.targets.json":                         signed(t, targets, targets2),
			"targets/" + hash + ".trusted_root.json": trustedRoot,
		},
	}
	repo.PublishTimestamp(t, 1)
	return repo
}

// NewWithRotations builds a simulated TUF repository with `rotations`
// consecutive root rotations (root 1 -> ... -> root rotations+1) (#363).
func NewWithRotations(t testing.TB, trustedRoot []byte, rotations int) *Repo {
	t.Helper()
	if rotations < 1 {
		t.Fatalf("rotations must be >= 1, got %d", rotations)
	}
	expires := time.Now().UTC().Add(30 * 24 * time.Hour)
	newRoot := func(version int64, root, targets, snapshot, timestamp key) *metadata.Metadata[metadata.RootType] {
		r := metadata.Root(expires)
		r.Signed.Version = version
		r.Signed.ConsistentSnapshot = true
		for role, k := range map[string]key{
			metadata.ROOT: root, metadata.TARGETS: targets,
			metadata.SNAPSHOT: snapshot, metadata.TIMESTAMP: timestamp,
		} {
			if err := r.Signed.AddKey(k.public, role); err != nil {
				t.Fatal(err)
			}
		}
		return r
	}

	prevRoot, prevTargets, prevSnapshot, prevTimestamp := newKey(t), newKey(t), newKey(t), newKey(t)
	root1JSON := signed(t, newRoot(1, prevRoot, prevTargets, prevSnapshot, prevTimestamp), prevRoot)
	files := map[string][]byte{}

	for v := 2; v <= rotations+1; v++ {
		nextRoot, nextTargets, nextSnapshot, nextTimestamp := newKey(t), newKey(t), newKey(t), newKey(t)
		rJSON := signed(t, newRoot(int64(v), nextRoot, nextTargets, nextSnapshot, nextTimestamp), prevRoot, nextRoot)
		files[strings.Replace("N.root.json", "N", itoa(v), 1)] = rJSON
		prevRoot, prevTargets, prevSnapshot, prevTimestamp = nextRoot, nextTargets, nextSnapshot, nextTimestamp
	}

	target, err := metadata.TargetFile().FromBytes("trusted_root.json", trustedRoot, "sha256")
	if err != nil {
		t.Fatal(err)
	}
	targets := metadata.Targets(expires)
	targets.Signed.Targets["trusted_root.json"] = target
	snapshot := metadata.Snapshot(expires)
	snapshot.Signed.Meta["targets.json"] = metadata.MetaFile(1)

	hash := hex.EncodeToString(target.Hashes["sha256"])
	files["1.snapshot.json"] = signed(t, snapshot, prevSnapshot)
	files["1.targets.json"] = signed(t, targets, prevTargets)
	files["targets/"+hash+".trusted_root.json"] = trustedRoot

	repo := &Repo{
		timestamp: prevTimestamp,
		Root1:     root1JSON,
		Files:     files,
	}
	repo.PublishTimestamp(t, 1)
	return repo
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
