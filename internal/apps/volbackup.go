package apps

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/backup"
)

const volumeBackupManifestName = "regulus-volume-backup.json"

// VolumeBackupFile records one backed-up file and its SHA-256 digest.
type VolumeBackupFile struct {
	Volume string `json:"volume"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// VolumeBackupManifest is stored inside every app volume backup archive (#1343).
type VolumeBackupManifest struct {
	FormatVersion int                `json:"format_version"`
	AppID         string             `json:"app_id"`
	Consistency   string             `json:"consistency"` // stop, dump, snapshot
	Encrypted     bool               `json:"encrypted"`
	CreatedAt     time.Time          `json:"created_at"`
	Volumes       []string           `json:"volumes"`
	Files         []VolumeBackupFile `json:"files"`
}

// VolumeBackupOptions configures BackupVolumes.
type VolumeBackupOptions struct {
	AppID       string
	Consistency string
	Volumes     map[string]string // volume name -> directory path
	Passphrase  string            // optional; when set, seals archive with age scrypt
	WorkFactor  int               // optional scrypt work factor for tests
	StopApp     func(ctx context.Context, appID string) error
	StartApp    func(ctx context.Context, appID string) error
	DumpHook    func(ctx context.Context, appID string) error
	Now         func() time.Time
}

// VolumeRestoreOptions configures RestoreVolumes.
type VolumeRestoreOptions struct {
	AppID         string
	TargetVolumes map[string]string // volume name -> target directory path
	Passphrase    string
	StopApp       func(ctx context.Context, appID string) error
	StartApp      func(ctx context.Context, appID string) error
}

// BackupVolumes archives an app's declared volumes respecting
// x-regulus.backup.consistency (stop, dump, snapshot), embeds SHA-256 checksums,
// and optionally encrypts the archive with Passphrase (#1343).
func BackupVolumes(ctx context.Context, opts VolumeBackupOptions) (VolumeBackupManifest, []byte, error) {
	if opts.AppID == "" {
		return VolumeBackupManifest{}, nil, errors.New("app_id is required")
	}
	consistency := opts.Consistency
	if consistency == "" {
		consistency = "stop"
	}
	if !backupConsistency[consistency] {
		return VolumeBackupManifest{}, nil, fmt.Errorf("invalid consistency mode %q", consistency)
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}

	switch consistency {
	case "stop":
		if opts.StopApp != nil {
			if err := opts.StopApp(ctx, opts.AppID); err != nil {
				return VolumeBackupManifest{}, nil, fmt.Errorf("stop app before backup: %w", err)
			}
			if opts.StartApp != nil {
				defer func() { _ = opts.StartApp(context.Background(), opts.AppID) }()
			}
		}
	case "dump":
		if opts.DumpHook != nil {
			if err := opts.DumpHook(ctx, opts.AppID); err != nil {
				return VolumeBackupManifest{}, nil, fmt.Errorf("dump hook before backup: %w", err)
			}
		}
	}

	volNames := make([]string, 0, len(opts.Volumes))
	for k := range opts.Volumes {
		volNames = append(volNames, k)
	}
	sort.Strings(volNames)

	manifest := VolumeBackupManifest{
		FormatVersion: 1,
		AppID:         opts.AppID,
		Consistency:   consistency,
		Encrypted:     opts.Passphrase != "",
		CreatedAt:     now().UTC(),
		Volumes:       volNames,
		Files:         []VolumeBackupFile{},
	}

	type stagedFile struct {
		archivePath string
		diskPath    string
		mode        int64
		size        int64
	}
	var staged []stagedFile

	for _, vol := range volNames {
		dir := opts.Volumes[vol]
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return werr
			}
			if d.IsDir() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				return err
			}
			relSlash := filepath.ToSlash(rel)
			sum, err := fileSHA256(p)
			if err != nil {
				return err
			}
			manifest.Files = append(manifest.Files, VolumeBackupFile{
				Volume: vol,
				Path:   relSlash,
				Size:   info.Size(),
				SHA256: sum,
			})
			staged = append(staged, stagedFile{
				archivePath: "volumes/" + vol + "/" + relSlash,
				diskPath:    p,
				mode:        int64(info.Mode().Perm()),
				size:        info.Size(),
			})
			return nil
		})
		if err != nil {
			return VolumeBackupManifest{}, nil, err
		}
	}

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)

	mBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return VolumeBackupManifest{}, nil, err
	}
	if err := tw.WriteHeader(&tar.Header{
		Name: volumeBackupManifestName,
		Mode: 0o600,
		Size: int64(len(mBytes)),
	}); err != nil {
		return VolumeBackupManifest{}, nil, err
	}
	if _, err := tw.Write(mBytes); err != nil {
		return VolumeBackupManifest{}, nil, err
	}

	for _, sf := range staged {
		if err := tw.WriteHeader(&tar.Header{
			Name: sf.archivePath,
			Mode: sf.mode,
			Size: sf.size,
		}); err != nil {
			return VolumeBackupManifest{}, nil, err
		}
		f, err := os.Open(sf.diskPath)
		if err != nil {
			return VolumeBackupManifest{}, nil, err
		}
		_, copyErr := io.Copy(tw, f)
		_ = f.Close()
		if copyErr != nil {
			return VolumeBackupManifest{}, nil, copyErr
		}
	}
	if err := tw.Close(); err != nil {
		return VolumeBackupManifest{}, nil, err
	}
	if err := gz.Close(); err != nil {
		return VolumeBackupManifest{}, nil, err
	}

	out := buf.Bytes()
	if opts.Passphrase != "" {
		out, err = backup.SealWithPassphrase(out, opts.Passphrase, opts.WorkFactor)
		if err != nil {
			return VolumeBackupManifest{}, nil, err
		}
	}
	return manifest, out, nil
}

// VerifyVolumeBackup decrypts (if encrypted) and verifies all SHA-256
// checksums inside an app volume backup archive (#1343, ENG-5).
func VerifyVolumeBackup(archive []byte, passphrase string) (VolumeBackupManifest, error) {
	raw, err := maybeUnseal(archive, passphrase)
	if err != nil {
		return VolumeBackupManifest{}, err
	}
	manifest, files, err := readTarGz(raw)
	if err != nil {
		return VolumeBackupManifest{}, err
	}
	for _, f := range manifest.Files {
		key := "volumes/" + f.Volume + "/" + f.Path
		data, ok := files[key]
		if !ok {
			return VolumeBackupManifest{}, fmt.Errorf("missing file %s in archive", key)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != f.SHA256 {
			return VolumeBackupManifest{}, fmt.Errorf("checksum mismatch for %s", key)
		}
	}
	return manifest, nil
}

// RestoreVolumes verifies the archive integrity, stops the app, extracts files
// into TargetVolumes, and restarts the app (#1343).
func RestoreVolumes(ctx context.Context, opts VolumeRestoreOptions, archive []byte) (VolumeBackupManifest, error) {
	raw, err := maybeUnseal(archive, opts.Passphrase)
	if err != nil {
		return VolumeBackupManifest{}, err
	}
	manifest, files, err := readTarGz(raw)
	if err != nil {
		return VolumeBackupManifest{}, err
	}
	for _, f := range manifest.Files {
		key := "volumes/" + f.Volume + "/" + f.Path
		data, ok := files[key]
		if !ok {
			return VolumeBackupManifest{}, fmt.Errorf("missing file %s in archive", key)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != f.SHA256 {
			return VolumeBackupManifest{}, fmt.Errorf("checksum mismatch for %s", key)
		}
	}

	if opts.StopApp != nil && opts.AppID != "" {
		if err := opts.StopApp(ctx, opts.AppID); err != nil {
			return VolumeBackupManifest{}, fmt.Errorf("stop app before restore: %w", err)
		}
		if opts.StartApp != nil {
			defer func() { _ = opts.StartApp(context.Background(), opts.AppID) }()
		}
	}

	for _, f := range manifest.Files {
		targetDir, ok := opts.TargetVolumes[f.Volume]
		if !ok || targetDir == "" {
			continue
		}
		cleanRel := filepath.Clean(filepath.FromSlash(f.Path))
		if filepath.IsAbs(cleanRel) || strings.HasPrefix(cleanRel, "..") {
			return VolumeBackupManifest{}, fmt.Errorf("unsafe archive path %q", f.Path)
		}
		dst := filepath.Join(targetDir, cleanRel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return VolumeBackupManifest{}, err
		}
		key := "volumes/" + f.Volume + "/" + f.Path
		if err := os.WriteFile(dst, files[key], 0o600); err != nil {
			return VolumeBackupManifest{}, err
		}
	}
	return manifest, nil
}

func maybeUnseal(archive []byte, passphrase string) ([]byte, error) {
	if bytes.HasPrefix(archive, []byte("age-encryption.org/")) || passphrase != "" {
		if passphrase == "" {
			return nil, errors.New("backup is encrypted: passphrase is required")
		}
		return backup.OpenWithPassphrase(archive, passphrase)
	}
	return archive, nil
}

func readTarGz(raw []byte) (VolumeBackupManifest, map[string][]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return VolumeBackupManifest{}, nil, fmt.Errorf("open gzip: %w", err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	var manifest VolumeBackupManifest
	hasManifest := false
	files := map[string][]byte{}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return VolumeBackupManifest{}, nil, err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(tr, 64<<20))
		if err != nil {
			return VolumeBackupManifest{}, nil, err
		}
		if hdr.Name == volumeBackupManifestName {
			if err := json.Unmarshal(b, &manifest); err != nil {
				return VolumeBackupManifest{}, nil, err
			}
			hasManifest = true
			continue
		}
		files[hdr.Name] = b
	}
	if !hasManifest {
		return VolumeBackupManifest{}, nil, errors.New("archive is missing regulus-volume-backup.json")
	}
	return manifest, files, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
