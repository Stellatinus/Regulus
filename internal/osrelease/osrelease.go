// Package osrelease asks a machine whether a newer release of its distribution
// exists (#911). It runs the distribution's own read-only check,
// "do-release-upgrade -c" (Ubuntu), as the agent's unprivileged user, with fixed
// arguments, a time limit and a cap on what it reads, and turns the text it
// prints into a Result.
//
// It does not install or upgrade anything and never takes an argument from a
// request (the upgrade of the distribution release is not done by Regulus,
// UPD-8), it does not run as root, and it does not look for newer packages of
// the installed release (that is internal/apt). On a machine without
// do-release-upgrade (Debian and others) Supported is false and Check refuses.
// The agent side that uses it is internal/agent/osrelease.go.
package osrelease

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Command and Args are what runs: fixed, and never built from a request.
const Command = "do-release-upgrade"

// Args is the read-only check.
var Args = []string{"-c"}

// Timeout bounds the check (it asks the distribution's server), and MaxOutput
// bounds what is read from it (ENG-6).
const (
	Timeout   = 60 * time.Second
	MaxOutput = 16 << 10
	maxReason = 200
)

// Outcomes of a check.
const (
	// None: the check ran and found no newer release.
	None = "none"
	// Available: a newer release exists (Result.Version).
	Available = "available"
	// Failed: the check did not give an answer (Result.Reason says why).
	Failed = "failed"
)

// Result is the answer of a check.
type Result struct {
	// Outcome is None, Available or Failed.
	Outcome string
	// Current is the release the machine runs (VERSION_ID of /etc/os-release),
	// empty when it cannot be read.
	Current string
	// Version is the newer release, set with Available.
	Version string
	// Reason is a short line of what went wrong, set with Failed.
	Reason string
}

// Runner runs a command and returns what it wrote (output and error together).
// The real one is ExecRunner; the tests use a fake, so nothing here needs
// do-release-upgrade.
type Runner interface {
	Run(ctx context.Context, env []string, name string, args ...string) ([]byte, error)
}

// ExecRunner runs real commands, reading at most MaxOutput bytes.
type ExecRunner struct{}

type capped struct {
	buf bytes.Buffer
}

func (c *capped) Write(p []byte) (int, error) {
	if room := MaxOutput - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil // the rest is dropped, the command goes on
}

// Run implements Runner.
func (ExecRunner) Run(ctx context.Context, env []string, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = env
	out := &capped{}
	cmd.Stdout, cmd.Stderr = out, out
	err := cmd.Run()
	return out.buf.Bytes(), err
}

// searchPath is the PATH the check runs with.
const searchPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// Supported reports whether the machine has the check: do-release-upgrade is in
// one of the directories the check runs with. It reads the file system only.
func Supported() bool {
	for _, d := range strings.Split(searchPath, ":") {
		if fi, err := os.Stat(d + "/" + Command); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0 {
			return true
		}
	}
	return false
}

func env(home string) []string {
	return []string{
		"PATH=" + searchPath,
		"LC_ALL=C",
		"LANG=C",
		"HOME=" + home,
		"XDG_CACHE_HOME=" + home,
	}
}

// ErrUnsupported is returned by Check on a machine without do-release-upgrade.
var ErrUnsupported = errors.New("do-release-upgrade is not installed on this machine")

// Check runs the read-only check. home is a directory the agent can write to,
// where the tool keeps its cache (the agent's own data directory is a good
// one); osReleaseFile is /etc/os-release when empty. It returns an error only
// when the machine has no such tool.
func Check(ctx context.Context, r Runner, home, osReleaseFile string) (Result, error) {
	if r == nil {
		r = ExecRunner{}
	}
	res := Result{Current: current(osReleaseFile)}
	cctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	out, err := r.Run(cctx, env(home), Command, Args...)
	switch {
	case errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) && len(out) == 0:
		return Result{}, ErrUnsupported
	case cctx.Err() != nil:
		res.Outcome, res.Reason = Failed, "the check did not finish in time"
		return res, nil
	}
	return Parse(res, out, err), nil
}

// Parse reads the text of "do-release-upgrade -c" in the C locale. The exit
// status is not used: it differs between versions of the tool, and the text is
// what says "no newer release" or names one.
func Parse(res Result, out []byte, runErr error) Result {
	last := ""
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		last = line
		if strings.HasPrefix(line, "No new release found") {
			res.Outcome = None
			return res
		}
		if v, ok := newRelease(line); ok {
			res.Outcome, res.Version = Available, v
			return res
		}
	}
	res.Outcome = Failed
	switch {
	case last != "":
		res.Reason = cutReason(last)
	case runErr != nil:
		res.Reason = cutReason(runErr.Error())
	default:
		res.Reason = "the check printed nothing"
	}
	return res
}

// newRelease reads "New release '24.04.1 LTS' available.".
func newRelease(line string) (string, bool) {
	rest, ok := strings.CutPrefix(line, "New release '")
	if !ok {
		return "", false
	}
	v, _, ok := strings.Cut(rest, "'")
	v = strings.TrimSpace(v)
	if !ok || v == "" || len(v) > 64 {
		return "", false
	}
	return v, true
}

func cutReason(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	if len(s) > maxReason {
		s = s[:maxReason]
	}
	return s
}

// current reads VERSION_ID from an os-release file; empty when it cannot.
func current(path string) string {
	if path == "" {
		path = "/etc/os-release"
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "VERSION_ID="); ok {
			v = cutReason(strings.Trim(strings.TrimSpace(v), `"'`))
			return v[:min(32, len(v))]
		}
	}
	return ""
}
