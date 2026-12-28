package update

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
	"github.com/theupdateframework/go-tuf/v2/metadata"

	"github.com/CodexCircle/Regulus/internal/update/tuftest"
)

// testMirror is a hub's mirror of a fake repository.
func testMirror(repo *tuftest.Repo) *TufMirror {
	return &TufMirror{Upstream: repo, BaseURL: tuftest.BaseURL, Root: repo.Root1, Floor: 1}
}

func mirrorFiles(t *testing.T, repo *tuftest.Repo) []TufFile {
	t.Helper()
	files, err := testMirror(repo).Files(context.Background())
	if err != nil {
		t.Fatalf("Files: %v", err)
	}
	return files
}

func names(files []TufFile) map[string]bool {
	m := map[string]bool{}
	for _, f := range files {
		m[f.Path] = true
	}
	return m
}

// A real hub has a cache under <dir>/<mirror host>/ that holds only the latest
// root.json. The relay must not depend on it: it carries request names and
// every N.root.json.
func TestTufMirrorRecordsRequestNames(t *testing.T) {
	repo := tuftest.New(t, trustedRootJSON, false)

	// The same repository read with a disk cache, as the hub's own
	// verification does.
	cache := t.TempDir()
	opts := tuf.DefaultOptions().WithFetcher(repo).WithRoot(repo.Root1).
		WithRepositoryBaseURL(tuftest.BaseURL).WithCachePath(cache)
	if _, err := root.FetchTrustedRootWithOptions(opts); err != nil {
		t.Fatalf("hub fetch: %v", err)
	}

	files := mirrorFiles(t, repo)
	got := names(files)
	for name := range repo.Files {
		if !got[name] {
			t.Errorf("relay set lacks %s (has %v)", name, got)
		}
	}
	if len(got) != len(repo.Files) {
		t.Errorf("relay set = %v, want exactly the files of the repository", got)
	}
}

// An agent may have an older TUF root than the hub: the roots between the
// floor and the hub's own root are relayed too.
func TestTufMirrorRelaysRootsOlderThanTheHubs(t *testing.T) {
	repo := tuftest.New(t, trustedRootJSON, false)
	hub := &TufMirror{Upstream: repo, BaseURL: tuftest.BaseURL, Root: repo.Files["2.root.json"], Floor: 1}
	files, err := hub.Files(context.Background())
	if err != nil {
		t.Fatalf("Files: %v", err)
	}
	if !names(files)["2.root.json"] {
		t.Fatalf("relay set lacks 2.root.json: %v", names(files))
	}
	if _, err := VerifyRelayedTrustedRoot(context.Background(), repo.Root1, files, ""); err != nil {
		t.Fatalf("an agent with the older root: %v", err)
	}
}

func TestTufMirrorFloorIsNotAboveTheEmbeddedRoot(t *testing.T) {
	v, err := rootVersion(tuf.DefaultRoot())
	if err != nil || v < MinRelayRootVersion {
		t.Fatalf("embedded root version = %d, %v; floor = %d", v, err, MinRelayRootVersion)
	}
}

func TestTufMirrorWithoutUpstreamRelaysNothing(t *testing.T) {
	m := testMirror(&tuftest.Repo{Root1: tuftest.New(t, trustedRootJSON, false).Root1})
	if files, err := m.Files(context.Background()); err == nil || len(files) != 0 {
		t.Fatalf("files = %d, err = %v", len(files), err)
	}
}

func TestVerifyRelayedTrustedRootRotation(t *testing.T) {
	repo := tuftest.New(t, trustedRootJSON, false)
	for name, cache := range map[string]string{"without cache": "", "with cache": t.TempDir()} {
		for range 2 { // the second run reads the cache of the first
			tr, err := VerifyRelayedTrustedRoot(context.Background(), repo.Root1, mirrorFiles(t, repo), cache)
			if err != nil || tr == nil {
				t.Fatalf("%s: across rotation: %v", name, err)
			}
		}
	}
}

func relayFiles(repo *tuftest.Repo) []TufFile {
	var files []TufFile
	for name, data := range repo.Files {
		files = append(files, TufFile{Path: name, Data: data})
	}
	return files
}

func TestVerifyRelayedTrustedRootRefusesForgedChain(t *testing.T) {
	repo := tuftest.New(t, trustedRootJSON, true)
	if _, err := VerifyRelayedTrustedRoot(context.Background(), repo.Root1, relayFiles(repo), ""); err == nil {
		t.Fatal("expected forged 2.root.json not chaining from 1.root.json to be refused")
	}
}

// A hub that replays older metadata than the agent has verified is refused.
func TestVerifyRelayedTrustedRootRefusesRollback(t *testing.T) {
	repo := tuftest.New(t, trustedRootJSON, false)
	old := relayFiles(repo)
	repo.PublishTimestamp(t, 2)
	cache := t.TempDir()
	if _, err := VerifyRelayedTrustedRoot(context.Background(), repo.Root1, relayFiles(repo), cache); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyRelayedTrustedRoot(context.Background(), repo.Root1, old, cache); err == nil {
		t.Fatal("expected the older timestamp to be refused")
	}
}

// stubDirectFetch replaces the machine's own fetch from Sigstore.
func stubDirectFetch(t *testing.T, tr *root.TrustedRoot, err error) {
	t.Helper()
	orig := fetchTrustedRootFunc
	fetchTrustedRootFunc = func(context.Context, string) (*root.TrustedRoot, error) { return tr, err }
	t.Cleanup(func() { fetchTrustedRootFunc = orig })
}

type trustRun struct {
	states  []TrustState
	refused []error
}

func runTrust(t *testing.T, anchor []byte, fetch func(context.Context) ([]TufFile, error)) (trustRun, root.TrustedMaterial) {
	t.Helper()
	var run trustRun
	src := RelayedTrust{
		Root:    anchor,
		Fetch:   fetch,
		Report:  func(st TrustState) { run.states = append(run.states, st) },
		Refused: func(err error) { run.refused = append(run.refused, err) },
	}.Source()
	mat, err := src(context.Background())
	if err != nil {
		t.Fatalf("Source: %v", err)
	}
	return run, mat
}

func TestRelayedTrustUsesTheHubWhenOffline(t *testing.T) {
	stubDirectFetch(t, nil, errors.New("offline"))
	repo := tuftest.New(t, trustedRootJSON, false)
	run, mat := runTrust(t, repo.Root1, func(context.Context) ([]TufFile, error) { return relayFiles(repo), nil })
	if mat == nil || len(run.states) != 0 || len(run.refused) != 0 {
		t.Fatalf("material = %v, run = %+v", mat, run)
	}
}

// A machine that reaches Sigstore takes the root from Sigstore: a hub could
// otherwise hold it back on an older, not yet expired, set of metadata.
func TestRelayedTrustPrefersTheMachinesOwnFetch(t *testing.T) {
	direct, err := root.NewTrustedRootFromJSON(trustedRootJSON)
	if err != nil {
		t.Fatal(err)
	}
	stubDirectFetch(t, direct, nil)
	asked := false
	_, mat := runTrust(t, nil, func(context.Context) ([]TufFile, error) { asked = true; return nil, nil })
	if asked || mat != root.TrustedMaterial(direct) {
		t.Fatalf("hub asked = %v, material = %v", asked, mat)
	}
}

func TestRelayedTrustFallsBack(t *testing.T) {
	forged := tuftest.New(t, trustedRootJSON, true)
	oversized := []TufFile{{Path: "timestamp.json", Data: make([]byte, MaxTufFileBytes+1)}}
	cases := map[string]struct {
		files   []TufFile
		err     error
		refused bool
	}{
		"nothing to relay": {},
		"old hub":          {err: errors.New("unimplemented"), refused: true},
		"forged chain":     {files: relayFiles(forged), refused: true},
		"over the bounds":  {files: oversized, refused: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			stubDirectFetch(t, nil, errors.New("offline"))
			run, mat := runTrust(t, forged.Root1, func(context.Context) ([]TufFile, error) { return c.files, c.err })
			if mat == nil || len(run.states) != 1 || !run.states[0].Embedded {
				t.Fatalf("material = %v, states = %+v", mat, run.states)
			}
			if got := len(run.refused) > 0; got != c.refused {
				t.Fatalf("refused = %v", run.refused)
			}
		})
	}
}

func TestRelayFetcherServesExactNamesOnly(t *testing.T) {
	f, err := NewRelayFetcher([]TufFile{{Path: "targets/abc.trusted_root.json", Data: []byte("{}")}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.DownloadFile(relayBaseURL+"/targets/abc.trusted_root.json", 10, 0); err != nil {
		t.Fatal(err)
	}
	var missing *metadata.ErrDownloadHTTP
	if _, err := f.DownloadFile(relayBaseURL+"/abc.trusted_root.json", 10, 0); !errors.As(err, &missing) {
		t.Fatalf("err = %v, want 404", err)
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

func TestHelperTrustVerifiesRotatedChainFromEmbeddedRoot(t *testing.T) {
	stubDirectFetch(t, nil, errors.New("offline"))
	repo := tuftest.New(t, trustedRootJSON, false)
	dataDir := t.TempDir()
	stateDir := t.TempDir()

	if err := WriteRelayedTuf(ApplyDir(dataDir), mirrorFiles(t, repo)); err != nil {
		t.Fatalf("WriteRelayedTuf: %v", err)
	}
	mat, err := HelperTrust(stateDir, dataDir, repo.Root1)(context.Background())
	if err != nil {
		t.Fatalf("HelperTrust: %v", err)
	}
	if mat == nil {
		t.Fatal("HelperTrust returned nil TrustedMaterial")
	}
	if _, err := os.Stat(filepath.Join(stateDir, "tuf")); err != nil {
		t.Fatalf("root-owned tuf cache was not populated: %v", err)
	}
}

func TestHelperTrustRefusesForgedAndOversizedMetadata(t *testing.T) {
	stubDirectFetch(t, nil, errors.New("offline"))
	realRepo := tuftest.New(t, trustedRootJSON, false)
	forgedRepo := tuftest.New(t, trustedRootJSON, true)

	t.Run("forged chain from agent user", func(t *testing.T) {
		dataDir := t.TempDir()
		stateDir := t.TempDir()
		if err := WriteRelayedTuf(ApplyDir(dataDir), relayFiles(forgedRepo)); err != nil {
			t.Fatalf("WriteRelayedTuf: %v", err)
		}
		files, err := ReadRelayedTuf(ApplyDir(dataDir))
		if err != nil {
			t.Fatalf("ReadRelayedTuf: %v", err)
		}
		if _, err := VerifyRelayedTrustedRoot(context.Background(), realRepo.Root1, files, filepath.Join(stateDir, "tuf")); err == nil {
			t.Fatal("expected forged chain to be refused")
		}
	})

	t.Run("oversized relayed-tuf.json", func(t *testing.T) {
		dataDir := t.TempDir()
		applyDir := ApplyDir(dataDir)
		if err := os.MkdirAll(applyDir, 0o700); err != nil {
			t.Fatal(err)
		}
		big := make([]byte, MaxRelayedTufJSONBytes+1)
		if err := os.WriteFile(filepath.Join(applyDir, relayedTufName), big, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadRelayedTuf(applyDir); err == nil {
			t.Fatal("expected oversized relayed-tuf.json to be refused")
		}
	})

	t.Run("symlink relayed-tuf.json", func(t *testing.T) {
		dataDir := t.TempDir()
		applyDir := ApplyDir(dataDir)
		if err := os.MkdirAll(applyDir, 0o700); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(t.TempDir(), "target.json")
		if err := os.WriteFile(target, []byte("[]"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(applyDir, relayedTufName)); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadRelayedTuf(applyDir); err == nil {
			t.Fatal("expected symlink relayed-tuf.json to be refused")
		}
	})
}

func TestVerifyRelayedTrustedRootRotationWindow(t *testing.T) {
	// The relay carries one file per rotation plus timestamp, snapshot, targets
	// and trusted_root.json, so MaxTufFiles (64) leaves room for 60 rotations.
	const maxRotations = MaxTufFiles - 4
	repo := tuftest.NewWithRotations(t, trustedRootJSON, maxRotations)
	tr, err := VerifyRelayedTrustedRoot(context.Background(), repo.Root1, relayFiles(repo), t.TempDir())
	if err != nil || tr == nil {
		t.Fatalf("VerifyRelayedTrustedRoot across %d rotations: %v", maxRotations, err)
	}

	// One more rotation is one file too many (ENG-6).
	over := tuftest.NewWithRotations(t, trustedRootJSON, maxRotations+1)
	_, err = VerifyRelayedTrustedRoot(context.Background(), over.Root1, relayFiles(over), "")
	if err == nil || !strings.Contains(err.Error(), "exceeds 64 files") {
		t.Fatalf("over the file cap: err = %v", err)
	}
}
