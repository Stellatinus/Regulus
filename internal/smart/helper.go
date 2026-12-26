package smart

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/CodexCircle/Regulus/internal/update"
)

// OpRead is the one operation of the helper: read every physical disk.
const OpRead = "smart.read"

// OpDiskSmartRead is the level-0 operation name on the unified root helper (#1012).
const OpDiskSmartRead = "disk.smart_read"

// Outcomes of a request.
const (
	OutcomeDone   = "done"
	OutcomeFailed = "failed"
)

// Codes of a result that is not done, for the agent's report.
const (
	CodeInvalidRequest = "smart_invalid_request"
	CodeUnknownOp      = "smart_unknown_op"
	// CodeNoSmartctl: smartmontools is not installed.
	CodeNoSmartctl = "smart_no_smartctl"
)

// Limits of one run, so that a machine with many disks, or a disk whose
// output never ends, cannot make the result unbounded.
const (
	// MaxDevices is how many disks one run reads.
	MaxDevices = 64
	// maxTotalOutput bounds the outputs of one run together.
	maxTotalOutput = 8 << 20
	// maxResultFile is the largest result the agent reads.
	maxResultFile = maxTotalOutput + 1<<20
	// MaxResponseBytes is the largest answer of disk.smart_read the agent
	// reads from the unified helper: a result, with its JSON escaping.
	MaxResponseBytes = 2 * maxResultFile
	// deviceTimeout bounds smartctl for one disk.
	deviceTimeout = 30 * time.Second
)

const (
	requestName = "request.json"
	resultName  = "result.json"
)

// devicePattern is the closed list of device names the helper reads: SCSI and
// SATA disks (sda), NVMe namespaces (nvme0n1), virtio (vda), Xen (xvda) and
// old IDE names (hda). Nothing else is ever put after /dev/.
var devicePattern = regexp.MustCompile(`^(sd[a-z]{1,4}|hd[a-z]{1,4}|vd[a-z]{1,4}|xvd[a-z]{1,4}|nvme[0-9]{1,3}n[0-9]{1,3})$`)

// ValidDevice reports whether name is one the helper may read.
func ValidDevice(name string) bool { return devicePattern.MatchString(name) }

// smartctlPaths are where smartctl is looked for: fixed places, never the
// PATH of whoever started the helper.
var smartctlPaths = []string{"/usr/sbin/smartctl", "/usr/bin/smartctl", "/sbin/smartctl", "/usr/local/sbin/smartctl"}

// Request asks the helper to read the disks.
type Request struct {
	// ID is chosen by the agent and echoed in the result.
	ID          string    `json:"id"`
	Op          string    `json:"op"`
	RequestedAt time.Time `json:"requested_at"`
}

// DeviceOutput is what smartctl printed for one disk.
type DeviceOutput struct {
	// Name is the kernel name of the disk (sda, nvme0n1).
	Name string `json:"name"`
	// ExitStatus is smartctl's exit status, a bit mask (see smartctl(8)).
	ExitStatus int `json:"exit_status"`
	// Output is the JSON smartctl printed, cut at MaxOutput.
	Output string `json:"output"`
	// Truncated says Output was cut.
	Truncated bool `json:"truncated,omitempty"`
	// Error is set when smartctl could not be run for this disk.
	Error string `json:"error,omitempty"`
}

// Result is what the helper reports. Like the other helpers' files it is only
// ever extended.
type Result struct {
	ID      string         `json:"id"`
	Outcome string         `json:"outcome"`
	Code    string         `json:"code,omitempty"`
	Message string         `json:"message,omitempty"`
	At      time.Time      `json:"at"`
	Devices []DeviceOutput `json:"devices,omitempty"`
}

// Dir is the directory, inside an agent's (or the hub's) data directory, that
// the agent and the helper share. systemd watches the request file in it.
func Dir(dataDir string) string { return filepath.Join(dataDir, "smart-read") }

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

// ReadResult returns the last result the helper wrote, if any. It reads a
// regular file only (never a link) and at most a bounded size.
func ReadResult(dir string) (Result, bool) {
	var res Result
	f, err := os.OpenFile(filepath.Join(dir, resultName), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return res, false
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxResultFile {
		return res, false
	}
	if err := json.NewDecoder(io.LimitReader(f, maxResultFile)).Decode(&res); err != nil {
		return Result{}, false
	}
	return res, true
}

// ErrNoRequest is returned by Apply when there is nothing to do.
var ErrNoRequest = errors.New("there is no disk health request")

// Runner runs smartctl for one device and returns what it printed (at most
// limit bytes, and whether there was more) and its exit status.
type Runner interface {
	Run(ctx context.Context, smartctl, device string, limit int) (out []byte, truncated bool, exit int, err error)
}

// ExecRunner runs the real smartctl.
type ExecRunner struct{}

// Run implements Runner. The arguments are fixed: JSON, everything smartctl
// reads with --xall (identity, health, attributes, logs, ATA device statistics),
// and not a disk that sleeps. --xall reads only; it starts no test and changes
// no setting.
func (ExecRunner) Run(ctx context.Context, smartctl, device string, limit int) ([]byte, bool, int, error) {
	cmd := exec.CommandContext(ctx, smartctl, "--json=c", "--xall", "--nocheck=standby", "/dev/"+device)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C"}
	var out limitedBuffer
	out.limit = limit
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		// smartctl's exit status is a bit mask: a failing disk or a disk with
		// no S.M.A.R.T. is not an error of the helper.
		return out.buf.Bytes(), out.over, exit.ExitCode(), nil
	}
	if err != nil {
		return nil, false, -1, err
	}
	return out.buf.Bytes(), out.over, 0, nil
}

// limitedBuffer keeps the first limit bytes and drops the rest.
type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
	over  bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	room := l.limit - l.buf.Len()
	if room <= 0 {
		l.over = l.over || len(p) > 0
		return len(p), nil
	}
	if len(p) > room {
		l.buf.Write(p[:room])
		l.over = true
		return len(p), nil
	}
	l.buf.Write(p)
	return len(p), nil
}

// Helper is the root half. It trusts nothing in Dir, which the agent's user
// can write: it reads the name of the operation from the request and nothing
// else.
type Helper struct {
	// Dir is where the request is and the result goes (smart.Dir of the data
	// directory).
	Dir string
	// SysBlock is where the disks are listed; empty is /sys/block.
	SysBlock string
	// Smartctl is the program; empty looks in the fixed places.
	Smartctl string
	// Run runs smartctl; nil uses ExecRunner.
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

func writeResult(dir string, res Result) error {
	return update.WriteControl(filepath.Join(dir, resultName), res, 0o644)
}

// findSmartctl returns the first smartctl of the fixed places that is a
// regular executable file.
func findSmartctl() string {
	for _, p := range smartctlPaths {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// Devices lists the disks under sysBlock whose names the helper may read and
// that have a medium (size above zero), sorted, at most MaxDevices.
func Devices(sysBlock string) []string {
	entries, err := os.ReadDir(sysBlock)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		name := e.Name()
		if !ValidDevice(name) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(sysBlock, name, "size"))
		if err != nil {
			continue
		}
		if n, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64); err != nil || n == 0 {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) > MaxDevices {
		names = names[:MaxDevices]
	}
	return names
}

// Apply takes the request, reads every disk and writes the result. A request
// that is not valid, or names another operation, is removed and refused, and
// the failure is in the result.
func (h Helper) Apply(ctx context.Context) (Result, error) {
	var req Request
	present, valid := update.TakeControl(filepath.Join(h.Dir, requestName), &req)
	if !present {
		return Result{}, ErrNoRequest
	}
	if !valid {
		res := Result{ID: clip(req.ID, 64), Outcome: OutcomeFailed, Code: CodeInvalidRequest, Message: "the disk health request could not be read; it was removed", At: h.now()}
		_ = writeResult(h.Dir, res)
		return res, errors.New(res.Message)
	}
	return h.RunRequest(ctx, req)
}

// RunRequest executes a validated S.M.A.R.T. read request and writes result.json (#1012).
func (h Helper) RunRequest(ctx context.Context, req Request) (Result, error) {
	res := Result{ID: clip(req.ID, 64), At: h.now()}
	fail := func(code, msg string) (Result, error) {
		res.Outcome, res.Code, res.Message, res.At = OutcomeFailed, code, msg, h.now()
		_ = writeResult(h.Dir, res)
		return res, errors.New(msg)
	}
	if req.Op != OpRead && req.Op != OpDiskSmartRead {
		return fail(CodeUnknownOp, "this operation is not one the helper runs")
	}
	smartctl := h.Smartctl
	if smartctl == "" {
		smartctl = findSmartctl()
	}
	if smartctl == "" {
		return fail(CodeNoSmartctl, "smartctl is not installed: install the smartmontools package")
	}
	run := h.Run
	if run == nil {
		run = ExecRunner{}
	}
	sysBlock := h.SysBlock
	if sysBlock == "" {
		sysBlock = "/sys/block"
	}
	total := 0
	for _, dev := range Devices(sysBlock) {
		d := DeviceOutput{Name: dev}
		limit := min(MaxOutput, maxTotalOutput-total)
		if limit <= 0 {
			d.Error = "the outputs of this run reached their limit"
			res.Devices = append(res.Devices, d)
			continue
		}
		dctx, cancel := context.WithTimeout(ctx, deviceTimeout)
		out, truncated, exit, err := run.Run(dctx, smartctl, dev, limit)
		cancel()
		if err != nil {
			d.Error = clip(err.Error(), 200)
		}
		d.Output, d.Truncated, d.ExitStatus = string(out), truncated, exit
		total += len(out)
		res.Devices = append(res.Devices, d)
	}
	res.Outcome, res.At = OutcomeDone, h.now()
	if err := writeResult(h.Dir, res); err != nil {
		return Result{}, err
	}
	return res, nil
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
