package nodeaccess

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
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
	// SelfTest opens one SSH login to addr with the key and runs `true` in a
	// shell, pinned to hostKey. It is how Enable proves the key works before
	// it hands the private half to the agent.
	SelfTest(ctx context.Context, addr string, privateKey []byte, hostKey string) error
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

const selfTestTimeout = 10 * time.Second

// SelfTest implements Host: one key login to the node's own sshd, a shell,
// and `true` then `exit`. A shell is used instead of an exec request so the
// same test runs against a real sshd and against nodesshtest, which grants a
// shell and no exec.
func (realHost) SelfTest(ctx context.Context, addr string, privateKey []byte, hostKey string) error {
	signer, err := ssh.ParsePrivateKey(privateKey)
	if err != nil {
		return fmt.Errorf("the new private key does not parse: %w", err)
	}
	pinned, _, _, _, err := ssh.ParseAuthorizedKey([]byte(hostKey))
	if err != nil {
		return fmt.Errorf("the pinned host key does not parse: %w", err)
	}
	cfg := &ssh.ClientConfig{
		User:            Username,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: ssh.FixedHostKey(pinned),
		Timeout:         selfTestTimeout,
	}
	d := net.Dialer{Timeout: selfTestTimeout}
	nc, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	c, chans, reqs, err := ssh.NewClientConn(nc, addr, cfg)
	if err != nil {
		_ = nc.Close()
		return err
	}
	client := ssh.NewClient(c, chans, reqs)
	defer func() { _ = client.Close() }()
	sess, err := client.NewSession()
	if err != nil {
		return err
	}
	defer func() { _ = sess.Close() }()
	sess.Stdin = strings.NewReader("true\nexit\n")
	sess.Stdout = io.Discard
	sess.Stderr = io.Discard
	if err := sess.Shell(); err != nil {
		return err
	}
	return sess.Wait()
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
