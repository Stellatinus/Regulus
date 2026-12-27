package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
	"github.com/theupdateframework/go-tuf/v2/metadata"
	"github.com/theupdateframework/go-tuf/v2/metadata/fetcher"
)

// Size bounds for TUF metadata relayed from the hub to offline agents (ENG-6,
// #363). The total stays well under gRPC's default 4 MiB receive limit, which
// an agent keeps.
const (
	MaxTufFiles      = 64
	MaxTufFileBytes  = 512 << 10 // 512 KiB per file
	MaxTufTotalBytes = 3 << 20   // 3 MiB total
)

// MinRelayRootVersion is the oldest TUF root that a binary asking for the relay
// can embed (the root of the first releases with FetchTufMetadata): the hub
// relays every root after it, also those older than its own. It is never raised
// while such a binary may still be served.
const MinRelayRootVersion = 16

const (
	mirrorTTL      = time.Hour
	mirrorErrorTTL = 5 * time.Minute
	relayBaseURL   = "https://tuf-relay.local"
)

// TufFile is one TUF metadata or target file relayed from the hub, under the
// name a TUF client requests it by.
type TufFile struct {
	Path string
	Data []byte
}

// TufMirror is the hub's side of the relay. It reads Sigstore's TUF repository
// with no disk cache and keeps what it downloaded under the request names: the
// cache that go-tuf writes holds only the latest root.json and no versioned
// names, so it cannot be relayed. The zero value reads the public repository.
type TufMirror struct {
	Upstream fetcher.Fetcher // nil: HTTPS
	BaseURL  string          // empty: tuf.DefaultMirror
	Root     []byte          // nil: the TUF root embedded in this binary
	Floor    int64           // zero: MinRelayRootVersion

	mu    sync.Mutex
	files []TufFile
	err   error
	until time.Time
}

// Files returns the relay set, asking the repository again when it is older
// than an hour. When the repository cannot be reached it returns the last set
// that was read (an agent refuses it once it expires), or the error.
func (m *TufMirror) Files(ctx context.Context) ([]TufFile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if time.Now().Before(m.until) {
		return m.files, m.err
	}
	files, err := m.read(ctx)
	switch {
	case err == nil:
		m.files, m.err, m.until = files, nil, time.Now().Add(mirrorTTL)
	case ctx.Err() != nil:
		return nil, err // the caller went away: nothing is learnt
	default:
		if m.files == nil {
			m.err = err
		}
		m.until = time.Now().Add(mirrorErrorTTL)
	}
	return m.files, m.err
}

func (m *TufMirror) read(ctx context.Context) ([]TufFile, error) {
	base, anchor, floor := m.BaseURL, m.Root, m.Floor
	if base == "" {
		base = tuf.DefaultMirror
	}
	if anchor == nil {
		anchor = tuf.DefaultRoot()
	}
	if floor == 0 {
		floor = MinRelayRootVersion
	}
	upstream := m.Upstream
	if upstream == nil {
		upstream = tuf.DefaultOptions().Fetcher
	}
	version, err := rootVersion(anchor)
	if err != nil {
		return nil, err
	}

	rec := &recorder{upstream: upstream, prefix: base + "/", files: map[string][]byte{}}
	ctx, cancel := context.WithTimeout(ctx, trustFetchTimeout)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		opts := tuf.DefaultOptions().WithContext(ctx).WithFetcher(rec).
			WithRoot(anchor).WithRepositoryBaseURL(base).WithDisableLocalCache()
		if _, err := root.FetchTrustedRootWithOptions(opts); err != nil {
			done <- err
			return
		}
		// The roots up to this hub's own are not asked for by its client.
		for v := floor + 1; v <= version; v++ {
			if _, err := rec.DownloadFile(fmt.Sprintf("%s%d.root.json", rec.prefix, v), MaxTufFileBytes, 0); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil {
			return nil, fmt.Errorf("read the Sigstore TUF repository: %w", err)
		}
	case <-ctx.Done():
		return nil, fmt.Errorf("read the Sigstore TUF repository: %w", ctx.Err())
	}

	var files []TufFile
	for _, name := range slices.Sorted(maps.Keys(rec.files)) {
		files = append(files, TufFile{Path: name, Data: rec.files[name]})
	}
	if _, err := NewRelayFetcher(files); err != nil {
		return nil, err
	}
	return files, nil
}

func rootVersion(data []byte) (int64, error) {
	r, err := metadata.Root().FromBytes(data)
	if err != nil {
		return 0, fmt.Errorf("TUF root: %w", err)
	}
	return r.Signed.Version, nil
}

// recorder passes downloads through and keeps what succeeded.
type recorder struct {
	upstream fetcher.Fetcher
	prefix   string
	files    map[string][]byte // read only after the goroutine that fills it is done
}

func (r *recorder) DownloadFile(url string, maxLength int64, timeout time.Duration) ([]byte, error) {
	data, err := r.upstream.DownloadFile(url, maxLength, timeout)
	if err == nil {
		r.files[strings.TrimPrefix(url, r.prefix)] = data
	}
	return data, err
}

func isAllowedTufRelPath(rel string) bool {
	return rel != "" && rel == path.Clean(rel) && !strings.HasPrefix(rel, "/") &&
		!strings.Contains(rel, "..") && strings.HasSuffix(rel, ".json")
}

// RelayFetcher implements go-tuf's fetcher.Fetcher over an in-memory map of
// relayed TUF files, never making network requests (#363).
type RelayFetcher struct {
	files map[string][]byte
}

// NewRelayFetcher validates bounds on files and constructs a RelayFetcher.
func NewRelayFetcher(files []TufFile) (*RelayFetcher, error) {
	if len(files) > MaxTufFiles {
		return nil, fmt.Errorf("tuf relay exceeds %d files", MaxTufFiles)
	}
	m := make(map[string][]byte, len(files))
	var total int64
	for _, f := range files {
		if !isAllowedTufRelPath(f.Path) {
			return nil, fmt.Errorf("invalid tuf file path %q", f.Path)
		}
		if len(f.Data) > MaxTufFileBytes {
			return nil, fmt.Errorf("tuf file %q exceeds %d bytes", f.Path, MaxTufFileBytes)
		}
		total += int64(len(f.Data))
		if total > MaxTufTotalBytes {
			return nil, fmt.Errorf("tuf relay exceeds %d bytes", MaxTufTotalBytes)
		}
		m[f.Path] = f.Data
	}
	return &RelayFetcher{files: m}, nil
}

// DownloadFile serves a relayed file by its request name, enforcing maxLength.
func (r *RelayFetcher) DownloadFile(url string, maxLength int64, _ time.Duration) ([]byte, error) {
	name := strings.TrimPrefix(url, relayBaseURL+"/")
	data, ok := r.files[name]
	if !ok {
		return nil, &metadata.ErrDownloadHTTP{StatusCode: 404, URL: url}
	}
	if maxLength > 0 && int64(len(data)) > maxLength {
		return nil, fmt.Errorf("tuf file %s exceeds max length %d", name, maxLength)
	}
	return data, nil
}

// VerifyRelayedTrustedRoot verifies relayed TUF metadata against anchor (nil:
// the TUF root embedded in this binary) and returns the verified Sigstore
// trusted root (#363, decision 0214). cacheDir keeps what was verified, so that
// older metadata relayed later is refused; empty keeps nothing.
func VerifyRelayedTrustedRoot(ctx context.Context, anchor []byte, files []TufFile, cacheDir string) (*root.TrustedRoot, error) {
	if len(files) == 0 {
		return nil, errors.New("no relayed TUF metadata")
	}
	relay, err := NewRelayFetcher(files)
	if err != nil {
		return nil, err
	}
	opts := tuf.DefaultOptions().
		WithContext(ctx).
		WithFetcher(relay).
		WithRepositoryBaseURL(relayBaseURL)
	if len(anchor) > 0 {
		opts = opts.WithRoot(anchor)
	}
	if cacheDir != "" {
		opts = opts.WithCachePath(cacheDir)
	} else {
		opts = opts.WithDisableLocalCache()
	}
	return root.FetchTrustedRootWithOptions(opts)
}

// RelayedTrust is the trust source of an agent that may have no internet. It
// asks Sigstore itself first, as PublicTrust does, so a hub cannot hold back a
// machine that can see for itself; then it verifies the metadata the hub
// relays; then it uses the snapshot embedded in the binary and says so.
type RelayedTrust struct {
	CacheDir string
	Root     []byte // nil: the TUF root embedded in this binary
	// Fetch asks the hub for its relay set; nil asks nothing.
	Fetch func(ctx context.Context) ([]TufFile, error)
	// Report is that of PublicTrustReporting.
	Report func(TrustState)
	// Refused is told why what the hub relayed was not used.
	Refused func(error)
}

// Source returns the TrustSource.
func (r RelayedTrust) Source() TrustSource {
	return trustSource(func(ctx context.Context) (*root.TrustedRoot, error) {
		tr, direct := fetchTrustedRootFunc(ctx, r.CacheDir)
		if direct == nil || r.Fetch == nil {
			return tr, direct
		}
		fetchCtx, cancel := context.WithTimeout(ctx, trustFetchTimeout)
		defer cancel()
		files, err := r.Fetch(fetchCtx)
		if err == nil {
			if len(files) == 0 {
				return nil, direct
			}
			if tr, err = VerifyRelayedTrustedRoot(ctx, r.Root, files, r.CacheDir); err == nil {
				return tr, nil
			}
		}
		if r.Refused != nil {
			r.Refused(err)
		}
		return nil, fmt.Errorf("%w; the metadata of the hub was not usable: %v", direct, err)
	}, r.Report)
}

const (
	relayedTufName = "relayed-tuf.json"
	// MaxRelayedTufJSONBytes bounds the JSON encoding of relayed TUF files
	// (up to MaxTufTotalBytes of base64-encoded payloads plus file names, ENG-6).
	MaxRelayedTufJSONBytes = MaxTufTotalBytes*2 + 64<<10
)

// WriteRelayedTuf saves relayed TUF metadata in dir so the root helper can
// verify it as untrusted input against its own embedded root (#1124).
func WriteRelayedTuf(dir string, files []TufFile) error {
	if _, err := NewRelayFetcher(files); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, relayedTufName), files, 0o600)
}

// ReadRelayedTuf reads relayed TUF metadata from dir as untrusted input
// (regular file, bounded size, bounded file count, valid relative paths;
// ARCH-4, ENG-6).
func ReadRelayedTuf(dir string) ([]TufFile, error) {
	p := filepath.Join(dir, relayedTufName)
	f, err := openRegular(p)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > MaxRelayedTufJSONBytes {
		return nil, fmt.Errorf("relayed TUF file exceeds %d bytes", MaxRelayedTufJSONBytes)
	}
	var files []TufFile
	if err := json.NewDecoder(limited(f, MaxRelayedTufJSONBytes)).Decode(&files); err != nil {
		return nil, fmt.Errorf("decode relayed TUF metadata: %w", err)
	}
	if _, err := NewRelayFetcher(files); err != nil {
		return nil, err
	}
	return files, nil
}

// HelperTrust returns the TrustSource used by the root helper (#1124): it
// reads the TUF metadata under ApplyDir(dataDir) as untrusted input, verifies
// the chain from rootAnchor (nil: the TUF root embedded in this binary), and
// keeps only what it verified in its own root-owned cache (stateDir/tuf).
func HelperTrust(stateDir, dataDir string, rootAnchor []byte) TrustSource {
	return RelayedTrust{
		CacheDir: filepath.Join(stateDir, "tuf"),
		Root:     rootAnchor,
		Fetch: func(context.Context) ([]TufFile, error) {
			return ReadRelayedTuf(ApplyDir(dataDir))
		},
	}.Source()
}
