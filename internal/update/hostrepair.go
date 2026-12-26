package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

// Repairing what an update left behind (units, directories, settings that this
// version needs and the machine lacks, internal/hostsync) takes root too, and
// goes through the same helper as an update: a new unit for it would be missing
// on exactly the installations that need repairing. The hub leaves a request
// of another kind in request.json (Action, Items); the helper moves it to its
// root-owned state directory, and the step that systemd runs unsandboxed after
// the helper (`update-apply --recover`, ExecStopPost=+) does the repair and
// writes host-repair.json for the hub. The request carries ids of items and
// nothing else: the helper recomputes what is missing and refuses any id that
// is not on that list (hostsync.Repair).

// ActionHostRepair is the Action of a repair request. A request without an
// Action asks for an update, as before; an older helper ignores both new
// fields (docs/versioning.md: add-only).
const ActionHostRepair = "host-repair"

const (
	hostRepairName      = "host-repair.json"
	hostRepairQueueName = "host-repair-request.json"
	maxRepairItems      = 64

	keyRepairReported = "update.host_repair_reported"
)

// Audit events of a repair.
const (
	EventHostRepairRequested = "update_host_repair_requested"
	EventHostRepaired        = "update_host_repaired"
	EventHostRepairFailed    = "update_host_repair_failed"
)

// Repair states.
const (
	RepairQueued = "queued" // the helper took the request
	RepairDone   = "done"
	RepairFailed = "failed"
)

// ErrRepairQueued is returned by Installer.Apply for a repair request: it was
// accepted and is done by RunRepair, not by Apply.
var ErrRepairQueued = errors.New("a repair of the host was queued")

// HostRepairResult is what the helper reports about a repair.
type HostRepairResult struct {
	State string `json:"state"`
	// Items are the ids that were asked for.
	Items []string `json:"items"`
	// Changes is one line for each thing that was changed, in English.
	Changes     []string  `json:"changes,omitempty"`
	Error       string    `json:"error,omitempty"`
	RequestedBy string    `json:"requested_by,omitempty"`
	At          time.Time `json:"at"`
}

// ReadHostRepair returns the last repair the helper reported, if any.
func ReadHostRepair(dir string) (HostRepairResult, bool) {
	var r HostRepairResult
	ok := readJSON(filepath.Join(dir, hostRepairName), &r)
	return r, ok
}

func validItems(items []string) bool {
	if len(items) == 0 || len(items) > maxRepairItems {
		return false
	}
	for _, id := range items {
		if id == "" || len(id) > 256 {
			return false
		}
	}
	return true
}

// acceptRepair is the helper's side of a repair request, inside its sandbox:
// it keeps the request in the state directory and says it is queued.
func (in *Installer) acceptRepair(dir string, req ApplyRequest) error {
	res := HostRepairResult{State: RepairQueued, Items: req.Items, RequestedBy: req.RequestedBy, At: in.Now().UTC()}
	if !validItems(req.Items) {
		res.State, res.Items = RepairFailed, nil
		res.Error = "the repair request names no items, or too many"
		_ = writeJSON(filepath.Join(dir, hostRepairName), res, 0o644)
		return errors.New(res.Error)
	}
	if err := writeJSON(filepath.Join(in.StateDir, hostRepairQueueName), req, 0o600); err != nil {
		res.State, res.Error = RepairFailed, err.Error()
		_ = writeJSON(filepath.Join(dir, hostRepairName), res, 0o644)
		return err
	}
	_ = writeJSON(filepath.Join(dir, hostRepairName), res, 0o644)
	return ErrRepairQueued
}

// RepairPending reports whether a repair was accepted and not done yet.
func (in *Installer) RepairPending() bool {
	_, err := os.Lstat(filepath.Join(in.StateDir, hostRepairQueueName))
	return err == nil
}

// RunRepair does a queued repair with repair (hostsync.Repair) and writes the
// result for the hub. It runs as root, outside the helper's sandbox. The queue
// file is removed first, so a failure cannot make it run again and again.
func (in *Installer) RunRepair(ctx context.Context, repair func(ctx context.Context, ids []string) ([]string, error)) (HostRepairResult, bool) {
	in.defaults()
	path := filepath.Join(in.StateDir, hostRepairQueueName)
	var req ApplyRequest
	ok := readJSON(path, &req)
	if _, err := os.Lstat(path); err != nil {
		return HostRepairResult{}, false
	}
	_ = os.Remove(path)
	res := HostRepairResult{Items: req.Items, RequestedBy: req.RequestedBy}
	switch {
	case !ok || !validItems(req.Items):
		res.State, res.Items, res.Error = RepairFailed, nil, "the queued repair could not be read"
	default:
		changes, err := repair(ctx, req.Items)
		res.Changes = changes
		if err != nil {
			res.State, res.Error = RepairFailed, err.Error()
		} else {
			res.State = RepairDone
		}
	}
	res.At = in.Now().UTC()
	if err := writeJSON(filepath.Join(ApplyDir(in.DataDir), hostRepairName), res, 0o644); err != nil {
		in.Log.Error("writing the result of the repair", "err", err)
	}
	in.Log.Info("host repair finished", "state", res.State, "err", res.Error)
	return res, true
}

// ErrNoRepairItems is returned when a repair names no item, or too many.
var ErrNoRepairItems = errors.New("choose at least one item to repair")

// ErrRepairBusy is returned when a repair or an update is already waiting.
var ErrRepairBusy = errors.New("an update or a repair is already waiting for the helper")

// RequestHostRepair asks the helper to repair the items with these ids (the ids
// of hostsync.Check). It returns at once; the result comes back in
// Status.HostRepair and in the audit log.
func (m *Manager) RequestHostRepair(ctx context.Context, by string, ids []string) (Status, error) {
	if m.opts.ApplyDir == "" {
		return Status{}, ErrApplyDisabled
	}
	if !validItems(ids) {
		return Status{}, ErrNoRepairItems
	}
	st, err := m.Status(ctx)
	if err != nil {
		return Status{}, err
	}
	if st.Applying || st.HostRepairing {
		return Status{}, ErrRepairBusy
	}
	if err := os.MkdirAll(m.opts.ApplyDir, 0o700); err != nil {
		return Status{}, err
	}
	req := ApplyRequest{Action: ActionHostRepair, Items: ids, RequestedBy: by, RequestedAt: m.opts.Now().UTC()}
	handled := false
	if sock := m.helperSocket(); roothelper.Available(sock) {
		resp, err := roothelper.NewClient(sock).Call(ctx, OpUpdateHostRepair, "", HostRepairHelperArgs{
			Role:        "hub",
			Items:       ids,
			RequestedBy: by,
		})
		if err != nil {
			return Status{}, err
		}
		if handled, err = HostRepairTaken(resp); err != nil {
			return Status{}, err
		}
	}
	if !handled {
		if err := WriteRequest(m.opts.ApplyDir, req); err != nil {
			return Status{}, err
		}
	}
	m.audit(ctx, by, EventHostRepairRequested, "host", fmt.Sprintf("%d items", len(ids)))
	m.opts.Log.Info("host repair requested", "items", ids, "by", by)
	return m.Status(ctx)
}

// HostRepairTaken reads the unified root helper's answer to
// update.host-repair. It reports false, with no error, when the caller has to
// leave the request for the update helper instead: the node has not turned
// privileged_actions on, or the running helper predates the operation. The
// Repair button of an existing installation then keeps working (#1011).
func HostRepairTaken(resp roothelper.Response) (bool, error) {
	switch {
	case resp.OK:
		return true, nil
	case resp.Code == roothelper.CodeRefused, resp.Code == roothelper.CodeUnknownOperation:
		return false, nil
	}
	return false, fmt.Errorf("%s: %s", resp.Code, resp.Message)
}

// syncRepair records the helper's repair result in the audit log once.
func (m *Manager) syncRepair(ctx context.Context) {
	if m.opts.ApplyDir == "" {
		return
	}
	res, ok := ReadHostRepair(m.opts.ApplyDir)
	if !ok || res.State == RepairQueued {
		return
	}
	at := res.At.UTC().Format(time.RFC3339Nano)
	if v, ok, err := m.get(ctx, keyRepairReported); err != nil || (ok && v == at) {
		return
	}
	if err := m.put(ctx, keyRepairReported, at); err != nil {
		return
	}
	actor := res.RequestedBy
	if actor == "" {
		actor = SystemActor
	}
	if res.State == RepairDone {
		m.audit(ctx, actor, EventHostRepaired, "host", fmt.Sprintf("%d changes", len(res.Changes)))
	} else {
		m.audit(ctx, actor, EventHostRepairFailed, "host", res.Error)
	}
}
