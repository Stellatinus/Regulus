package nodeaccess

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
)

// Host is everything Enable, Disable, Status and Reassert need from the
// machine besides plain files.
type Host interface {
	// Path maps an absolute path of the machine to the file system the
	// functions read and write (the same path on the real host, a place under
	// a temporary directory in tests).
	Path(abs string) string
	// Run runs a command and returns its combined output.
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
	// LookPath finds an executable in the PATH.
	LookPath(name string) (string, error)
	// Euid is the effective user id of the process.
	Euid() int
	// Chown gives the file to the named user and that user's primary group.
	Chown(path, owner string) error
}

// RealHost is the machine this process runs on.
func RealHost() Host { return realHost{} }

type realHost struct{}

func (realHost) Path(abs string) string { return abs }

func (realHost) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

func (realHost) LookPath(name string) (string, error) { return exec.LookPath(name) }

func (realHost) Euid() int { return os.Geteuid() }

func (realHost) Chown(path, owner string) error {
	u, err := user.Lookup(owner)
	if err != nil {
		return fmt.Errorf("the user %q does not exist: %w", owner, err)
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	return os.Chown(path, uid, gid)
}

// run runs a command and wraps a failure with what the command said.
func run(ctx context.Context, h Host, name string, args ...string) error {
	out, err := h.Run(ctx, name, args...)
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, msg)
		}
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

// p is the file of the host that an absolute path stands for.
func p(h Host, abs string) string { return filepath.Clean(h.Path(abs)) }
