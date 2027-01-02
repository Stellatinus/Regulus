package apps

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/CodexCircle/Regulus/internal/update"
)

// DefaultAppsDir is where the apps live (the apps directory of docs/apps.md).
const DefaultAppsDir = "/var/lib/regulus-apps"

// ProjectPrefix is put before an app id to make the Compose project name, so
// Regulus' containers are told apart from the administrator's own.
const ProjectPrefix = "regulus-"

// The operations the root helper knows. This is the whole list: a request
// names one of them, and anything else is refused. None takes a command line,
// a package name or a path.
const (
	OpRuntimeInstall = "runtime.install"
	OpRefresh        = "apps.refresh"
	OpInstall        = "app.install"
	OpUpdate         = "app.update"
	OpStart          = "app.start"
	OpStop           = "app.stop"
	OpRestart        = "app.restart"
	OpRollback       = "app.rollback"
	OpRemove         = "app.remove"
)

// ValidOp reports whether op is one of the fixed operations.
func ValidOp(op string) bool {
	switch op {
	case OpRuntimeInstall, OpRefresh, OpInstall, OpUpdate, OpStart, OpStop, OpRestart, OpRollback, OpRemove:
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

// Codes of a Result's message (`apps.msg.<code>` in the dashboard).
const (
	CodeFailed                 = "apps_failed"             // op, detail
	CodeInvalidRequest         = "apps_invalid_request"    //
	CodeUnknownOp              = "apps_unknown_op"         // op
	CodeNotSupported           = "apps_not_supported"      // distro
	CodeRuntimeNotReady        = "apps_runtime_not_ready"  // missing
	CodeComposeMissing         = "apps_compose_missing"    //
	CodeDaemonDown             = "apps_daemon_down"        //
	CodeManifest               = "apps_manifest"           // code, detail
	CodeAlreadyInstalled       = "apps_already_installed"  // app
	CodeNotInstalled           = "apps_not_installed"      // app
	CodeBadID                  = "apps_bad_id"             // app
	CodeUnsafeDir              = "apps_unsafe_dir"         // app
	CodeTimeout                = "apps_timeout"            // op
	CodeNotVerified            = "apps_not_verified"       // detail
	CodeChecksum               = "apps_checksum"           // detail
	CodeUpdateRolledBack       = "apps_update_rolled_back" // app, from, to, reason
	CodeCustomApp              = "apps_custom_app"         // app
	CodeWorkloadsOptInRequired = "apps_workloads_opt_in_required"
	CodePureHubRefused         = "apps_pure_hub_refused"
	CodePortInUse              = "apps_port_in_use" // port, app
)

const (
	requestName  = "request.json"
	resultName   = "result.json"
	statusName   = "status.json"
	stateName    = "state.json"
	prevState    = "state.json.prev"
	manifest     = "app.yaml"
	prevManifest = "app.yaml.prev"
	secretsName  = "secrets.json"
	// The volume copy of an update in progress, the copy kept after it
	// succeeded for a manual rollback, and the data a rollback set aside.
	upgradeBackupDir = ".upgrade-backup"
	rollbackDir      = ".rollback-snapshot"
	failedDir        = ".upgrade-failed"
	replacedPrefix   = ".replaced-by-rollback-"
	outputTail       = 4 << 10
	firstUID         = 20000

	defaultHealthWait = 3 * time.Minute
	defaultHealthPoll = 2 * time.Second
)

// Request asks the helper to run one fixed operation.
type Request struct {
	ID string `json:"id"`
	Op string `json:"op"`
	// App is the app id of app.* operations. For app.install it is the name of
	// the app (or the store catalog id when Instance is set).
	App string `json:"app,omitempty"`
	// Instance, when set on app.install/app.update for a store app, names the
	// installed instance directory and compose project (e.g. radarr-kids)
	// independently from the catalog id (#1362).
	Instance string `json:"instance,omitempty"`
	// Manifest is the text of app.install (custom apps and backwards
	// compatibility).
	Manifest string `json:"manifest,omitempty"`
	// Custom marks the administrator's own file (Custom mode).
	Custom bool `json:"custom,omitempty"`
	// Source and Version identify a staged store app package for helper
	// re-verification (#807).
	Source  string `json:"source,omitempty"`
	Version string `json:"version,omitempty"`
	// DeleteData is app.remove's choice: delete the app's data too.
	DeleteData  bool      `json:"delete_data,omitempty"`
	RequestedBy string    `json:"requested_by,omitempty"`
	RequestedAt time.Time `json:"requested_at"`

	// In-memory store artifacts sent to a remote agent (#807); never written
	// into request.json.
	IndexJSON   []byte `json:"-"`
	IndexBundle []byte `json:"-"`
	PackageTGZ  []byte `json:"-"`
}

// Result is what the helper reports.
type Result struct {
	ID      string            `json:"id"`
	Op      string            `json:"op"`
	App     string            `json:"app,omitempty"`
	Outcome string            `json:"outcome"`
	Message string            `json:"message,omitempty"`
	Code    string            `json:"code,omitempty"`
	Args    map[string]string `json:"args,omitempty"`
	// Output is the end of what the command printed.
	Output    string    `json:"output,omitempty"`
	StartedAt time.Time `json:"started_at"`
	At        time.Time `json:"at"`
}

// State is the record of an installed app (<apps dir>/<id>/state.json). It
// holds nothing secret: the hub reads it.
type State struct {
	ID              string          `json:"id"`
	CatalogID       string          `json:"catalog_id,omitempty"`
	Title           string          `json:"title,omitempty"`
	Version         string          `json:"version,omitempty"`
	Custom          bool            `json:"custom,omitempty"`
	Source          string          `json:"source,omitempty"`
	UID             int             `json:"uid"`
	InstalledAt     time.Time       `json:"installed_at"`
	UpdatedAt       *time.Time      `json:"updated_at,omitempty"`
	PreviousVersion string          `json:"previous_version,omitempty"`
	Images          []string        `json:"images,omitempty"`
	Ports           []Port          `json:"ports,omitempty"`
	Volumes         []VolumeUse     `json:"volumes,omitempty"`
	Publish         *RegulusPublish `json:"publish,omitempty"`
}

// AppStatus is one app in the status the helper writes.
// CardMetric is one bounded key-value metric reported by an app for its
// dashboard card (#1468, UX-2).
type CardMetric struct {
	Key     string `json:"key"`
	LabelEN string `json:"label_en"`
	LabelIT string `json:"label_it"`
	Value   string `json:"value"`
	Unit    string `json:"unit,omitempty"`
}

// AppStatus is one installed app, its saved state and its live container status.
type AppStatus struct {
	State
	// Status is running, stopped, unhealthy, partial or missing.
	Status string `json:"status"`
	// Hub-enriched fields for the Apps page (#845, #805). Never written by the
	// helper or sent in agent heartbeats.
	UpdateConfirm       bool     `json:"update_confirm,omitempty"`
	UpdateConfirmSource string   `json:"update_confirm_source,omitempty"`
	UpdateAvailable     string   `json:"update_available,omitempty"`
	UpdateImages        []string `json:"update_images,omitempty"`
	UpdatePermissions   []string `json:"update_permissions,omitempty"`
	UpdateDigestNotice  bool     `json:"update_digest_notice,omitempty"`
	ReinstallNeeded     bool     `json:"reinstall_needed,omitempty"`
	ReinstallAvailable  bool     `json:"reinstall_available,omitempty"`
	// Hub-enriched live health & metrics reported via AppAPI (#1468, UX-2).
	HealthStatus   string       `json:"health_status,omitempty"`
	HealthLastSeen *time.Time   `json:"health_last_seen,omitempty"`
	Metrics        []CardMetric `json:"metrics,omitempty"`
}

// Status is <apps dir>/status.json, written by the helper (apps.refresh and
// after every operation) for the hub to read, because only the helper can ask
// the daemon.
type Status struct {
	Runtime Runtime     `json:"runtime"`
	Apps    []AppStatus `json:"apps"`
	At      time.Time   `json:"at"`
}

// Dir is the directory, inside the hub's data directory, that the hub and the
// helper share. systemd watches the request file in it.
func Dir(dataDir string) string { return filepath.Join(dataDir, "apps-apply") }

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

// ReadStatus returns the status the helper last wrote under appsDir, if any.
func ReadStatus(appsDir string) (Status, bool) {
	var st Status
	ok := update.ReadControl(filepath.Join(appsDir, statusName), &st)
	return st, ok
}

// ErrNoRequest is returned by Apply when there is nothing to do.
var ErrNoRequest = errors.New("there is no apps request")

// Helper is the root half. It trusts nothing in Dir, which the hub's user can
// write: it takes the name of one operation and a few values it validates
// itself.
type Helper struct {
	// Dir is where the request is and the result goes (Dir of the data
	// directory).
	Dir string
	// AppsDir is the apps directory; it must be an absolute path.
	AppsDir string
	// Run runs commands; nil uses ExecRunner.
	Run Runner
	// OSRelease is the path of os-release; empty means /etc/os-release.
	OSRelease string
	// VerifyStore re-verifies a staged store app package (signed index,
	// anti-rollback, SHA-256 and package contents) before installing or
	// updating (#807).
	VerifyStore func(ctx context.Context, source, id, version string) (manifest, code string, err error)
	// HealthWait is how long app.update waits for containers to become healthy
	// before restoring the previous definition (default 3 minutes). HealthPoll
	// is the interval between checks (default 2 seconds).
	HealthWait time.Duration
	HealthPoll time.Duration
	// Now defaults to time.Now.
	Now func() time.Time
	// Sleep replaces the one-second wait for a daemon that was just started; the
	// tests set it so they do not wait.
	Sleep func()
	// Chown changes the owner of a path; nil uses os.Chown. The tests replace
	// it because they do not run as root.
	Chown func(path string, uid, gid int) error
	// WorkloadsAllowed reports whether the node locally opted in to hosting
	// workloads (SEC-2); nil allows when called from legacy path-unit tests.
	WorkloadsAllowed func() bool
	// PureHub reports whether this node is a pure hub (NODE-1), which never
	// hosts workloads.
	PureHub func() bool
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

func (h Helper) chown(p string, uid, gid int) error {
	if h.Chown != nil {
		return h.Chown(p, uid, gid)
	}
	return os.Chown(p, uid, gid)
}

func (h Helper) osrelease() OSRelease {
	p := h.OSRelease
	if p == "" {
		p = "/etc/os-release"
	}
	return ReadOSRelease(p)
}

// opError is a failure with a code the dashboard translates.
type opError struct {
	code, msg, output string
	kv                []string
}

func (e *opError) Error() string { return e.msg }

func failf(code, msg string, kv ...string) *opError { return &opError{code: code, msg: msg, kv: kv} }

// Apply takes the request, runs its operation and writes the result. A failed
// operation is an error as well, so the service ends with a failure status.
func (h Helper) Apply(ctx context.Context) (Result, error) {
	var req Request
	present, valid := update.TakeControl(filepath.Join(h.Dir, requestName), &req)
	if !present {
		return Result{}, ErrNoRequest
	}
	if !valid {
		res := Result{ID: req.ID, Op: clean(req.Op, 40), StartedAt: h.now(), At: h.now(), Outcome: OutcomeFailed, Code: CodeInvalidRequest, Message: "the apps request could not be read; it was removed"}
		_ = writeResult(h.Dir, res)
		return res, errors.New(res.Message)
	}
	return h.ApplyRequest(ctx, req)
}

// ApplyRequest validates and executes a single apps Request without reading
// request.json; it is called by Apply and by the unified root helper (#1009).
func (h Helper) ApplyRequest(ctx context.Context, req Request) (Result, error) {
	res := Result{ID: req.ID, Op: clean(req.Op, 40), StartedAt: h.now()}
	finish := func(oe *opError) (Result, error) {
		res.At = h.now()
		if oe == nil {
			res.Outcome = OutcomeDone
			res.Message = res.Op + " finished"
			_ = writeResult(h.Dir, res)
			return res, nil
		}
		res.Outcome, res.Message, res.Code = OutcomeFailed, oe.msg, oe.code
		res.Output = tail(oe.output, outputTail)
		if len(oe.kv) > 0 {
			res.Args = map[string]string{}
			for i := 0; i+1 < len(oe.kv); i += 2 {
				res.Args[oe.kv[i]] = oe.kv[i+1]
			}
		}
		_ = writeResult(h.Dir, res)
		return res, errors.New(oe.msg)
	}
	if !ValidOp(req.Op) {
		return finish(failf(CodeUnknownOp, "this operation is not one the helper runs", "op", clean(req.Op, 40)))
	}
	if !filepath.IsAbs(h.AppsDir) {
		return finish(failf(CodeUnsafeDir, "the apps directory must be an absolute path"))
	}
	if req.Op != OpRefresh && req.Op != OpStop && req.Op != OpRemove {
		if h.PureHub != nil && h.PureHub() {
			return finish(failf(CodePureHubRefused, "a pure hub does not host workloads"))
		}
		if h.WorkloadsAllowed != nil && !h.WorkloadsAllowed() {
			return finish(failf(CodeWorkloadsOptInRequired, "this node has not opted in to hosting workloads locally"))
		}
	}
	res.Outcome, res.At = OutcomeRunning, h.now()
	if err := writeResult(h.Dir, res); err != nil {
		return Result{}, err
	}
	res.App = clean(req.App, 40)

	var oe *opError
	switch req.Op {
	case OpRuntimeInstall:
		oe = h.installRuntime(ctx)
	case OpRefresh:
		// Nothing to do but look.
	case OpInstall:
		oe = h.install(ctx, req)
	case OpUpdate:
		oe = h.update(ctx, req)
	case OpStart, OpStop, OpRestart:
		oe = h.control(ctx, req)
	case OpRollback:
		oe = h.rollback(ctx, req)
	case OpRemove:
		oe = h.remove(ctx, req)
	}
	if ctx.Err() != nil && oe != nil && oe.code != CodeUpdateRolledBack {
		oe = failf(CodeTimeout, "the operation took too long and was stopped", "op", req.Op)
	}
	// Whatever happened, say how things stand now.
	h.writeStatus(ctx)
	return finish(oe)
}

// installRuntime installs Docker and its Compose plugin from the distribution's
// own packages and starts the daemon.
func (h Helper) installRuntime(ctx context.Context) *opError {
	run := h.runner()
	plan := PlanInstall(h.osrelease())
	if !plan.Supported {
		return failf(CodeNotSupported, plan.Reason, "distro", plan.Distro)
	}
	step := func(name string, args ...string) *opError {
		o, e := run.Run(ctx, name, args...)
		if e != nil {
			return &opError{code: CodeFailed, msg: fmt.Sprintf("%s %s failed: %v", name, args[0], e), output: string(o),
				kv: []string{"op", OpRuntimeInstall, "detail", lastLine(string(o))}}
		}
		return nil
	}
	install := func(pkgs ...string) *opError {
		switch plan.Manager {
		case "apt":
			return step("apt-get", append([]string{"-q", "-y", "-o", "DPkg::Lock::Timeout=120", "install"}, pkgs...)...)
		default:
			return step("dnf", append([]string{"-y", "install"}, pkgs...)...)
		}
	}
	if _, e := run.Run(ctx, "docker", "--version"); e != nil {
		if plan.Manager == "apt" {
			if oe := step("apt-get", "-q", "-o", "DPkg::Lock::Timeout=120", "update"); oe != nil {
				return oe
			}
		}
		if oe := install(plan.Packages...); oe != nil {
			return oe
		}
	}
	if _, e := run.Run(ctx, "docker", "compose", "version"); e != nil {
		ok := false
		var last *opError
		for _, p := range plan.Compose {
			if oe := install(p); oe != nil {
				last = oe
				continue
			}
			if _, e := run.Run(ctx, "docker", "compose", "version"); e == nil {
				ok = true
				break
			}
		}
		if !ok {
			msg := "Docker is installed but no Compose plugin could be installed from this system's packages"
			if last != nil {
				return &opError{code: CodeComposeMissing, msg: msg, output: last.output}
			}
			return failf(CodeComposeMissing, msg)
		}
	}
	// Start now and at boot; a machine without systemd is left to its own
	// init (the check below says if the daemon is not there).
	_, _ = run.Run(ctx, "systemctl", "enable", "--now", "docker")
	if err := h.waitDaemon(ctx); err != nil {
		return failf(CodeDaemonDown, "Docker is installed but its daemon does not answer")
	}
	return nil
}

// waitDaemon gives a daemon that was just started up to 15 seconds to answer.
func (h Helper) waitDaemon(ctx context.Context) error {
	for i := 0; i < 15; i++ {
		if _, ok := CheckDaemon(ctx, h.runner()); ok {
			return nil
		}
		if h.Sleep != nil {
			h.Sleep()
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return errors.New("daemon down")
}

// ready checks that the runtime can run an app: docker, compose, daemon.
func (h Helper) ready(ctx context.Context) *opError {
	rt := h.runtimeNow(ctx)
	if rt.Ready {
		return nil
	}
	switch {
	case !rt.Installed:
		return failf(CodeRuntimeNotReady, "Docker is not installed on this machine", "missing", "docker")
	case !rt.Compose:
		return failf(CodeRuntimeNotReady, "the Compose plugin of Docker is not installed", "missing", "compose")
	default:
		return failf(CodeRuntimeNotReady, "Docker is installed but its daemon is not running", "missing", "daemon")
	}
}

func (h Helper) runtimeNow(ctx context.Context) Runtime {
	run := h.runner()
	rt := ProbeClient(ctx, run, h.osrelease())
	rt.Checked, rt.CheckedAt = true, h.now()
	if rt.Installed {
		if v, ok := CheckDaemon(ctx, run); ok {
			rt.Running = true
			if v != "" {
				rt.Version = v
			}
		}
	}
	rt.Finish()
	return rt
}

// appDir returns the directory of an app, after checking the id and that no
// part of the way there is a link.
func (h Helper) appDir(id string) (string, *opError) {
	if !ValidID(id) {
		return "", failf(CodeBadID, "this is not an app id", "app", clean(id, 40))
	}
	if fi, err := os.Lstat(h.AppsDir); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		return "", failf(CodeUnsafeDir, "the apps directory is a link", "app", id)
	}
	return filepath.Join(h.AppsDir, id), nil
}

// resolveManifest obtains and validates the manifest for install or update.
// Store apps are re-verified from their staged signed index and package when
// VerifyStore is set (#807).
func (h Helper) resolveManifest(ctx context.Context, req Request) (Check, string, *opError) {
	if req.Custom {
		pr := Parse([]byte(req.Manifest), Custom, req.App)
		if !pr.OK() {
			f := pr.Errors()[0]
			return Check{}, "", failf(CodeManifest, f.Message, "code", f.Code, "detail", f.Message)
		}
		return pr, req.Manifest, nil
	}
	text := req.Manifest
	if h.VerifyStore != nil {
		if req.Source == "" || req.Version == "" {
			return Check{}, "", failf(CodeNotVerified, "a store app requires source and version for helper verification", "detail", "missing source or version")
		}
		verified, code, err := h.VerifyStore(ctx, req.Source, req.App, req.Version)
		if err != nil {
			helperCode := CodeNotVerified
			if code == "checksum" {
				helperCode = CodeChecksum
			}
			return Check{}, "", failf(helperCode, err.Error(), "detail", err.Error())
		}
		text = verified
	} else if req.Source != "" {
		return Check{}, "", failf(CodeNotVerified, "no store signature verifier is configured", "detail", "no verifier")
	}
	pr := Parse([]byte(text), Official, req.App)
	if !pr.OK() {
		f := pr.Errors()[0]
		return Check{}, "", failf(CodeManifest, f.Message, "code", f.Code, "detail", f.Message)
	}
	if req.App != "" && pr.ID != req.App {
		return Check{}, "", failf(CodeManifest, fmt.Sprintf("manifest id %q does not match app %q", pr.ID, req.App), "code", CodeNameMismatch, "detail", pr.ID)
	}
	if req.Version != "" && pr.Manifest.Regulus.Version != req.Version {
		return Check{}, "", failf(CodeManifest, fmt.Sprintf("manifest version %q does not match requested %q", pr.Manifest.Regulus.Version, req.Version), "code", CodeRegulusInvalid, "detail", pr.Manifest.Regulus.Version)
	}
	return pr, text, nil
}

func (h Helper) targetInstance(req Request, prID string) (string, *opError) {
	id := prID
	if !req.Custom && req.Instance != "" {
		if !ValidID(req.Instance) {
			return "", failf(CodeBadID, "invalid instance name", "app", req.Instance)
		}
		id = req.Instance
	}
	return id, nil
}

func (h Helper) checkPortCollisions(instanceID string, ports []Port) *opError {
	if len(ports) == 0 {
		return nil
	}
	type portKey struct {
		host  string
		proto string
	}
	want := make(map[portKey]bool, len(ports))
	for _, p := range ports {
		if p.Host == "" {
			continue
		}
		proto := strings.ToLower(p.Protocol)
		if proto == "" {
			proto = "tcp"
		}
		want[portKey{host: p.Host, proto: proto}] = true
	}
	if len(want) == 0 {
		return nil
	}
	entries, err := os.ReadDir(h.AppsDir)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == instanceID {
			continue
		}
		var st State
		if !update.ReadControl(filepath.Join(h.AppsDir, e.Name(), stateName), &st) {
			continue
		}
		for _, op := range st.Ports {
			if op.Host == "" {
				continue
			}
			proto := strings.ToLower(op.Protocol)
			if proto == "" {
				proto = "tcp"
			}
			if want[portKey{host: op.Host, proto: proto}] {
				otherID := st.ID
				if otherID == "" {
					otherID = e.Name()
				}
				return failf(CodePortInUse, fmt.Sprintf("host port %s/%s is already used by %s", op.Host, proto, otherID),
					"port", fmt.Sprintf("%s/%s", op.Host, proto), "app", otherID)
			}
		}
	}
	return nil
}

func (h Helper) install(ctx context.Context, req Request) *opError {
	pr, rawText, oe := h.resolveManifest(ctx, req)
	if oe != nil {
		return oe
	}
	id, oe := h.targetInstance(req, pr.ID)
	if oe != nil {
		return oe
	}
	dir, oe := h.appDir(id)
	if oe != nil {
		return oe
	}
	if oe := h.ready(ctx); oe != nil {
		return oe
	}
	if _, err := os.Stat(filepath.Join(dir, stateName)); err == nil {
		return failf(CodeAlreadyInstalled, "an app with this name is installed already", "app", id)
	}
	if oe := h.checkPortCollisions(id, pr.Summary.Ports); oe != nil {
		return oe
	}
	uid, err := h.nextUID()
	if err != nil {
		return failf(CodeFailed, err.Error(), "op", OpInstall)
	}
	fresh := false
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		fresh = true
	}
	if err := os.MkdirAll(h.AppsDir, 0o755); err != nil {
		return failf(CodeFailed, err.Error(), "op", OpInstall)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return failf(CodeFailed, err.Error(), "op", OpInstall)
	}
	undo := func() {
		if fresh {
			_ = os.RemoveAll(dir)
		} else {
			_ = os.Remove(filepath.Join(dir, manifest))
		}
	}

	vars := map[string]string{"app.uid": strconv.Itoa(uid), "app.gid": strconv.Itoa(uid)}
	m := pr.Manifest
	for _, vn := range sortedKeys(m.Regulus.Volumes) {
		vd := filepath.Join(dir, vn)
		if err := os.MkdirAll(vd, 0o700); err != nil {
			undo()
			return failf(CodeFailed, err.Error(), "op", OpInstall)
		}
		_ = os.Chmod(vd, 0o700)
		if err := h.chown(vd, uid, uid); err != nil {
			undo()
			return failf(CodeFailed, "cannot give the volume to the app's user: "+err.Error(), "op", OpInstall)
		}
		vars["volume."+vn] = vd
	}
	secrets, err := h.secrets(dir, m.Regulus.Secrets)
	if err != nil {
		undo()
		return failf(CodeFailed, err.Error(), "op", OpInstall)
	}
	for k, v := range secrets {
		vars["secret."+k] = v
	}
	text, err := Render(rawText, vars)
	if err != nil {
		undo()
		return failf(CodeManifest, err.Error(), "code", CodeTemplateUnknown, "detail", err.Error())
	}
	if err := os.WriteFile(filepath.Join(dir, manifest), []byte(text), 0o600); err != nil {
		undo()
		return failf(CodeFailed, err.Error(), "op", OpInstall)
	}
	out, err := h.compose(ctx, id, "up", "-d", "--remove-orphans")
	if err != nil {
		_, _ = h.compose(ctx, id, "down", "--remove-orphans")
		undo()
		return &opError{code: CodeFailed, msg: "docker compose up failed: " + err.Error(), output: string(out),
			kv: []string{"op", OpInstall, "detail", lastLine(string(out))}}
	}
	var catalogID string
	if !req.Custom {
		catalogID = pr.ID
	}
	st := State{
		ID: id, CatalogID: catalogID, Title: m.Regulus.Title["en"], Version: m.Regulus.Version, Custom: req.Custom, Source: req.Source,
		UID: uid, InstalledAt: h.now(), Images: pr.Summary.Images, Ports: pr.Summary.Ports,
		Volumes: pr.Summary.Volumes, Publish: m.Regulus.Publish,
	}
	if err := update.WriteControl(filepath.Join(dir, stateName), st, 0o644); err != nil {
		return failf(CodeFailed, err.Error(), "op", OpInstall)
	}
	return nil
}

// update upgrades a store-installed app to a new verified manifest version
// (#805), keeping the previous definition and automatically rolling back if
// the updated containers fail to become healthy within HealthWait.
func (h Helper) update(ctx context.Context, req Request) *opError {
	if req.Custom {
		return failf(CodeCustomApp, "custom apps cannot be updated from the store", "app", clean(req.App, 40))
	}
	pr, rawText, oe := h.resolveManifest(ctx, req)
	if oe != nil {
		return oe
	}
	id, oe := h.targetInstance(req, pr.ID)
	if oe != nil {
		return oe
	}
	dir, oe := h.installedDir(id)
	if oe != nil {
		return oe
	}
	var oldState State
	if !update.ReadControl(filepath.Join(dir, stateName), &oldState) {
		return failf(CodeNotInstalled, "the installed state of this app cannot be read", "app", id)
	}
	if oldState.Custom {
		return failf(CodeCustomApp, "custom apps cannot be updated from the store", "app", id)
	}
	if oldState.CatalogID != "" && oldState.CatalogID != pr.ID {
		return failf(CodeManifest, fmt.Sprintf("installed app %q belongs to catalog %q, not %q", id, oldState.CatalogID, pr.ID), "code", CodeNameMismatch, "detail", pr.ID)
	}
	oldManifest, err := os.ReadFile(filepath.Join(dir, manifest))
	if err != nil {
		return failf(CodeFailed, "cannot read the current manifest: "+err.Error(), "op", OpUpdate)
	}
	if oe := h.ready(ctx); oe != nil {
		return oe
	}
	uid := oldState.UID
	m := pr.Manifest
	volNames := mergeVolumeNames(volumeNames(oldState.Volumes), sortedKeys(m.Regulus.Volumes))
	backupRoot := filepath.Join(dir, upgradeBackupDir)
	// A copy left by an interrupted update may be the only good one.
	if _, err := os.Lstat(backupRoot); !errors.Is(err, fs.ErrNotExist) {
		return failf(CodeFailed, "an interrupted update left a copy of the data in "+backupRoot+": check the app's data, then remove it", "op", OpUpdate)
	}
	// Stop the app so the copy of its volumes is consistent (#1342, UPD-5, ENG-5).
	restart := func() {
		rctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		_, _ = h.compose(rctx, id, "up", "-d", "--remove-orphans")
	}
	if out, err := h.compose(ctx, id, "stop"); err != nil {
		restart()
		return &opError{code: CodeFailed, msg: "cannot stop the app before the update: " + err.Error(), output: string(out), kv: []string{"op", OpUpdate}}
	}
	if err := h.snapshotVolumes(dir, backupRoot, volNames); err != nil {
		_ = os.RemoveAll(backupRoot)
		restart()
		return failf(CodeFailed, "cannot snapshot volumes before update: "+err.Error(), "op", OpUpdate)
	}
	// abort undoes a failure that happens before the new version starts.
	abort := func(code, msg string, kv ...string) *opError {
		_ = os.WriteFile(filepath.Join(dir, manifest), oldManifest, 0o600)
		_ = os.RemoveAll(backupRoot)
		restart()
		return failf(code, msg, kv...)
	}

	vars := map[string]string{"app.uid": strconv.Itoa(uid), "app.gid": strconv.Itoa(uid)}
	for _, vn := range sortedKeys(m.Regulus.Volumes) {
		vd := filepath.Join(dir, vn)
		if err := os.MkdirAll(vd, 0o700); err != nil {
			return abort(CodeFailed, err.Error(), "op", OpUpdate)
		}
		_ = os.Chmod(vd, 0o700)
		if err := h.chown(vd, uid, uid); err != nil {
			return abort(CodeFailed, "cannot give the volume to the app's user: "+err.Error(), "op", OpUpdate)
		}
		vars["volume."+vn] = vd
	}
	secrets, err := h.secrets(dir, m.Regulus.Secrets)
	if err != nil {
		return abort(CodeFailed, err.Error(), "op", OpUpdate)
	}
	for k, v := range secrets {
		vars["secret."+k] = v
	}
	text, err := Render(rawText, vars)
	if err != nil {
		return abort(CodeManifest, err.Error(), "code", CodeTemplateUnknown, "detail", err.Error())
	}
	if err := os.WriteFile(filepath.Join(dir, manifest), []byte(text), 0o600); err != nil {
		return abort(CodeFailed, err.Error(), "op", OpUpdate)
	}

	rollback := func(reason, detail string) *opError {
		// Use background context briefly in case ctx timed out while waiting for health.
		rctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		_, _ = h.compose(rctx, id, "down", "--remove-orphans")
		_ = os.WriteFile(filepath.Join(dir, manifest), oldManifest, 0o600)
		_ = update.WriteControl(filepath.Join(dir, stateName), oldState, 0o644)
		failed := filepath.Join(dir, failedDir)
		_ = os.RemoveAll(failed)
		if err := swapVolumes(dir, backupRoot, failed, volNames); err != nil {
			// The copy stays where it is: nothing is deleted or started.
			return &opError{code: CodeFailed, msg: "the update failed and the data could not be restored, the copy is in " + backupRoot + ": " + err.Error(), output: detail, kv: []string{"op", OpUpdate}}
		}
		_ = os.RemoveAll(failed)
		_ = os.RemoveAll(backupRoot)
		_, _ = h.compose(rctx, id, "up", "-d", "--remove-orphans")
		return &opError{
			code:   CodeUpdateRolledBack,
			msg:    fmt.Sprintf("%s %s did not become healthy; restored %s", id, m.Regulus.Version, oldState.Version),
			output: detail,
			kv:     []string{"app", id, "from", oldState.Version, "to", m.Regulus.Version, "reason", reason},
		}
	}

	if out, err := h.compose(ctx, id, "up", "-d", "--remove-orphans"); err != nil {
		return rollback("compose_up_failed", string(out))
	}
	if reason, detail, ok := h.waitHealthy(ctx, id); !ok {
		return rollback(reason, detail)
	}

	now := h.now()
	src := req.Source
	if src == "" {
		src = oldState.Source
	}
	newState := State{
		ID: id, CatalogID: pr.ID, Title: m.Regulus.Title["en"], Version: m.Regulus.Version, Custom: false, Source: src,
		UID: uid, InstalledAt: oldState.InstalledAt, UpdatedAt: &now, PreviousVersion: oldState.Version,
		Images: pr.Summary.Images, Ports: pr.Summary.Ports, Volumes: pr.Summary.Volumes, Publish: m.Regulus.Publish,
	}
	if err := update.WriteControl(filepath.Join(dir, stateName), newState, 0o644); err != nil {
		return failf(CodeFailed, err.Error(), "op", OpUpdate)
	}
	// Keep the previous version with the data it ran on, for a manual rollback.
	kept := filepath.Join(dir, rollbackDir)
	if err := os.RemoveAll(kept); err != nil {
		return failf(CodeFailed, err.Error(), "op", OpUpdate)
	}
	if len(volNames) > 0 {
		if err := os.Rename(backupRoot, kept); err != nil {
			return failf(CodeFailed, err.Error(), "op", OpUpdate)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, prevManifest), oldManifest, 0o600); err != nil {
		return failf(CodeFailed, err.Error(), "op", OpUpdate)
	}
	if err := update.WriteControl(filepath.Join(dir, prevState), oldState, 0o644); err != nil {
		return failf(CodeFailed, err.Error(), "op", OpUpdate)
	}
	return nil
}

func (h Helper) rollback(ctx context.Context, req Request) *opError {
	dir, oe := h.installedDir(req.App)
	if oe != nil {
		return oe
	}
	id := req.App
	oldManifest, err := os.ReadFile(filepath.Join(dir, prevManifest))
	if err != nil {
		return failf(CodeFailed, "no previous version is available to roll back", "op", OpRollback)
	}
	var oldState State
	if !update.ReadControl(filepath.Join(dir, prevState), &oldState) {
		return failf(CodeFailed, "no previous state is available to roll back", "op", OpRollback)
	}
	newManifest, err := os.ReadFile(filepath.Join(dir, manifest))
	if err != nil {
		return failf(CodeFailed, err.Error(), "op", OpRollback)
	}
	var newState State
	if !update.ReadControl(filepath.Join(dir, stateName), &newState) {
		return failf(CodeNotInstalled, "the installed state of this app cannot be read", "app", id)
	}
	// A rollback brings the data of that version back, or is refused (UPD-5).
	vols := volumeNames(oldState.Volumes)
	kept := filepath.Join(dir, rollbackDir)
	for _, vn := range vols {
		if _, err := os.Stat(filepath.Join(kept, vn)); err != nil {
			return failf(CodeFailed, "the data of the previous version was not kept, so it cannot be restored", "op", OpRollback)
		}
	}
	if oe := h.ready(ctx); oe != nil {
		return oe
	}
	restart := func() {
		rctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		_, _ = h.compose(rctx, id, "up", "-d", "--remove-orphans")
	}
	if out, err := h.compose(ctx, id, "stop"); err != nil {
		restart()
		return &opError{code: CodeFailed, msg: "cannot stop the app before the rollback: " + err.Error(), output: string(out), kv: []string{"op", OpRollback}}
	}
	// The newer data is set aside, never deleted (ENG-5).
	aside := filepath.Join(dir, replacedPrefix+strconv.FormatInt(h.now().UnixNano(), 10))
	if err := swapVolumes(dir, kept, aside, vols); err != nil {
		return failf(CodeFailed, "cannot restore the data, the newer data is in "+aside+": "+err.Error(), "op", OpRollback)
	}
	// undo goes back to the newer version and its data.
	undo := func(msg, output string) *opError {
		rctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		_, _ = h.compose(rctx, id, "down", "--remove-orphans")
		if err := swapVolumes(dir, aside, kept, vols); err != nil {
			return &opError{code: CodeFailed, msg: msg + "; the newer data is in " + aside + ": " + err.Error(), output: output, kv: []string{"op", OpRollback}}
		}
		_ = os.Remove(aside)
		_ = os.WriteFile(filepath.Join(dir, manifest), newManifest, 0o600)
		_ = update.WriteControl(filepath.Join(dir, stateName), newState, 0o644)
		restart()
		return &opError{code: CodeFailed, msg: msg, output: output, kv: []string{"op", OpRollback}}
	}
	if err := os.WriteFile(filepath.Join(dir, manifest), oldManifest, 0o600); err != nil {
		return undo(err.Error(), "")
	}
	if err := update.WriteControl(filepath.Join(dir, stateName), oldState, 0o644); err != nil {
		return undo(err.Error(), "")
	}
	if out, err := h.compose(ctx, id, "up", "-d", "--remove-orphans"); err != nil {
		return undo("compose failed during rollback: "+err.Error(), string(out))
	}
	if reason, detail, ok := h.waitHealthy(ctx, id); !ok {
		return undo("rolled back version did not become healthy ("+reason+")", detail)
	}
	_ = os.RemoveAll(kept)
	_ = os.Remove(filepath.Join(dir, prevManifest))
	_ = os.Remove(filepath.Join(dir, prevState))
	return nil
}

func volumeNames(vols []VolumeUse) []string {
	out := make([]string, 0, len(vols))
	for _, v := range vols {
		if v.Kind == "volume" && v.Source != "" {
			out = append(out, v.Source)
		}
	}
	return out
}

func mergeVolumeNames(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range append(append([]string(nil), a...), b...) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func (h Helper) snapshotVolumes(appDir, backupRoot string, volumes []string) error {
	if len(volumes) == 0 {
		return nil
	}
	if err := os.MkdirAll(backupRoot, 0o700); err != nil {
		return err
	}
	for _, vn := range volumes {
		src := filepath.Join(appDir, vn)
		if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		if err := h.copyTree(src, filepath.Join(backupRoot, vn)); err != nil {
			return err
		}
	}
	return nil
}

// swapVolumes moves each volume that has a copy in from into the app's
// directory, and what was there into aside. It renames, so it deletes nothing.
func swapVolumes(appDir, from, aside string, volumes []string) error {
	for _, vn := range volumes {
		src := filepath.Join(from, vn)
		if _, err := os.Lstat(src); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		if err := os.MkdirAll(aside, 0o700); err != nil {
			return err
		}
		dst := filepath.Join(appDir, vn)
		if err := os.Rename(dst, filepath.Join(aside, vn)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := os.Rename(src, dst); err != nil {
			return err
		}
	}
	return nil
}

// copyTree copies src to dst keeping each file's owner and mode: containers
// may write as users other than the app's. Sockets and pipes are skipped.
func (h Helper) copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return errors.New("cannot read the owner of " + path)
		}
		switch {
		case d.IsDir():
			if err := os.MkdirAll(target, 0o700); err != nil {
				return err
			}
		case info.Mode()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if err := os.Symlink(link, target); err != nil {
				return err
			}
			if h.Chown != nil {
				return nil
			}
			return os.Lchown(target, int(st.Uid), int(st.Gid))
		case info.Mode().IsRegular():
			if err := copyFile(path, target); err != nil {
				return err
			}
		default:
			return nil
		}
		if err := h.chown(target, int(st.Uid), int(st.Gid)); err != nil {
			return err
		}
		return os.Chmod(target, info.Mode()&(fs.ModePerm|fs.ModeSetuid|fs.ModeSetgid|fs.ModeSticky))
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func (h Helper) waitHealthy(ctx context.Context, id string) (reason, detail string, ok bool) {
	wait := h.HealthWait
	if wait <= 0 {
		wait = defaultHealthWait
	}
	poll := h.HealthPoll
	if poll <= 0 {
		poll = defaultHealthPoll
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	tick := time.NewTicker(poll)
	defer tick.Stop()
	var lastOut string
	for {
		out, err := h.compose(ctx, id, "ps", "--all", "--format", "json")
		if err == nil {
			lastOut = string(out)
			switch ParsePSHealth(lastOut) {
			case "healthy":
				return "", "", true
			case "unhealthy":
				return "unhealthy", lastOut, false
			}
		} else {
			lastOut = string(out)
		}
		select {
		case <-ctx.Done():
			return "health_timeout", lastOut, false
		case <-deadline.C:
			return "health_timeout", lastOut, false
		case <-tick.C:
		}
	}
}

// control starts, stops or restarts an installed app.
func (h Helper) control(ctx context.Context, req Request) *opError {
	dir, oe := h.installedDir(req.App)
	if oe != nil {
		return oe
	}
	_ = dir
	if oe := h.ready(ctx); oe != nil {
		return oe
	}
	var out []byte
	var err error
	switch req.Op {
	case OpStart:
		// up -d, not start: it also makes a container that was removed by hand.
		out, err = h.compose(ctx, req.App, "up", "-d", "--remove-orphans")
	case OpStop:
		out, err = h.compose(ctx, req.App, "stop")
	case OpRestart:
		out, err = h.compose(ctx, req.App, "restart")
	}
	if err != nil {
		return &opError{code: CodeFailed, msg: fmt.Sprintf("%s failed: %v", req.Op, err), output: string(out),
			kv: []string{"op", req.Op, "detail", lastLine(string(out))}}
	}
	return nil
}

// remove takes an app away; its data stays unless DeleteData. When DeleteData
// is true, images of the app are also removed if no other installed app or
// container on the machine uses them (#894).
func (h Helper) remove(ctx context.Context, req Request) *opError {
	dir, oe := h.installedDir(req.App)
	if oe != nil {
		return oe
	}
	if oe := h.ready(ctx); oe != nil {
		return oe
	}
	var removingState State
	_ = update.ReadControl(filepath.Join(dir, stateName), &removingState)

	args := []string{"down", "--remove-orphans"}
	if req.DeleteData {
		args = append(args, "--volumes")
	}
	if out, err := h.compose(ctx, req.App, args...); err != nil {
		return &opError{code: CodeFailed, msg: "docker compose down failed: " + err.Error(), output: string(out),
			kv: []string{"op", OpRemove, "detail", lastLine(string(out))}}
	}
	if req.DeleteData {
		if err := os.RemoveAll(dir); err != nil {
			return failf(CodeFailed, err.Error(), "op", OpRemove)
		}
		h.removeUnusedImages(ctx, req.App, removingState.Images)
		return nil
	}
	// Keep the data and the secrets; take away what makes it an installed app.
	_ = os.Remove(filepath.Join(dir, prevManifest))
	_ = os.Remove(filepath.Join(dir, prevState))
	_ = os.Remove(filepath.Join(dir, manifest))
	_ = os.Remove(filepath.Join(dir, stateName))
	return nil
}

// removeUnusedImages deletes images from a removed app only when no other
// Regulus app or container on the machine references them (#894). Never uses -f.
func (h Helper) removeUnusedImages(ctx context.Context, removedID string, images []string) {
	if len(images) == 0 {
		return
	}
	usedByApps := map[string]bool{}
	if entries, err := os.ReadDir(h.AppsDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() || e.Name() == removedID {
				continue
			}
			var st State
			if update.ReadControl(filepath.Join(h.AppsDir, e.Name(), stateName), &st) {
				for _, img := range st.Images {
					usedByApps[img] = true
				}
			}
		}
	}
	run := h.runner()
	seen := map[string]bool{}
	for _, img := range images {
		if img == "" || seen[img] || usedByApps[img] {
			continue
		}
		seen[img] = true
		out, err := run.Run(ctx, "docker", "ps", "-a", "--filter", "ancestor="+img, "-q")
		if err != nil || strings.TrimSpace(string(out)) != "" {
			continue
		}
		_, _ = run.Run(ctx, "docker", "image", "rm", img)
	}
}

func (h Helper) installedDir(id string) (string, *opError) {
	dir, oe := h.appDir(id)
	if oe != nil {
		return "", oe
	}
	if _, err := os.Stat(filepath.Join(dir, stateName)); err != nil {
		return "", failf(CodeNotInstalled, "this app is not installed", "app", id)
	}
	return dir, nil
}

// compose runs docker compose on the app's project.
func (h Helper) compose(ctx context.Context, id string, args ...string) ([]byte, error) {
	full := append([]string{"compose", "-p", ProjectPrefix + id, "-f", filepath.Join(h.AppsDir, id, manifest), "--project-directory", filepath.Join(h.AppsDir, id)}, args...)
	return h.runner().Run(ctx, "docker", full...)
}

// nextUID returns the first user id from 20000 that no installed app has.
func (h Helper) nextUID() (int, error) {
	used := map[int]bool{}
	entries, err := os.ReadDir(h.AppsDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	for _, e := range entries {
		var st State
		if e.IsDir() && update.ReadControl(filepath.Join(h.AppsDir, e.Name(), stateName), &st) {
			used[st.UID] = true
		}
	}
	for u := firstUID; ; u++ {
		if !used[u] {
			return u, nil
		}
	}
}

// secrets returns the generated secrets of an app: the ones kept from an
// earlier install of the same app (its data was kept), and new ones for the
// others. They are in a file only root reads.
func (h Helper) secrets(dir string, decl map[string]RegulusSecret) (map[string]string, error) {
	have := map[string]string{}
	p := filepath.Join(dir, secretsName)
	if b, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(b, &have)
	}
	changed := false
	for _, k := range sortedKeys(decl) {
		if _, ok := have[k]; ok {
			continue
		}
		n := decl[k].Generate
		if n < 16 {
			n = 32
		}
		b := make([]byte, n)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		have[k] = hex.EncodeToString(b)
		changed = true
	}
	if changed {
		b, _ := json.Marshal(have)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			return nil, err
		}
	}
	return have, nil
}

// writeStatus writes status.json: the runtime and every installed app, with
// its state as Compose says it.
func (h Helper) writeStatus(ctx context.Context) {
	st := Status{Runtime: h.runtimeNow(ctx), Apps: []AppStatus{}, At: h.now()}
	entries, _ := os.ReadDir(h.AppsDir)
	for _, e := range entries {
		var s State
		if !e.IsDir() || !update.ReadControl(filepath.Join(h.AppsDir, e.Name(), stateName), &s) || !ValidID(s.ID) || s.ID != e.Name() {
			continue
		}
		if len(s.Volumes) == 0 {
			if sub, err := os.ReadDir(filepath.Join(h.AppsDir, s.ID)); err == nil {
				for _, d := range sub {
					if d.IsDir() && !strings.HasPrefix(d.Name(), ".") {
						s.Volumes = append(s.Volumes, VolumeUse{Kind: "volume", Source: d.Name(), Target: d.Name()})
					}
				}
			}
		}
		a := AppStatus{State: s, Status: "missing"}
		if st.Runtime.Ready {
			if out, err := h.compose(ctx, s.ID, "ps", "--all", "--format", "json"); err == nil {
				a.Status = ParsePS(string(out))
			}
		}
		st.Apps = append(st.Apps, a)
	}
	sort.Slice(st.Apps, func(i, j int) bool { return st.Apps[i].ID < st.Apps[j].ID })
	if err := os.MkdirAll(h.AppsDir, 0o755); err == nil {
		_ = update.WriteControl(filepath.Join(h.AppsDir, statusName), st, 0o644)
	}
}

type psContainer struct {
	State  string `json:"State"`
	Health string `json:"Health"`
}

func parsePSContainers(out string) []psContainer {
	var cs []psContainer
	out = strings.TrimSpace(out)
	if strings.HasPrefix(out, "[") {
		_ = json.Unmarshal([]byte(out), &cs)
	} else {
		for _, line := range strings.Split(out, "\n") {
			var c psContainer
			if json.Unmarshal([]byte(strings.TrimSpace(line)), &c) == nil && c.State != "" {
				cs = append(cs, c)
			}
		}
	}
	return cs
}

// ParsePS reduces the output of `docker compose ps --all --format json` (one
// JSON object per line, or one array, depending on the version) to a state:
// running, unhealthy, partial (some containers run), stopped, or missing when
// there is no container.
func ParsePS(out string) string {
	cs := parsePSContainers(out)
	if len(cs) == 0 {
		return "missing"
	}
	running, unhealthy := 0, 0
	for _, c := range cs {
		if c.State == "running" {
			running++
			if c.Health == "unhealthy" {
				unhealthy++
			}
		}
	}
	switch {
	case unhealthy > 0:
		return "unhealthy"
	case running == len(cs):
		return "running"
	case running > 0:
		return "partial"
	}
	return "stopped"
}

// ParsePSHealth summarizes container health during an update: "healthy" when
// all containers run and none is starting or unhealthy, "starting" when still
// coming up, and "unhealthy" when any container is unhealthy, exited, dead or
// missing.
func ParsePSHealth(out string) string {
	cs := parsePSContainers(out)
	if len(cs) == 0 {
		return "unhealthy"
	}
	starting := false
	for _, c := range cs {
		if c.Health == "unhealthy" || c.State == "exited" || c.State == "dead" || c.State == "removing" {
			return "unhealthy"
		}
		if c.State != "running" || c.Health == "starting" {
			starting = true
		}
	}
	if starting {
		return "starting"
	}
	return "healthy"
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

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}
