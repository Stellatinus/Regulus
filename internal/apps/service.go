package apps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

// Audit events of the apps (docs/apps.md, "Lifecycle").
const (
	EventRuntimeInstalled    = "apps_runtime_installed"
	EventInstalled           = "app_installed"
	EventUpdated             = "app_updated"
	EventUpdateRolledBack    = "app_update_rolled_back"
	EventUpdatePolicyChanged = "app_update_policy_changed"
	EventStarted             = "app_started"
	EventStopped             = "app_stopped"
	EventRestarted           = "app_restarted"
	EventRolledBack          = "app_rolled_back"
	EventRemoved             = "app_removed"
	EventChangeFailed        = "app_change_failed"
)

// Codes of an Error, stable for the dashboard and the API.
const (
	ErrHelperMissing         = "helper_missing"
	ErrBusy                  = "busy"
	ErrHelperTimeout         = "helper_timeout"
	ErrHelperFailed          = "helper_failed"
	ErrManifestRefused       = "manifest_refused"
	ErrRuntimeMissing        = "runtime_missing"
	ErrNotFound              = "not_found"
	ErrBadName               = "bad_name"
	ErrAlreadyInstalled      = "already_installed"
	ErrUpToDate              = "up_to_date"
	ErrUpdateConfirmRequired = "update_confirm_required"
	ErrUpdateRolledBack      = "update_rolled_back"
	// ErrNodeOffline: the node is not connected. ErrNodeTooOld: its agent does
	// not know apps (or is kept only to be updated).
	ErrNodeOffline             = "node_offline"
	ErrNodeTooOld              = "agent_too_old"
	ErrWorkloadsOptInRequired  = "workloads_opt_in_required"
	ErrPureHubRefused          = "pure_hub_refused"
	ErrInstanceNodeUnsupported = "instance_node_unsupported"
)

// Error is a refusal with a stable code. For a refusal by the validator Check
// holds the findings; for one by the helper Helper is the helper's code.
type Error struct {
	Code    string
	Msg     string
	Helper  string
	Args    map[string]string
	Output  string
	Check   *Check
	Missing []string
}

func (e *Error) Error() string { return e.Msg }

func errf(code, format string, a ...any) *Error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, a...)}
}

// helperUnit is the path unit that starts the root helper.
const helperUnit = "regulus-apps.path"

// Service is the hub's half: it says what is installed, validates, and asks
// the root helper to change things. It never talks to the container runtime
// itself and holds no secret.
type Service struct {
	// DataDir is the hub's data directory: the request is in it (Dir).
	DataDir string
	// AppsDir is the apps directory the helper writes; the hub only reads it.
	// Empty means DefaultAppsDir.
	AppsDir string
	// Runner is used for the unprivileged probe of the docker program; nil
	// uses ExecRunner.
	Runner Runner
	// OSRelease is the path of os-release; empty means /etc/os-release.
	OSRelease string
	// Unit is the name of the helper's path unit: regulus-apps.path on the
	// hub's server (the default), regulus-agent-apps.path on a node.
	Unit string
	// UnitDirs are where the helper's unit is looked for; empty means the
	// directories systemd reads.
	UnitDirs []string
	// Wait is how long to wait for the helper (default 10 minutes: an image
	// can be large) and Poll how often to look (default 200 ms).
	Wait, Poll time.Duration
	// Read and Send, when both are set, make this service the hub's view of a
	// remote node: Read returns the overview the node reported, Send carries one
	// request to the node's agent and returns the helper's answer. Everything
	// else (validation, the checks before a request, the audit) is the same as
	// for the machine of the hub; nothing of the local helper is used.
	Read func(ctx context.Context) Overview
	Send func(ctx context.Context, by string, req Request) (Result, error)
	// Audit records an event; may be nil.
	Audit func(ctx context.Context, actor, event, target, detail string)
	// StageApp writes a store app's signed index, Sigstore bundle and package
	// tarball under DataDir so the local root helper can re-verify them (#807).
	StageApp func(dataDir, id, version string, indexJSON, bundle, pkgTGZ []byte) error
	// Ops keeps the state of a runtime operation per node, so that every page
	// sees an install that is running or has just ended (#796); Node is the key
	// of this service's node. Both may be unset (nothing is kept).
	Ops  *Ops
	Node string
	// HelperSocket is the Unix socket of the unified root helper (#1009);
	// empty uses roothelper.DefaultSocketPath when available.
	HelperSocket string
	// HelperRole is "hub" or "agent" when calling the unified root helper.
	HelperRole string
	// CheckWorkloads, when set, enforces SEC-2 (local workloads opt-in) and
	// NODE-1 (pure_hub refusal) on the hub/service side before calling the
	// helper.
	CheckWorkloads func(op string) error

	mu sync.Mutex
}

func (s *Service) appsDir() string {
	if s.AppsDir != "" {
		return s.AppsDir
	}
	return DefaultAppsDir
}

func (s *Service) runner() Runner {
	if s.Runner != nil {
		return s.Runner
	}
	return ExecRunner{}
}

func (s *Service) osr() OSRelease {
	p := s.OSRelease
	if p == "" {
		p = "/etc/os-release"
	}
	return ReadOSRelease(p)
}

// Overview is what GET /api/apps answers.
type Overview struct {
	// Helper is "ready" or "helper_missing" (regulus-apps.path is not on this
	// machine: `sudo regulus host-sync`).
	Helper  string      `json:"helper"`
	Runtime Runtime     `json:"runtime"`
	Apps    []AppStatus `json:"apps"`
	// Address is the reachable host or IP of a remote server for building an
	// app's published web UI URL (#893); omitted on the hub itself.
	Address string `json:"address,omitempty"`
	// CheckedAt is when the helper last looked; zero when it never did.
	CheckedAt time.Time `json:"checked_at,omitempty"`
	// RuntimeOp is the install of the runtime that is running on this machine,
	// or that ended in the last few minutes (#796); absent otherwise.
	RuntimeOp *OpState `json:"runtime_op,omitempty"`
}

// Overview says what this machine has and what is installed. It runs one
// unprivileged probe and reads the status the helper wrote last; it asks the
// helper for nothing.
func (s *Service) Overview(ctx context.Context) Overview {
	ov := s.overview(ctx)
	ov.RuntimeOp = s.Ops.Get(s.Node)
	return ov
}

func (s *Service) overview(ctx context.Context) Overview {
	if s.Read != nil && s.Send != nil {
		return s.Read(ctx)
	}
	rt := ProbeClient(ctx, s.runner(), s.osr())
	out := Overview{Helper: s.helperState(), Runtime: rt, Apps: []AppStatus{}}
	if st, ok := ReadStatus(s.appsDir()); ok {
		// The daemon's state is the helper's, and holds only while the program
		// is still what the helper saw.
		if st.Runtime.Installed == rt.Installed && st.Runtime.Compose == rt.Compose {
			out.Runtime.Checked, out.Runtime.CheckedAt, out.Runtime.Running = true, st.At, st.Runtime.Running
			if st.Runtime.Version != "" {
				out.Runtime.Version = st.Runtime.Version
			}
		}
		out.Apps, out.CheckedAt = append(out.Apps, st.Apps...), st.At
	}
	out.Runtime.Finish()
	return out
}

func (s *Service) unit() string {
	if s.Unit != "" {
		return s.Unit
	}
	return helperUnit
}

func (s *Service) helperSocket() string {
	if s.HelperSocket != "" {
		return s.HelperSocket
	}
	return roothelper.DefaultSocketPath
}

func (s *Service) helperState() string {
	if roothelper.Available(s.helperSocket()) {
		return "ready"
	}
	dirs := s.UnitDirs
	if len(dirs) == 0 {
		dirs = []string{"/etc/systemd/system", "/usr/lib/systemd/system", "/lib/systemd/system"}
	}
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join(d, s.unit())); err == nil {
			return "ready"
		}
	}
	return "helper_missing"
}

// Outcome is what a successful request did.
type Outcome struct {
	Op  string `json:"op"`
	App string `json:"app,omitempty"`
}

// CheckCustom validates the administrator's own Compose file and says what it
// asks for. name may be empty when the file has a name or x-regulus.id.
func (s *Service) CheckCustom(name, text string) Check {
	return Parse([]byte(text), Custom, name)
}

// CheckAutomated validates a Compose file rendered from an automated app
// (#1202): like CheckCustom, except every image must be pinned by digest.
func (s *Service) CheckAutomated(name, text string) Check {
	return Parse([]byte(text), Automated, name)
}

// RefreshStatus asks the helper to look at the daemon and the apps again.
func (s *Service) RefreshStatus(ctx context.Context, by string) (Outcome, error) {
	if err := s.gate(ctx); err != nil {
		return Outcome{}, err
	}
	return s.change(ctx, by, Request{Op: OpRefresh}, "", false)
}

// remote reports whether this service is the hub's view of another node.
func (s *Service) remote() bool { return s.Read != nil && s.Send != nil }

// gate refuses, for a remote node, what cannot be asked of it now.
func (s *Service) gate(ctx context.Context) error {
	if !s.remote() {
		return nil
	}
	switch s.Read(ctx).Helper {
	case ErrNodeOffline:
		return errf(ErrNodeOffline, "this server is not connected")
	case ErrNodeTooOld:
		return errf(ErrNodeTooOld, "the agent of this server is too old for apps: update it")
	}
	return nil
}

// InstallRuntime installs Docker and its Compose plugin (#737).
func (s *Service) InstallRuntime(ctx context.Context, by string) (Outcome, error) {
	if err := s.gate(ctx); err != nil {
		return Outcome{}, err
	}
	plan := PlanInstall(s.osr())
	if s.remote() {
		plan = s.Read(ctx).Runtime.Install
	}
	if !plan.Supported {
		return Outcome{}, &Error{Code: ErrHelperFailed, Msg: plan.Reason, Helper: CodeNotSupported}
	}
	// One install at a time on a node, whoever asks (a second click, another
	// browser, another administrator): the second one is told it is running.
	if !s.Ops.Begin(s.Node, OpRuntimeInstall) {
		return Outcome{}, errf(ErrBusy, "Docker is already being installed on this machine")
	}
	out, err := s.change(ctx, by, Request{Op: OpRuntimeInstall}, EventRuntimeInstalled, true)
	s.Ops.End(s.Node, err)
	return out, err
}

// InstallCustom installs the administrator's own Compose file as an app (#738).
func (s *Service) InstallCustom(ctx context.Context, by, name, text string) (Outcome, error) {
	return s.install(ctx, by, name, text, true)
}

// InstallCatalog installs the manifest of an app of the store (#774). The hub
// has already checked the package against the signed index; the manifest is
// still parsed as an official one (every image pinned by digest, no host path),
// which is stricter than the administrator's own file, and the helper parses
// it again.
// InstallCatalog installs a catalog app and relies on the caller-provided
// manifest text; use InstallCatalogPackage for signed store bundles (#807).
func (s *Service) InstallCatalog(ctx context.Context, by, id, text string) (Outcome, error) {
	return s.install(ctx, by, id, text, false)
}

// CatalogPackage carries a store app's signed metadata and verified archive so
// the root helper (locally or on a node) verifies them again (#807, #805).
type CatalogPackage struct {
	ID          string
	Instance    string
	Version     string
	Source      string
	Manifest    string
	IndexJSON   []byte
	IndexBundle []byte
	PackageTGZ  []byte
	Reinstall   bool
}

// InstallCatalogPackage installs a store app and attaches its signed index,
// Sigstore bundle and archive for root-helper verification (#807). When
// pkg.Instance is set, the installed instance uses that name instead of pkg.ID
// (#1362).
func (s *Service) InstallCatalogPackage(ctx context.Context, by string, pkg CatalogPackage) (Outcome, error) {
	if err := s.gate(ctx); err != nil {
		return Outcome{}, err
	}
	if !ValidID(pkg.ID) {
		return Outcome{}, errf(ErrBadName, "%q cannot be an app name: use 2 to 39 lowercase letters, digits, - or _", pkg.ID)
	}
	instanceID := pkg.Instance
	if instanceID == "" {
		instanceID = pkg.ID
	} else if !ValidID(instanceID) {
		return Outcome{}, errf(ErrBadName, "%q cannot be an app name: use 2 to 39 lowercase letters, digits, - or _", instanceID)
	}
	c := Parse([]byte(pkg.Manifest), Official, pkg.ID)
	if !c.OK() {
		return Outcome{}, &Error{Code: ErrManifestRefused, Msg: c.Error().Error(), Check: &c}
	}
	if c.ID != pkg.ID {
		return Outcome{}, errf(ErrBadName, "the name %q is not the id %q of the file", pkg.ID, c.ID)
	}
	ver := pkg.Version
	if ver == "" {
		ver = c.Manifest.Regulus.Version
	} else if c.Manifest.Regulus.Version != ver {
		return Outcome{}, errf(ErrManifestRefused, "the manifest version %q does not match %q", c.Manifest.Regulus.Version, ver)
	}
	ov := s.Overview(ctx)
	if !ov.Runtime.Installed || !ov.Runtime.Compose {
		return Outcome{}, &Error{Code: ErrRuntimeMissing, Msg: "the container runtime is not installed: install Docker first", Missing: ov.Runtime.Missing}
	}
	for _, a := range ov.Apps {
		if a.ID == instanceID {
			return Outcome{}, errf(ErrAlreadyInstalled, "an app called %s is installed already", instanceID)
		}
	}
	out, err := s.change(ctx, by, Request{
		Op:          OpInstall,
		App:         pkg.ID,
		Instance:    instanceID,
		Manifest:    pkg.Manifest,
		Source:      pkg.Source,
		Version:     ver,
		IndexJSON:   pkg.IndexJSON,
		IndexBundle: pkg.IndexBundle,
		PackageTGZ:  pkg.PackageTGZ,
	}, EventInstalled, true)
	if err == nil && out.App == pkg.ID && instanceID != pkg.ID {
		out.App = instanceID
	}
	return out, err
}

// UpdateCatalog updates an installed store app to a new catalog version
// (#805, #807). Custom apps are refused.
func (s *Service) UpdateCatalog(ctx context.Context, by string, pkg CatalogPackage) (Outcome, error) {
	if err := s.gate(ctx); err != nil {
		return Outcome{}, err
	}
	if !ValidID(pkg.ID) {
		return Outcome{}, errf(ErrNotFound, "%q is not an app", pkg.ID)
	}
	instanceID := pkg.Instance
	if instanceID == "" {
		instanceID = pkg.ID
	} else if !ValidID(instanceID) {
		return Outcome{}, errf(ErrNotFound, "%q is not an app", instanceID)
	}
	c := Parse([]byte(pkg.Manifest), Official, pkg.ID)
	if !c.OK() {
		return Outcome{}, &Error{Code: ErrManifestRefused, Msg: c.Error().Error(), Check: &c}
	}
	if c.ID != pkg.ID {
		return Outcome{}, errf(ErrBadName, "the name %q is not the id %q of the file", pkg.ID, c.ID)
	}
	ver := pkg.Version
	if ver == "" {
		ver = c.Manifest.Regulus.Version
	} else if c.Manifest.Regulus.Version != ver {
		return Outcome{}, errf(ErrManifestRefused, "the manifest version %q does not match %q", c.Manifest.Regulus.Version, ver)
	}
	ov := s.Overview(ctx)
	var cur *AppStatus
	for i := range ov.Apps {
		if ov.Apps[i].ID == instanceID {
			cur = &ov.Apps[i]
			break
		}
	}
	if cur == nil {
		return Outcome{}, errf(ErrNotFound, "%s is not installed", instanceID)
	}
	if cur.Custom {
		return Outcome{}, &Error{Code: ErrHelperFailed, Msg: "custom apps cannot be updated from the store", Helper: CodeCustomApp, Args: map[string]string{"app": instanceID}}
	}
	if cur.CatalogID != "" && cur.CatalogID != pkg.ID {
		return Outcome{}, errf(ErrBadName, "instance %q belongs to catalog %q, not %q", instanceID, cur.CatalogID, pkg.ID)
	}
	if !ov.Runtime.Installed || !ov.Runtime.Compose {
		return Outcome{}, &Error{Code: ErrRuntimeMissing, Msg: "the container runtime is not installed: install Docker first", Missing: ov.Runtime.Missing}
	}
	if !pkg.Reinstall && cur.Version != "" && ver != "" && cur.Version == ver {
		return Outcome{}, errf(ErrUpToDate, "%s is already on version %s", instanceID, ver)
	}
	return s.change(ctx, by, Request{
		Op:          OpUpdate,
		App:         pkg.ID,
		Instance:    instanceID,
		Manifest:    pkg.Manifest,
		Source:      pkg.Source,
		Version:     ver,
		IndexJSON:   pkg.IndexJSON,
		IndexBundle: pkg.IndexBundle,
		PackageTGZ:  pkg.PackageTGZ,
	}, EventUpdated, true)
}

func (s *Service) install(ctx context.Context, by, name, text string, custom bool) (Outcome, error) {
	if err := s.gate(ctx); err != nil {
		return Outcome{}, err
	}
	if !ValidID(name) {
		return Outcome{}, errf(ErrBadName, "%q cannot be an app name: use 2 to 39 lowercase letters, digits, - or _", name)
	}
	mode := Official
	if custom {
		mode = Custom
	}
	c := Parse([]byte(text), mode, name)
	if !c.OK() {
		return Outcome{}, &Error{Code: ErrManifestRefused, Msg: c.Error().Error(), Check: &c}
	}
	if c.ID != name {
		// A file whose x-regulus.id disagrees with the name chosen is refused
		// by the validator; this is the file that has no id of its own.
		return Outcome{}, errf(ErrBadName, "the name %q is not the id %q of the file", name, c.ID)
	}
	if ov := s.Overview(ctx); !ov.Runtime.Installed || !ov.Runtime.Compose {
		return Outcome{}, &Error{Code: ErrRuntimeMissing, Msg: "the container runtime is not installed: install Docker first", Missing: ov.Runtime.Missing}
	}
	for _, a := range s.Overview(ctx).Apps {
		if a.ID == name {
			return Outcome{}, errf(ErrAlreadyInstalled, "an app called %s is installed already", name)
		}
	}
	return s.change(ctx, by, Request{Op: OpInstall, App: name, Manifest: text, Custom: custom}, EventInstalled, true)
}

// Start, Stop, Restart and Remove act on an installed app.
func (s *Service) Start(ctx context.Context, by, id string) (Outcome, error) {
	return s.control(ctx, by, OpStart, EventStarted, id, false)
}

// Stop stops an installed app.
func (s *Service) Stop(ctx context.Context, by, id string) (Outcome, error) {
	return s.control(ctx, by, OpStop, EventStopped, id, false)
}

// Restart restarts an installed app.
func (s *Service) Restart(ctx context.Context, by, id string) (Outcome, error) {
	return s.control(ctx, by, OpRestart, EventRestarted, id, false)
}

// Rollback rolls back an installed app to its previous version (app.yaml.prev) (#1342).
func (s *Service) Rollback(ctx context.Context, by, id string) (Outcome, error) {
	return s.control(ctx, by, OpRollback, EventRolledBack, id, false)
}

// Remove removes an installed app, keeping its data unless deleteData.
func (s *Service) Remove(ctx context.Context, by, id string, deleteData bool) (Outcome, error) {
	return s.control(ctx, by, OpRemove, EventRemoved, id, deleteData)
}

func (s *Service) control(ctx context.Context, by, op, event, id string, deleteData bool) (Outcome, error) {
	if err := s.gate(ctx); err != nil {
		return Outcome{}, err
	}
	if !ValidID(id) {
		return Outcome{}, errf(ErrNotFound, "%q is not an app", id)
	}
	found := false
	for _, a := range s.Overview(ctx).Apps {
		if a.ID == id {
			found = true
		}
	}
	if !found {
		return Outcome{}, errf(ErrNotFound, "%s is not installed", id)
	}
	return s.change(ctx, by, Request{Op: op, App: id, DeleteData: deleteData}, event, true)
}

// change asks the helper, waits for its answer and audits it.
func (s *Service) change(ctx context.Context, by string, req Request, event string, audit bool) (Outcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	target := req.App
	if target == "" {
		target = "runtime"
	}
	res, err := s.ask(ctx, by, req)
	if err != nil {
		if audit {
			if IsCode(err, ErrUpdateRolledBack) {
				detail := err.Error()
				var ae *Error
				if errors.As(err, &ae) && ae.Args["from"] != "" && ae.Args["to"] != "" {
					detail = ae.Args["from"] + " -> " + ae.Args["to"]
					if ae.Args["reason"] != "" {
						detail += " (" + ae.Args["reason"] + ")"
					}
				}
				s.audit(ctx, by, EventUpdateRolledBack, target, detail)
			} else {
				s.audit(ctx, by, EventChangeFailed, target, req.Op+": "+err.Error())
			}
		}
		return Outcome{}, err
	}
	if audit && event != "" {
		detail := ""
		if req.Custom {
			detail = "custom"
		}
		if req.Op == OpRemove && req.DeleteData {
			detail = "data deleted"
		}
		if req.Op == OpUpdate && req.Version != "" {
			detail = req.Version
		}
		s.audit(ctx, by, event, target, detail)
	}
	return Outcome{Op: req.Op, App: res.App}, nil
}

func (s *Service) audit(ctx context.Context, actor, event, target, detail string) {
	if s.Audit != nil {
		s.Audit(ctx, actor, event, target, detail)
	}
}

// Execute leaves one request for the root helper and waits for its answer,
// without auditing: the agent of a node runs the operations the hub sends it
// with it, and the hub audits. It does not check the app (the helper does).
func (s *Service) Execute(ctx context.Context, by string, req Request) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ask(ctx, by, req)
}

func (s *Service) ask(ctx context.Context, by string, req Request) (Result, error) {
	if s.CheckWorkloads != nil && req.Op != OpRefresh && req.Op != OpStop && req.Op != OpRemove {
		if err := s.CheckWorkloads(req.Op); err != nil {
			return Result{}, err
		}
	}
	if s.Read != nil && s.Send != nil {
		return s.Send(ctx, by, req)
	}
	if s.helperState() != "ready" {
		return Result{}, errf(ErrHelperMissing, "the helper of the apps is not on this machine: run `sudo regulus host-sync`")
	}
	dir := Dir(s.DataDir)
	if RequestPending(dir) {
		return Result{}, errf(ErrBusy, "another change of apps is waiting for the helper")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return Result{}, errf(ErrHelperFailed, "cannot create the request directory: %v", err)
	}
	if !req.Custom && req.Source != "" && len(req.PackageTGZ) > 0 {
		if s.StageApp == nil {
			return Result{}, errf(ErrHelperFailed, "no store package staging function is configured")
		}
		if err := s.StageApp(s.DataDir, req.App, req.Version, req.IndexJSON, req.IndexBundle, req.PackageTGZ); err != nil {
			return Result{}, errf(ErrHelperFailed, "cannot stage store app: %v", err)
		}
		req.Manifest = ""
	}
	if sock := s.helperSocket(); roothelper.Available(sock) {
		wait := s.Wait
		if wait == 0 {
			wait = 10 * time.Minute
		}
		c := roothelper.NewClient(sock)
		c.Timeout = wait
		resp, err := c.Call(ctx, req.Op, req.App, AppHelperArgs{
			Role:        s.HelperRole,
			Custom:      req.Custom,
			Source:      req.Source,
			Version:     req.Version,
			Manifest:    req.Manifest,
			DeleteData:  req.DeleteData,
			RequestedBy: by,
		})
		if err != nil {
			return Result{}, errf(ErrHelperFailed, "root helper call failed: %v", err)
		}
		var res Result
		if len(resp.Data) > 0 {
			_ = json.Unmarshal(resp.Data, &res)
		}
		if resp.OK {
			return res, nil
		}
		e := &Error{Code: ErrHelperFailed, Msg: resp.Message, Helper: res.Code, Args: res.Args, Output: res.Output}
		if res.Code == CodeRuntimeNotReady {
			e.Code, e.Missing = ErrRuntimeMissing, []string{res.Args["missing"]}
		}
		if res.Code == CodeUpdateRolledBack {
			e.Code = ErrUpdateRolledBack
		}
		if res.Code == CodeWorkloadsOptInRequired {
			e.Code = ErrWorkloadsOptInRequired
		}
		if res.Code == CodePureHubRefused {
			e.Code = ErrPureHubRefused
		}
		return res, e
	}
	req.ID, req.RequestedBy, req.RequestedAt = NewID(), by, time.Now().UTC()
	if err := WriteRequest(dir, req); err != nil {
		return Result{}, errf(ErrHelperFailed, "cannot leave the request: %v", err)
	}
	wait, poll := s.Wait, s.Poll
	if wait == 0 {
		wait = 10 * time.Minute
	}
	if poll == 0 {
		poll = 200 * time.Millisecond
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	tick := time.NewTicker(poll)
	defer tick.Stop()
	for {
		res, ok := ReadResult(dir)
		if ok && res.ID == req.ID && res.Outcome == OutcomeRunning {
			s.Ops.Step(s.Node, StepWorking) // the helper took the request
		}
		if ok && res.ID == req.ID && res.Outcome != OutcomeRunning {
			if res.Outcome == OutcomeDone {
				return res, nil
			}
			e := &Error{Code: ErrHelperFailed, Msg: res.Message, Helper: res.Code, Args: res.Args, Output: res.Output}
			if res.Code == CodeRuntimeNotReady {
				e.Code, e.Missing = ErrRuntimeMissing, []string{res.Args["missing"]}
			}
			if res.Code == CodeUpdateRolledBack {
				e.Code = ErrUpdateRolledBack
			}
			return res, e
		}
		select {
		case <-ctx.Done():
			RemoveRequest(dir)
			return Result{}, ctx.Err()
		case <-deadline.C:
			RemoveRequest(dir)
			return Result{}, errf(ErrHelperTimeout, "the helper did not answer in %s: is regulus-apps.path enabled? (the request was withdrawn)", wait)
		case <-tick.C:
		}
	}
}

// IsCode reports whether err is an Error with this code.
func IsCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}
