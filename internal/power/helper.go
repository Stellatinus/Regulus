package power

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/CodexCircle/Regulus/internal/update"
)

// The operations the root helper knows. This is the whole list: a request names
// one of them, and anything else is refused.
const (
	OpReboot   = "system.reboot"
	OpPoweroff = "system.poweroff"
)

// ValidOp reports whether op is one of the fixed operations.
func ValidOp(op string) bool { return op == OpReboot || op == OpPoweroff }

// Outcomes of a request.
const (
	// OutcomeAccepted: the helper took the request and runs the command now.
	// There is no "done": the machine goes down.
	OutcomeAccepted = "accepted"
	OutcomeFailed   = "failed"
)

// Codes of a failed Result, for a translation in the dashboard.
const (
	CodeInvalidRequest = "power_invalid_request"
	CodeUnknownOp      = "power_unknown_op"
	CodeFailed         = "power_failed"
)

const (
	requestName = "request.json"
	resultName  = "result.json"
)

// Request asks the helper to run one fixed operation.
type Request struct {
	// ID is chosen by the agent and echoed in the result.
	ID          string    `json:"id"`
	Op          string    `json:"op"`
	RequestedBy string    `json:"requested_by,omitempty"`
	RequestedAt time.Time `json:"requested_at"`
}

// Result is what the helper reports. Like the other helpers' files it is only
// ever extended.
type Result struct {
	ID      string    `json:"id"`
	Op      string    `json:"op"`
	Outcome string    `json:"outcome"`
	Message string    `json:"message,omitempty"`
	Code    string    `json:"code,omitempty"`
	At      time.Time `json:"at"`
}

// Dir is the directory, inside an agent's (or the hub's) data directory, that
// the agent and the helper share. systemd watches the request file in it.
func Dir(dataDir string) string { return filepath.Join(dataDir, "power-apply") }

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
var ErrNoRequest = errors.New("there is no power request")

// Runner runs the one command of an operation.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) error
}

// ExecRunner runs real commands.
type ExecRunner struct{}

// Run implements Runner.
func (ExecRunner) Run(ctx context.Context, name string, args ...string) error {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", name, err, string(out))
	}
	return nil
}

// Helper is the root half. It trusts nothing in Dir, which the agent's user can
// write: it takes the name of one operation from the request and nothing else.
type Helper struct {
	// Dir is where the request is and the result goes (power.Dir of the data
	// directory).
	Dir string
	// Run runs the command; nil uses ExecRunner.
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

// command is the command line of each operation: fixed here, never built from
// the request.
func command(op string) (string, []string) {
	switch op {
	case OpReboot:
		return "systemctl", []string{"reboot"}
	default:
		return "systemctl", []string{"poweroff"}
	}
}

// Apply takes the request, writes the result "accepted" and runs the operation's
// command. A request that is not valid, or names another operation, is removed
// and refused, and the failure is in the result.
func (h Helper) Apply(ctx context.Context) (Result, error) {
	var req Request
	present, valid := update.TakeControl(filepath.Join(h.Dir, requestName), &req)
	if !present {
		return Result{}, ErrNoRequest
	}
	if !valid {
		res := Result{ID: req.ID, Op: req.Op, Outcome: OutcomeFailed, Code: CodeInvalidRequest, Message: "the power request could not be read; it was removed", At: h.now()}
		_ = writeResult(h.Dir, res)
		return res, errors.New(res.Message)
	}
	return h.RunRequest(ctx, req)
}

// RunRequest executes a validated power request and writes result.json (#1008).
func (h Helper) RunRequest(ctx context.Context, req Request) (Result, error) {
	res := Result{ID: req.ID, Op: req.Op, At: h.now()}
	fail := func(code, msg string) (Result, error) {
		res.Outcome, res.Code, res.Message, res.At = OutcomeFailed, code, msg, h.now()
		_ = writeResult(h.Dir, res)
		return res, errors.New(msg)
	}
	if !ValidOp(req.Op) {
		res.Op = "" // never echo what the request said
		return fail(CodeUnknownOp, "this operation is not one the helper runs")
	}
	res.Outcome, res.Message = OutcomeAccepted, req.Op+" accepted"
	if err := writeResult(h.Dir, res); err != nil {
		return Result{}, err
	}
	run := h.Run
	if run == nil {
		run = ExecRunner{}
	}
	name, args := command(req.Op)
	if err := run.Run(ctx, name, args...); err != nil {
		return fail(CodeFailed, fmt.Sprintf("%s failed: %v", req.Op, err))
	}
	return res, nil
}
