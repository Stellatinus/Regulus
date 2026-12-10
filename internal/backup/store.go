package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// The directory of the hub's own backups (#651, docs/backup.md "Scheduled and
// pre-update backups"): data_dir/backups, mode 0700, one file per backup named
// regulus-backup-<kind>-<UTC time>.rgb. A file is written under a temporary
// name in the same directory and renamed when it is whole, so a file with the
// final name is never a cut one.

// DirName is the directory of the kept backups inside the data directory.
const DirName = "backups"

// The kinds of a kept backup.
const (
	// KindScheduled is a backup made by the schedule, or by "make one now".
	KindScheduled = "scheduled"
	// KindPreUpdate is the backup made before an update is installed.
	KindPreUpdate = "pre-update"
)

// PreUpdateKeep is how many pre-update backups are kept.
const PreUpdateKeep = 3

const (
	filePrefix  = "regulus-backup-"
	fileSuffix  = ".rgb"
	partialName = ".partial-"
	timeLayout  = "20060102T150405Z"
)

// ErrNoSuchBackup is the answer to a name that is not a kept backup.
var ErrNoSuchBackup = errors.New("there is no such backup")

// StoredFile is a backup kept in the directory.
type StoredFile struct {
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
}

// Dir is the directory of the kept backups of a data directory.
func Dir(dataDir string) string { return filepath.Join(dataDir, DirName) }

// ensureDir creates the directory with mode 0700, and narrows it to 0700 when
// it exists with a wider mode.
func ensureDir(dataDir string) (string, error) {
	dir := Dir(dataDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	st, err := os.Stat(dir)
	if err != nil {
		return "", err
	}
	if !st.IsDir() {
		return "", fmt.Errorf("%s is not a directory", dir)
	}
	if st.Mode().Perm() != 0o700 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// FileName is the name of a kept backup of kind made at t.
func FileName(kind string, t time.Time) string {
	return filePrefix + kind + "-" + t.UTC().Format(timeLayout) + fileSuffix
}

// ParseName reads the kind and the time of a kept backup's name. It accepts
// only names FileName makes, so a name from a request cannot be a path.
func ParseName(name string) (kind string, at time.Time, ok bool) {
	if !strings.HasPrefix(name, filePrefix) || !strings.HasSuffix(name, fileSuffix) || strings.ContainsAny(name, `/\`) {
		return "", time.Time{}, false
	}
	rest := strings.TrimSuffix(strings.TrimPrefix(name, filePrefix), fileSuffix)
	for _, k := range []string{KindScheduled, KindPreUpdate} {
		if ts, found := strings.CutPrefix(rest, k+"-"); found {
			t, err := time.Parse(timeLayout, ts)
			if err != nil {
				return "", time.Time{}, false
			}
			return k, t, true
		}
	}
	return "", time.Time{}, false
}

// List returns the kept backups, newest first. A missing directory is an
// empty list.
func List(dataDir string) ([]StoredFile, error) {
	entries, err := os.ReadDir(Dir(dataDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []StoredFile
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		kind, at, ok := ParseName(e.Name())
		if !ok {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, StoredFile{Name: e.Name(), Kind: kind, Size: info.Size(), CreatedAt: at})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].Name > out[j].Name
	})
	return out, nil
}

// Path is the path of a kept backup, or ErrNoSuchBackup when name is not one.
func Path(dataDir, name string) (string, error) {
	if _, _, ok := ParseName(name); !ok {
		return "", ErrNoSuchBackup
	}
	p := filepath.Join(Dir(dataDir), name)
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() {
		return "", ErrNoSuchBackup
	}
	return p, nil
}

// Keep makes a backup of kind into the directory of the data directory of
// opts.Storage. The file is complete when it returns without an error; on an
// error nothing is left. Temporary files of an earlier backup that did not
// end (a crash) are removed first.
func Keep(ctx context.Context, kind string, opts CreateOptions) (StoredFile, Manifest, error) {
	if kind != KindScheduled && kind != KindPreUpdate {
		return StoredFile{}, Manifest{}, fmt.Errorf("unknown kind of backup %q", kind)
	}
	dir, err := ensureDir(opts.Storage.DataDir)
	if err != nil {
		return StoredFile{}, Manifest{}, err
	}
	removePartials(dir)
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	name := FileName(kind, opts.Now)
	final := filepath.Join(dir, name)
	if _, err := os.Lstat(final); err == nil {
		return StoredFile{}, Manifest{}, fmt.Errorf("a backup named %s already exists", name)
	}
	f, err := os.CreateTemp(dir, partialName)
	if err != nil {
		return StoredFile{}, Manifest{}, err
	}
	tmp := f.Name()
	fail := func(err error) (StoredFile, Manifest, error) {
		_ = f.Close()
		_ = os.Remove(tmp)
		return StoredFile{}, Manifest{}, err
	}
	if err := f.Chmod(0o600); err != nil {
		return fail(err)
	}
	m, err := Create(ctx, opts, f)
	if err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	st, err := f.Stat()
	if err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return StoredFile{}, Manifest{}, err
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return StoredFile{}, Manifest{}, err
	}
	syncDir(dir)
	_, at, _ := ParseName(name)
	return StoredFile{Name: name, Kind: kind, Size: st.Size(), CreatedAt: at}, m, nil
}

// Prune deletes the oldest kept backups of kind so that keep of them remain,
// and returns the names it deleted. Call it only after a new backup of that
// kind was made: a failed backup must not cost an old one. A file that cannot
// be deleted is reported in the error and the others are still tried.
func Prune(dataDir, kind string, keep int) ([]string, error) {
	if keep < 1 {
		keep = 1
	}
	files, err := List(dataDir)
	if err != nil {
		return nil, err
	}
	var deleted []string
	var errs []error
	n := 0
	for _, f := range files {
		if f.Kind != kind {
			continue
		}
		n++
		if n <= keep {
			continue
		}
		if err := os.Remove(filepath.Join(Dir(dataDir), f.Name)); err != nil {
			errs = append(errs, err)
			continue
		}
		deleted = append(deleted, f.Name)
	}
	return deleted, errors.Join(errs...)
}

func removePartials(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), partialName) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// syncDir makes a rename in dir durable; an error is ignored (some file
// systems cannot sync a directory).
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}
