//go:build unix

package dbmigrate

import (
	"os"
	"syscall"
)

// freeSpace is the space an unprivileged user may still use on the file
// system of dir.
func freeSpace(dir string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), nil //nolint:gosec,unconvert // sizes fit in int64
}

// chownGroup gives f the group of like, when that is allowed (root). The
// owner stays the writer.
func chownGroup(f *os.File, like os.FileInfo) {
	if st, ok := like.Sys().(*syscall.Stat_t); ok {
		_ = f.Chown(-1, int(st.Gid))
	}
}
