package apps

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCheckDiskSpace(t *testing.T) {
	// Healthy disk
	res, err := CheckDiskSpace(func(string) (uint64, uint64, error) {
		return 10 << 30, 50 << 30, nil
	}, "/var/lib/regulus", 0)
	if err != nil || !res.OK || res.LowDiskWarning {
		t.Fatalf("expected OK without warning, got res=%+v err=%v", res, err)
	}

	// Low-disk warning (< 1 GiB free, > 5%)
	res, err = CheckDiskSpace(func(string) (uint64, uint64, error) {
		return 900 << 20, 5 << 30, nil
	}, "/var/lib/regulus", 0)
	if err != nil || !res.OK || !res.LowDiskWarning {
		t.Fatalf("expected OK with LowDiskWarning, got res=%+v err=%v", res, err)
	}

	// Critical disk (< 512 MiB) refuses cleanly
	_, err = CheckDiskSpace(func(string) (uint64, uint64, error) {
		return 200 << 20, 50 << 30, nil
	}, "/var/lib/regulus", 0)
	var appErr *Error
	if !errors.As(err, &appErr) || appErr.Code != ErrDiskSpaceLow {
		t.Fatalf("expected ErrDiskSpaceLow, got %v", err)
	}
}

type fakePruneRunner struct {
	imagesOut string
	removed   []string
	inUseID   string
}

func (f *fakePruneRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	if name == "docker" && len(args) >= 2 && args[0] == "images" {
		return []byte(f.imagesOut), nil
	}
	if name == "docker" && len(args) >= 3 && args[0] == "image" && args[1] == "rm" {
		id := args[2]
		if id == f.inUseID {
			return nil, errors.New("image is being used by running container")
		}
		f.removed = append(f.removed, id)
		return []byte("Deleted: " + id), nil
	}
	if name == "docker" && len(args) >= 3 && args[0] == "image" && args[1] == "prune" {
		return []byte("Total reclaimed space: 0B"), nil
	}
	return nil, nil
}

func TestPruneUnusedImages(t *testing.T) {
	runner := &fakePruneRunner{
		imagesOut: strings.Join([]string{
			"ghcr.io/immich/server:v1\tsha256:aaa\tsha256:111",
			"ghcr.io/old/unused:v0\tsha256:bbb\tsha256:222",
			"unmanaged/app:latest\tsha256:ccc\tsha256:333",
		}, "\n"),
		inUseID: "sha256:ccc",
	}
	active := map[string]bool{
		"ghcr.io/immich/server@sha256:111": true,
	}
	res, err := PruneUnusedImages(context.Background(), runner, active, false)
	if err != nil {
		t.Fatalf("PruneUnusedImages failed: %v", err)
	}
	if len(res.SkippedActive) != 1 || res.SkippedActive[0] != "ghcr.io/immich/server:v1" {
		t.Fatalf("expected active image skipped, got %+v", res.SkippedActive)
	}
	if len(res.Removed) != 1 || res.Removed[0] != "sha256:bbb" {
		t.Fatalf("expected only unused sha256:bbb removed, got %+v", res.Removed)
	}
}
