package apt

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/update"
)

// The operations the root helper knows. This is the whole list: a request
// names one of them, and anything else is refused. There is no operation that
// takes a package name, a repository or a command line.
const (
	OpUpdate          = "apt.update"
	OpUpgrade         = "apt.upgrade"
	OpUpgradeSecurity = "apt.upgrade_security"
)

// ValidOp reports whether op is one of the fixed operations.
func ValidOp(op string) bool {
	switch op {
	case OpUpdate, OpUpgrade, OpUpgradeSecurity:
		return true
	}
	return false
}

// Outcomes of an operation.
const (
	OutcomeRunning = "running"
	OutcomeDone    = "done"
	OutcomeFailed  = "failed"
)

// Codes of a Result's message, for a translation in the dashboard
// (`updates.apt.msg.<code>`); both languages have a text for each.
const (
	CodeFailed          = "apt_failed"           // op, detail
	CodeInvalidRequest  = "apt_invalid_request"  //
	CodeUnknownOp       = "apt_unknown_op"       // op
	CodeNothingSecurity = "apt_nothing_security" //
	CodeNotSupported    = "apt_not_supported"    //
	CodeTimeout         = "apt_timeout"          // op
)

const (
	requestName = "request.json"
	resultName  = "result.json"

	// outputTail is how much of what apt printed is kept in a result.
	outputTail = 4 << 10
)

// Request asks the helper to run one fixed operation.
type Request struct {
	// ID is chosen by the agent and echoed in the result, so the agent can tell
	// the answer to its request from an older one.
	ID          string    `json:"id"`
	Op          string    `json:"op"`
	RequestedBy string    `json:"requested_by,omitempty"`
	RequestedAt time.Time `json:"requested_at"`
}

// Result is what the helper reports; the agent reads it. Like the update
// helper's result.json it is only ever extended.
type Result struct {
	ID      string `json:"id"`
	Op      string `json:"op"`
	Outcome string `json:"outcome"`
	// Message says what happened, in English; Code and Args say the same for a
	// translation.
	Message string            `json:"message,omitempty"`
	Code    string            `json:"code,omitempty"`
	Args    map[string]string `json:"args,omitempty"`
	// Output is the end of what apt printed, to show an administrator why it
	// failed.
	Output    string    `json:"output,omitempty"`
	StartedAt time.Time `json:"started_at"`
	At        time.Time `json:"at"`
}

// Dir is the directory, inside an agent's (or the hub's) data directory, that
// the agent and the helper share. systemd watches the request file in it.
func Dir(dataDir string) string { return filepath.Join(dataDir, "apt-apply") }

// NewID returns an identifier for a request.
func NewID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("t%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// WriteRequest leaves a request for the helper, all at once.
func WriteRequest(dir string, req Request) error {
	return update.WriteControl(filepath.Join(dir, requestName), req, 0o600)
}

// RequestPending reports whether a request file is waiting.
func RequestPending(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, requestName))
	return err == nil
}

// RemoveRequest withdraws a request the helper has not taken.
func RemoveRequest(dir string) { _ = os.Remove(filepath.Join(dir, requestName)) }

// ReadResult returns the last result the helper wrote, if any.
func ReadResult(dir string) (Result, bool) {
	var res Result
	ok := update.ReadControl(filepath.Join(dir, resultName), &res)
	return res, ok
}

func writeResult(dir string, res Result) error {
	return update.WriteControl(filepath.Join(dir, resultName), res, 0o644)
}

// ErrNoRequest is returned by Apply when there is nothing to do.
var ErrNoRequest = errors.New("there is no apt request")

// Helper is the root half. It trusts nothing in Dir, which the agent's user
// can write: it takes the name of one operation from the request and nothing
// else.
type Helper struct {
	// Dir is where the request is and the result goes (apt.Dir of the data
	// directory).
	Dir string
	// Run runs commands; nil uses ExecRunner.
	Run Runner
	// Now defaults to time.Now.
	Now func() time.Time
}

func (h Helper) now() time.Time {
	if h.Now != nil {
		return h.Now().UTC()
	}
	return time.Now().UTC()
}

func (h Helper) runner() Runner {
	if h.Run != nil {
		return h.Run
	}
	return ExecRunner{}
}

// The options every upgrade carries. Files an administrator changed are kept
// (--force-confold), and a package whose upgrade would ask a question about a
// file is not left waiting for an answer nobody gives.
var upgradeOptions = []string{
	"-q", "-y",
	"-o", "Dpkg::Options::=--force-confdef",
	"-o", "Dpkg::Options::=--force-confold",
	"-o", "DPkg::Lock::Timeout=120",
}

// Apply takes the request, runs its operation and writes the result. It
// returns the result; a failed operation is an error as well, so that the
// service ends with a failure status.
func (h Helper) Apply(ctx context.Context) (Result, error) {
	var req Request
	present, valid := update.TakeControl(filepath.Join(h.Dir, requestName), &req)
	if !present {
		return Result{}, ErrNoRequest
	}
	res := Result{ID: req.ID, Op: req.Op, StartedAt: h.now()}
	fail := func(code, msg string, kv ...string) (Result, error) {
		res.Outcome, res.Message, res.Code, res.At = OutcomeFailed, msg, code, h.now()
		if len(kv) > 0 {
			res.Args = map[string]string{}
			for i := 0; i+1 < len(kv); i += 2 {
				res.Args[kv[i]] = kv[i+1]
			}
		}
		_ = writeResult(h.Dir, res)
		return res, errors.New(msg)
	}
	if !valid {
		return fail(CodeInvalidRequest, "the apt request could not be read; it was removed")
	}
	if !ValidOp(req.Op) {
		// The name is cut and cleaned before it is written anywhere.
		return fail(CodeUnknownOp, "this operation is not one the helper runs", "op", clean(req.Op, 40))
	}
	res.Outcome = OutcomeRunning
	res.At = h.now()
	if err := writeResult(h.Dir, res); err != nil {
		return Result{}, err
	}

	run := h.runner()
	var out []byte
	var err error
	switch req.Op {
	case OpUpdate:
		out, err = run.Run(ctx, "apt-get", "-q", "-o", "DPkg::Lock::Timeout=120", "update")
	case OpUpgrade:
		args := append(append([]string{}, upgradeOptions...), "upgrade")
		out, err = run.Run(ctx, "apt-get", args...)
	case OpUpgradeSecurity:
		var names []string
		names, err = h.securityNames(ctx)
		if err != nil {
			out = []byte(err.Error())
			break
		}
		if len(names) == 0 {
			res.Outcome, res.Code, res.At = OutcomeDone, CodeNothingSecurity, h.now()
			res.Message = "there are no security updates to install"
			_ = writeResult(h.Dir, res)
			return res, nil
		}
		// --only-upgrade: a package that is not installed is not installed by
		// this. --no-remove: nothing is removed to make room.
		args := append(append([]string{}, upgradeOptions...), "--only-upgrade", "--no-remove", "install")
		args = append(args, names...)
		out, err = run.Run(ctx, "apt-get", args...)
	}
	res.Output = tail(string(out), outputTail)
	if ctx.Err() != nil {
		return fail(CodeTimeout, "the operation took too long and was stopped", "op", req.Op)
	}
	if err != nil {
		res.Output = tail(string(out), outputTail)
		return fail(CodeFailed, fmt.Sprintf("%s failed: %v", req.Op, err), "op", req.Op, "detail", lastLine(string(out)))
	}
	res.Outcome, res.At = OutcomeDone, h.now()
	res.Message = req.Op + " finished"
	_ = writeResult(h.Dir, res)
	return res, nil
}

// securityNames lists, as root and from apt itself, the installed packages
// with a security update that are not on hold. Every name is checked against
// what a package name can be before it reaches a command line.
func (h Helper) securityNames(ctx context.Context) ([]string, error) {
	run := h.runner()
	out, err := run.Run(ctx, "apt", "list", "--upgradable")
	if err != nil {
		return nil, fmt.Errorf("apt list --upgradable: %w", err)
	}
	holdOut, herr := run.Run(ctx, "apt-mark", "showhold")
	held := map[string]bool{}
	if herr == nil {
		for _, n := range ParseHolds(string(holdOut)) {
			held[n] = true
		}
	}
	var names []string
	for _, u := range ParseUpgradable(string(out)) {
		if u.Security() && !held[u.Name] && ValidName(u.Name) {
			names = append(names, u.Name)
		}
	}
	return sortedUnique(names), nil
}

// clean keeps the printable ASCII of s, at most n characters.
func clean(s string, n int) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 0x20 && r < 0x7f {
			b.WriteRune(r)
		}
		if b.Len() >= n {
			break
		}
	}
	return b.String()
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return clean(s, 300)
}
