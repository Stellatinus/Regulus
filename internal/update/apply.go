package update

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Installing an update takes root, which the hub does not have. The two sides
// talk through a directory the hub owns (ApplyDir): the hub writes a request,
// systemd notices it (regulus-update.path) and starts the helper, `regulus
// update-apply`, which re-checks everything itself and writes a result. The
// request names a version and nothing else; the helper never takes a path,
// a command or a checksum from it.

const (
	requestName = "request.json"
	resultName  = "result.json"

	// maxControlFile bounds what is read from the hub-owned directory.
	maxControlFile = 64 << 10
)

// Outcomes of an installation.
const (
	// OutcomeInstalling is written when the helper starts and replaced when it
	// ends.
	OutcomeInstalling = "installing"
	OutcomeApplied    = "applied"
	// OutcomeRolledBack: the new version was installed but did not come up
	// healthy, so the previous one was put back.
	OutcomeRolledBack = "rolled_back"
	// OutcomeFailed: nothing was changed.
	OutcomeFailed = "failed"
)

// ApplyRequest asks the helper to install a staged release.
type ApplyRequest struct {
	Version     string    `json:"version"`
	RequestedBy string    `json:"requested_by"`
	RequestedAt time.Time `json:"requested_at"`
	// Action and Items turn the request into a repair of the host (units,
	// directories and settings this version needs): Action is ActionHostRepair
	// and Items are ids from hostsync.Check. Empty Action is an update.
	Action string   `json:"action,omitempty"`
	Items  []string `json:"items,omitempty"`
}

// ApplyResult is what the helper reports.
type ApplyResult struct {
	Version string `json:"version"`
	From    string `json:"from,omitempty"`
	Outcome string `json:"outcome"`
	Message string `json:"message,omitempty"`
	// Code and Args say what Message says, for a translation (#368): a code
	// from the Apply* list below and its arguments. Both are add-only fields
	// of result.json (docs/versioning.md): an older helper writes none, and
	// then Message, in English, is all there is.
	Code string            `json:"code,omitempty"`
	Args map[string]string `json:"args,omitempty"`
	// Refused says that the installation did not fail but was refused by a
	// rule of this server, today RefusedPolicy (the local policy,
	// /etc/regulus/update-policy.yaml), so the Updates page can say that it is
	// the server's own policy and not a failure (#378). An add-only field of
	// result.json: a helper that does not write it is read through Code
	// (Policy).
	Refused     string    `json:"refused,omitempty"`
	RequestedBy string    `json:"requested_by,omitempty"`
	At          time.Time `json:"at"`
}

// Policy reports whether the installation was refused by the local policy,
// from Refused or, for a result an older helper wrote, from Code.
func (r ApplyResult) Policy() bool {
	return r.Refused == RefusedPolicy || IsPolicyCode(r.Code)
}

// ApplyDir is the directory, inside the hub's data directory, that the hub and
// the helper share. systemd watches the request file in it.
func ApplyDir(dataDir string) string { return filepath.Join(dataDir, "update-apply") }

// WriteRequest leaves a request for the helper. The file appears all at once.
func WriteRequest(dir string, req ApplyRequest) error {
	return writeJSON(filepath.Join(dir, requestName), req, 0o600)
}

// ReadRequest returns the request waiting for the helper, if any. A request
// that cannot be used (garbage, too large, a link, a FIFO) is not one.
func ReadRequest(dir string) (ApplyRequest, bool) {
	var req ApplyRequest
	ok := readJSON(filepath.Join(dir, requestName), &req)
	return req, ok
}

// requestState is what the helper finds when it looks for a request.
type requestState int

const (
	requestNone    requestState = iota // there is no file
	requestOK                          // a request that can be read
	requestInvalid                     // something is there that is not a request
)

// takeRequest reads the request and removes whatever is at its place, a valid
// request or not, so that the file that woke the helper cannot wake it again.
// systemd starts the helper for as long as the file exists, so an unreadable
// file left in place would start it over and over until the path unit gives
// up, and no later update would ever run. A symbolic link is removed, never
// followed.
func takeRequest(dir string) (ApplyRequest, requestState) {
	path := filepath.Join(dir, requestName)
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return ApplyRequest{}, requestNone
	}
	var req ApplyRequest
	ok := readJSON(path, &req)
	_ = os.Remove(path)
	if !ok {
		return ApplyRequest{}, requestInvalid
	}
	return req, requestOK
}

// WriteResult records the outcome. It is readable by the hub's user.
func WriteResult(dir string, res ApplyResult) error {
	return writeJSON(filepath.Join(dir, resultName), res, 0o644)
}

// ReadResult returns the last outcome the helper wrote, if any.
func ReadResult(dir string) (ApplyResult, bool) {
	var res ApplyResult
	ok := readJSON(filepath.Join(dir, resultName), &res)
	return res, ok
}

func readJSON(path string, v any) bool {
	f, err := openRegular(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	if info, err := f.Stat(); err != nil || info.Size() > maxControlFile {
		return false
	}
	return json.NewDecoder(limited(f, maxControlFile)).Decode(v) == nil
}

func writeJSON(path string, v any, mode os.FileMode) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// ErrNoRequest is returned by the installer when the hub left nothing to do.
var ErrNoRequest = errors.New("there is no update request")

// ConnectedName is the file an agent writes when the hub accepted it.
const ConnectedName = "connected.json"

// Connected is written by an agent each time the hub accepts it. After an
// update the helper reads it: an agent that connected again with the new
// version is a healthy one.
type Connected struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
}

// WriteConnected records that the agent of dataDir is connected.
func WriteConnected(dataDir string, c Connected) error {
	return writeJSON(filepath.Join(dataDir, ConnectedName), c, 0o644)
}

// ReadConnected returns what the agent of dataDir last wrote.
func ReadConnected(dataDir string) (Connected, bool) {
	var c Connected
	return c, readJSON(filepath.Join(dataDir, ConnectedName), &c)
}

// RunningName is the file a hub writes in its data directory once it serves
// (#312).
const RunningName = "running.json"

// Running is written by a hub each time it starts serving. After an update the
// helper reads it when the hub's local status socket cannot be reached (the
// hub runs without the socket when the data directory's path is too long for
// one, or the file system has no Unix sockets): a hub that started after the
// restart with the new version is a healthy one, like an agent that connected
// again (Connected). The socket is still asked first, because it proves the
// hub answers, not only that it got this far.
type Running struct {
	Version   string    `json:"version"`
	StartedAt time.Time `json:"started_at"`
	// StatusSocket is why the hub has no local status socket, empty while it
	// has one.
	StatusSocket string `json:"status_socket,omitempty"`
}

// WriteRunning records that the hub of dataDir is serving.
func WriteRunning(dataDir string, r Running) error {
	return writeJSON(filepath.Join(dataDir, RunningName), r, 0o644)
}

// ReadRunning returns what the hub of dataDir last wrote.
func ReadRunning(dataDir string) (Running, bool) {
	var r Running
	return r, readJSON(filepath.Join(dataDir, RunningName), &r)
}
