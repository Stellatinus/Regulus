package update

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
	"github.com/theupdateframework/go-tuf/v2/metadata"
)

// Size bounds for TUF metadata relayed from the hub to offline agents (ENG-6, #363).
const (
	MaxTufFiles      = 64
	MaxTufFileBytes  = 512 << 10 // 512 KiB per file
	MaxTufTotalBytes = 4 << 20   // 4 MiB total
)

// TufFile is one TUF metadata or target file relayed from the hub.
type TufFile struct {
	Path string
	Data []byte
}

// CollectTufMetadata reads cached TUF metadata files from cacheDir within
// MaxTufFiles, MaxTufFileBytes, and MaxTufTotalBytes bounds.
func CollectTufMetadata(cacheDir string) ([]TufFile, error) {
	if cacheDir == "" {
		return nil, nil
	}
	info, err := os.Stat(cacheDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("stat tuf cache: %w", err)
	}
	if !info.IsDir() {
		return nil, errors.New("tuf cache path is not a directory")
	}

	var files []TufFile
	var total int64
	err = filepath.WalkDir(cacheDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, err := filepath.Rel(cacheDir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !isAllowedTufRelPath(rel) {
			return nil
		}
		if len(files) >= MaxTufFiles {
			return fmt.Errorf("tuf cache exceeds %d files", MaxTufFiles)
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if fi.Size() > MaxTufFileBytes {
			return fmt.Errorf("tuf file %s exceeds %d bytes", rel, MaxTufFileBytes)
		}
		if total+fi.Size() > MaxTufTotalBytes {
			return fmt.Errorf("tuf metadata exceeds %d bytes", MaxTufTotalBytes)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		total += int64(len(data))
		files = append(files, TufFile{Path: rel, Data: data})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

func isAllowedTufRelPath(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "..") {
		return false
	}
	return strings.HasSuffix(rel, ".json")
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
		clean := path.Clean(strings.TrimPrefix(f.Path, "/"))
		if !isAllowedTufRelPath(clean) {
			return nil, fmt.Errorf("invalid tuf file path %q", f.Path)
		}
		if len(f.Data) > MaxTufFileBytes {
			return nil, fmt.Errorf("tuf file %q exceeds %d bytes", clean, MaxTufFileBytes)
		}
		total += int64(len(f.Data))
		if total > MaxTufTotalBytes {
			return nil, fmt.Errorf("tuf relay exceeds %d bytes", MaxTufTotalBytes)
		}
		m[clean] = f.Data
	}
	return &RelayFetcher{files: m}, nil
}

// DownloadFile serves a TUF file from the relayed map, enforcing maxLength.
func (r *RelayFetcher) DownloadFile(urlPath string, maxLength int64, _ time.Duration) ([]byte, error) {
	rel := urlPath
	if u, err := url.Parse(urlPath); err == nil && u.Path != "" {
		rel = u.Path
	}
	rel = strings.TrimPrefix(path.Clean(rel), "/")
	if data, ok := r.files[rel]; ok {
		if maxLength > 0 && int64(len(data)) > maxLength {
			return nil, fmt.Errorf("tuf file %s exceeds max length %d", rel, maxLength)
		}
		return data, nil
	}
	// Try matching by base filename when URL includes a repository prefix or
	// consistent-snapshot hash prefix (e.g. "<hash>.trusted_root.json").
	base := path.Base(rel)
	if data, ok := r.files[base]; ok {
		if maxLength > 0 && int64(len(data)) > maxLength {
			return nil, fmt.Errorf("tuf file %s exceeds max length %d", base, maxLength)
		}
		return data, nil
	}
	if data, ok := r.files["targets/"+base]; ok {
		if maxLength > 0 && int64(len(data)) > maxLength {
			return nil, fmt.Errorf("tuf file targets/%s exceeds max length %d", base, maxLength)
		}
		return data, nil
	}
	return nil, &metadata.ErrDownloadHTTP{StatusCode: 404, URL: urlPath}
}

// VerifyRelayedTrustedRoot verifies relayed TUF metadata against embeddedRoot
// (using tuf.DefaultOptions().Root if embeddedRoot is nil) and returns the
// verified Sigstore TrustedRoot (#363, decision 0214).
func VerifyRelayedTrustedRoot(ctx context.Context, embeddedRoot []byte, files []TufFile, cacheDir string) (*root.TrustedRoot, error) {
	if len(files) == 0 {
		return nil, errors.New("no relayed TUF metadata")
	}
	fetcher, err := NewRelayFetcher(files)
	if err != nil {
		return nil, err
	}
	opts := tuf.DefaultOptions().
		WithContext(ctx).
		WithFetcher(fetcher).
		WithRepositoryBaseURL("https://tuf-relay.local")
	if len(embeddedRoot) > 0 {
		opts = opts.WithRoot(embeddedRoot)
	}
	if cacheDir != "" {
		opts = opts.WithCachePath(cacheDir)
	} else {
		opts = opts.WithDisableLocalCache()
	}
	return root.FetchTrustedRootWithOptions(opts)
}

// RelayedTrustSource returns a TrustSource for an offline agent: it asks fetch
// for the hub's relayed TUF metadata, verifies it against the embedded TUF root,
// and falls back to the embedded trusted_root.json snapshot (reporting
// TrustState{Embedded: true}) when the hub has nothing newer (#363).
func RelayedTrustSource(cacheDir string, fetch func(ctx context.Context) ([]TufFile, error), report func(TrustState)) TrustSource {
	fallback := PublicTrustReporting(cacheDir, report)
	return func(ctx context.Context) (root.TrustedMaterial, error) {
		if fetch != nil {
			files, err := fetch(ctx)
			if err == nil && len(files) > 0 {
				tr, verr := VerifyRelayedTrustedRoot(ctx, nil, files, cacheDir)
				if verr == nil {
					if report != nil {
						report(TrustState{})
					}
					return tr, nil
				}
				// A forged or invalid TUF chain must NOT silently pass: surface the error.
				return nil, fmt.Errorf("verify relayed TUF metadata: %w", verr)
			}
		}
		return fallback(ctx)
	}
}
