package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/update"
)

// MaxAppPackage bounds the compressed package of an app of the store (#807).
// An app manifest tarball is text (typically a few KiB); 2 MiB leaves ample
// room while preventing the helper from reading unbounded input.
const MaxAppPackage = 2 << 20

// AppsStageDir is where the hub (or node agent) stages a store app's signed
// index, Sigstore bundle and package tarball for the root helper to verify
// again (#807).
func AppsStageDir(dataDir string) string { return filepath.Join(dataDir, "apps-store") }

func appStagedDir(dataDir, id, version string) string {
	return filepath.Join(AppsStageDir(dataDir), id+"_"+version)
}

// StageApp writes the signed index, its Sigstore bundle and the verified
// package tarball into AppsStageDir/<id>_<version>/ so `regulus apps-apply`
// can re-verify signature, anti-rollback and SHA-256 itself (#807).
func StageApp(dataDir, id, version string, indexJSON, bundle, pkgTGZ []byte) error {
	if !idRE.MatchString(id) || len(id) < 2 || len(id) > 40 {
		return fmt.Errorf("%q is not an app id", id)
	}
	if _, err := update.ParseVersion(version); err != nil || strings.HasPrefix(version, "v") {
		return fmt.Errorf("%q is not an app version", version)
	}
	if len(indexJSON) == 0 || len(bundle) == 0 || len(pkgTGZ) == 0 {
		return errors.New("signed index, signature bundle and package are all required")
	}
	sdir := appStagedDir(dataDir, id, version)
	_ = os.RemoveAll(sdir)
	if err := os.MkdirAll(sdir, 0o750); err != nil {
		return fmt.Errorf("cannot create app stage directory: %w", err)
	}
	for name, body := range map[string][]byte{
		stagedIndex:   indexJSON,
		stagedBundle:  bundle,
		stagedPackage: pkgTGZ,
	} {
		if err := writeBytesAtomic(filepath.Join(sdir, name), body, 0o600); err != nil {
			_ = os.RemoveAll(sdir)
			return fmt.Errorf("cannot stage %s: %w", name, err)
		}
	}
	return nil
}

func writeBytesAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// AppVerifier is the root helper's verifier for apps installed or updated from
// the store (#807). It trusts nothing staged by the hub or agent: it verifies
// the Sigstore bundle against the pinned source identity, enforces index
// freshness and anti-rollback via StateDir, verifies the package size and
// SHA-256 against the signed index, and extracts <id>/app.yaml.
type AppVerifier struct {
	DataDir  string
	StateDir string
	Sources  []Source
	Verifier Verifier
	Version  string
	Now      func() time.Time
}

func (a *AppVerifier) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *AppVerifier) source(name string) (Source, bool) {
	for _, s := range append(DefaultAppSources(), a.Sources...) {
		if s.Name == name {
			return s, true
		}
	}
	return Source{}, false
}

// VerifyStagedApp verifies the staged signed index, Sigstore bundle and
// package tarball for source/id@version and returns the raw app.yaml text. The
// returned code is one of CodeUnknownSource, CodeNotVerified, CodeBadRequest,
// CodeIncompatible, CodeYanked, CodeChecksum or CodeBadManifest.
func (a *AppVerifier) VerifyStagedApp(ctx context.Context, source, id, version string) (string, string, error) {
	if !idRE.MatchString(id) || len(id) < 2 || len(id) > 40 {
		return "", CodeBadRequest, fmt.Errorf("%q is not an app id", id)
	}
	if _, err := update.ParseVersion(version); err != nil || strings.HasPrefix(version, "v") {
		return "", CodeBadRequest, fmt.Errorf("%q is not a version", version)
	}
	src, ok := a.source(source)
	if !ok {
		return "", CodeUnknownSource, fmt.Errorf("the source %q is not configured", source)
	}
	now := a.now()
	sdir := appStagedDir(a.DataDir, id, version)
	a.cleanStages(now, filepath.Base(sdir))
	indexData, err := readRegular(filepath.Join(sdir, stagedIndex), MaxIndexSize)
	if err != nil {
		return "", CodeNotVerified, fmt.Errorf("the staged index cannot be read: %w", err)
	}
	bundleData, err := readRegular(filepath.Join(sdir, stagedBundle), maxBundleFile)
	if err != nil {
		return "", CodeNotVerified, fmt.Errorf("the staged signature cannot be read: %w", err)
	}
	if a.Verifier == nil {
		return "", CodeNotVerified, errors.New("no signature verifier is configured")
	}
	if err := a.Verifier.Verify(ctx, indexData, bundleData, src.Signer, src.Issuer); err != nil {
		return "", CodeNotVerified, fmt.Errorf("the signature of the index of %s is not valid: %w", src.Name, err)
	}
	ix, err := ParseAppsIndex(indexData, now)
	if err != nil {
		return "", CodeNotVerified, fmt.Errorf("the index cannot be used: %w", err)
	}
	if last := a.lastIssued(src.Name); !last.IsZero() && ix.IssuedAt.Before(last) {
		return "", CodeNotVerified, fmt.Errorf("the index of %s is older than the last one this machine accepted (%s < %s)",
			src.Name, ix.IssuedAt.UTC().Format(time.RFC3339), last.UTC().Format(time.RFC3339))
	}
	var iv *IndexAppVersion
	for i := range ix.Apps {
		if ix.Apps[i].ID != id {
			continue
		}
		for j := range ix.Apps[i].Versions {
			if ix.Apps[i].Versions[j].Version == version {
				iv = &ix.Apps[i].Versions[j]
			}
		}
	}
	if iv == nil {
		return "", CodeBadRequest, fmt.Errorf("the index of %s has no %s %s", src.Name, id, version)
	}
	hub, hubKnown := update.ParseBuildVersion(a.Version)
	if ok, why := CheckAppVersion(*iv, Env{Hub: hub, HubKnown: hubKnown}); !ok {
		return "", CodeIncompatible, fmt.Errorf("%s %s cannot be installed: %s", id, version, why)
	}
	if iv.Yanked {
		return "", CodeYanked, fmt.Errorf("%s %s was withdrawn (yanked)", id, version)
	}
	art := iv.Artifact
	if art.Size <= 0 || art.Size > MaxAppPackage {
		return "", CodeChecksum, fmt.Errorf("the index gives no usable package size (%d)", art.Size)
	}
	if len(art.SHA256) != 64 {
		return "", CodeChecksum, errors.New("the index gives no checksum for the package")
	}

	pkgBytes, sum, err := readVerifiedAppPackage(filepath.Join(sdir, stagedPackage), art.Size)
	if err != nil {
		return "", CodeChecksum, err
	}
	if subtle.ConstantTimeCompare([]byte(sum), []byte(strings.ToLower(art.SHA256))) != 1 {
		return "", CodeChecksum, errors.New("the package does not match the checksum of the signed index")
	}
	text, err := manifestOf(pkgBytes, id)
	if err != nil {
		return "", CodeBadManifest, fmt.Errorf("the package of %s %s: %w", id, version, err)
	}
	a.recordIssued(src.Name, ix.IssuedAt)
	return text, "", nil
}

func readVerifiedAppPackage(path string, wantSize int64) ([]byte, string, error) {
	in, err := openRegular(path)
	if err != nil {
		return nil, "", fmt.Errorf("the staged package cannot be read: %w", err)
	}
	defer func() { _ = in.Close() }()
	info, err := in.Stat()
	if err != nil {
		return nil, "", fmt.Errorf("the staged package cannot be read: %w", err)
	}
	if info.Size() != wantSize {
		return nil, "", fmt.Errorf("the package is %d bytes, the signed index says %d", info.Size(), wantSize)
	}
	var buf bytes.Buffer
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(&buf, h), io.LimitReader(in, wantSize+1))
	if err != nil {
		return nil, "", fmt.Errorf("the staged package cannot be read: %w", err)
	}
	if n != wantSize {
		return nil, "", errors.New("the package changed while it was read")
	}
	return buf.Bytes(), hex.EncodeToString(h.Sum(nil)), nil
}

func safeSourceKey(source string) string {
	var b strings.Builder
	for _, r := range source {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}

func (a *AppVerifier) lastIssuedFile(source string) string {
	return filepath.Join(a.StateDir, "app-index-"+safeSourceKey(source)+".issued")
}

func (a *AppVerifier) lastIssued(source string) time.Time {
	if a.StateDir == "" {
		return time.Time{}
	}
	data, err := os.ReadFile(a.lastIssuedFile(source))
	if err != nil {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(string(data)))
	if err != nil {
		return time.Time{}
	}
	return t
}

func (a *AppVerifier) recordIssued(source string, issued time.Time) {
	if a.StateDir == "" || issued.IsZero() || !issued.After(a.lastIssued(source)) {
		return
	}
	if err := os.MkdirAll(a.StateDir, 0o755); err != nil {
		return
	}
	_ = os.WriteFile(a.lastIssuedFile(source), []byte(issued.UTC().Format(time.RFC3339)+"\n"), 0o644)
}

func (a *AppVerifier) cleanStages(now time.Time, keep string) {
	entries, err := os.ReadDir(AppsStageDir(a.DataDir))
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == keep {
			continue
		}
		info, err := e.Info()
		if err != nil || now.Sub(info.ModTime()) < staleStageAge {
			continue
		}
		_ = os.RemoveAll(filepath.Join(AppsStageDir(a.DataDir), e.Name()))
	}
}
