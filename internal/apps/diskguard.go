package apps

import (
	"context"
	"fmt"
	"strings"
	"syscall"
)

// Error codes for disk-space pre-flight checks (#1344).
const (
	ErrDiskSpaceLow = "disk_space_low"
)

const (
	defaultMinFreeBytes = 512 << 20 // 512 MiB
	lowDiskWarnBytes    = 1 << 30   // 1 GiB
)

// DiskCheckResult describes the outcome of a pre-flight disk-space check.
type DiskCheckResult struct {
	OK             bool   `json:"ok"`
	LowDiskWarning bool   `json:"low_disk_warning"`
	FreeBytes      uint64 `json:"free_bytes"`
	TotalBytes     uint64 `json:"total_bytes"`
	RequiredBytes  uint64 `json:"required_bytes"`
	Path           string `json:"path"`
}

// StatFSFunc returns available and total bytes for path.
type StatFSFunc func(path string) (freeBytes, totalBytes uint64, err error)

// DefaultStatFS inspects the filesystem containing path.
func DefaultStatFS(path string) (uint64, uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	bsize := uint64(st.Bsize)
	return st.Bavail * bsize, st.Blocks * bsize, nil
}

// CheckDiskSpace performs a pre-flight disk-space check before app installs or
// updates (#1344, ENG-5). It returns *Error with Code ErrDiskSpaceLow if free
// space is below requiredBytes (default 512 MiB) or below 5% of total space.
func CheckDiskSpace(statFS StatFSFunc, path string, requiredBytes uint64) (DiskCheckResult, error) {
	if statFS == nil {
		statFS = DefaultStatFS
	}
	if path == "" {
		path = "/"
	}
	if requiredBytes == 0 {
		requiredBytes = defaultMinFreeBytes
	}
	free, total, err := statFS(path)
	if err != nil {
		return DiskCheckResult{}, fmt.Errorf("statfs %s: %w", path, err)
	}
	res := DiskCheckResult{
		FreeBytes:     free,
		TotalBytes:    total,
		RequiredBytes: requiredBytes,
		Path:          path,
	}
	pctFree := 100.0
	if total > 0 {
		pctFree = float64(free) * 100 / float64(total)
	}
	if free < requiredBytes || (total > 0 && pctFree < 5) {
		return res, &Error{
			Code: ErrDiskSpaceLow,
			Msg:  fmt.Sprintf("insufficient disk space on %s: %d MiB free, need at least %d MiB", path, free>>20, requiredBytes>>20),
		}
	}
	res.OK = true
	if free < lowDiskWarnBytes || (total > 0 && pctFree < 15) {
		res.LowDiskWarning = true
	}
	return res, nil
}

// PruneResult describes the images removed (or candidates when dryRun is true).
type PruneResult struct {
	DryRun         bool     `json:"dry_run"`
	Removed        []string `json:"removed"`
	SkippedActive  []string `json:"skipped_active,omitempty"`
	ReclaimedBytes uint64   `json:"reclaimed_bytes,omitempty"`
}

// PruneUnusedImages safely removes dangling or unreferenced Docker images not
// used by any active Regulus app (#1344, ECO-5).
// activeImages is the set of image references (e.g. "repo@sha256:..." or
// "repo:tag") or IDs referenced by installed Regulus apps.
func PruneUnusedImages(ctx context.Context, runner Runner, activeImages map[string]bool, dryRun bool) (PruneResult, error) {
	if runner == nil {
		runner = ExecRunner{}
	}
	res := PruneResult{DryRun: dryRun, Removed: []string{}}

	// 1. Prune dangling (<none>:<none>) images first when not dry-run.
	if !dryRun {
		_, _ = runner.Run(ctx, "docker", "image", "prune", "-f")
	}

	// 2. List all images and remove only those not referenced by active apps
	//    and not attached to any container (docker image rm without -f refuses
	//    to remove images used by any container, preserving unmanaged containers, ECO-5).
	out, err := runner.Run(ctx, "docker", "images", "--no-trunc", "--format", "{{.Repository}}:{{.Tag}}\t{{.ID}}\t{{.Digest}}")
	if err != nil {
		return res, fmt.Errorf("list docker images: %w", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 2 {
			continue
		}
		ref := strings.TrimSpace(parts[0])
		id := strings.TrimSpace(parts[1])
		digest := ""
		if len(parts) >= 3 {
			digest = strings.TrimSpace(parts[2])
		}
		repo := strings.Split(ref, ":")[0]
		byDigest := ""
		if repo != "" && repo != "<none>" && digest != "" && digest != "<none>" {
			byDigest = repo + "@" + digest
		}
		if activeImages[ref] || activeImages[id] || (byDigest != "" && activeImages[byDigest]) {
			res.SkippedActive = append(res.SkippedActive, ref)
			continue
		}
		if dryRun {
			res.Removed = append(res.Removed, id)
			continue
		}
		// Never use -f: if an unmanaged container references this image, Docker refuses cleanly (ECO-5).
		if _, rmErr := runner.Run(ctx, "docker", "image", "rm", id); rmErr == nil {
			res.Removed = append(res.Removed, id)
		}
	}
	return res, nil
}
