package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/smart"
)

// SmartOptions configure the reading of the disks' S.M.A.R.T. health (#149,
// docs/disk-health.md). The zero value reads nothing and sends no report, which
// the hub shows as "not reported", as for an agent older than this.
type SmartOptions struct {
	// Unit is the name of the helper's path unit (regulus-agent-smart.path, or
	// regulus-smart.path for the hub's own server). Empty turns the feature
	// off.
	Unit string
	// Dir is the directory the agent shares with the root helper (smart.Dir of
	// its data directory). Empty means there is no helper.
	Dir string
	// UnitDirs are where unit files live; nil is the three places of systemd.
	UnitDirs []string
	// Role says whose configuration and data the unified root helper reads:
	// "hub" for the built-in agent; empty means "agent".
	Role string
	// HelperSocket is the socket of the unified root helper; empty is the
	// default one. Tests change it.
	HelperSocket string
	// Interval is how often the disks are read (default 15 minutes). The hub
	// decides how often it keeps a sample (disk_health_interval).
	Interval time.Duration
	// PickupTimeout is how long a request may wait for the helper to take it
	// (default 20 s): a helper that does not take it is not turned on.
	// ResultTimeout bounds the read itself (default 10 minutes), and Poll is
	// how often the agent looks (default 500 ms).
	PickupTimeout, ResultTimeout, Poll time.Duration
	// SysBlock and UdevData are where the identity of the disks is read
	// (default /sys/block and /run/udev/data); tests change them.
	SysBlock, UdevData string
}

// The states of SmartReport.state.
const (
	smartOK              = "ok"
	smartNoHelper        = "no_helper"
	smartNotGranted      = "not_granted"
	smartSmartctlMissing = "smartctl_missing"
	smartHelperFailed    = "helper_failed"
)

func (o SmartOptions) on() bool { return o.Unit != "" }

// smartSnapshot returns the last report read, or nil.
func (a *agent) smartSnapshot() *agentv1.SmartReport {
	a.smartMu.Lock()
	defer a.smartMu.Unlock()
	return a.smartCur
}

// watchSmart reads the disks now and then at every interval, until ctx ends,
// and tells the session loop when there is a new report to send.
func (a *agent) watchSmart(ctx context.Context) {
	o := a.opts.Smart
	every := durOr(o.Interval, 15*time.Minute)
	for {
		rep := a.readSmart(ctx)
		if ctx.Err() != nil {
			return
		}
		a.smartMu.Lock()
		a.smartCur = rep
		a.smartMu.Unlock()
		select {
		case a.smartChanged <- struct{}{}:
		default:
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

func (a *agent) smartUnitInstalled() bool {
	o := a.opts.Smart
	dirs := o.UnitDirs
	if dirs == nil {
		dirs = defaultUnitDirs
	}
	for _, d := range dirs {
		if st, err := os.Stat(filepath.Join(d, o.Unit)); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

// readSmart asks the helper to read the disks and makes the report. It never
// makes a value up: a disk the helper did not read is not in the report.
func (a *agent) readSmart(ctx context.Context) *agentv1.SmartReport {
	o := a.opts.Smart
	rep := &agentv1.SmartReport{SmartVersion: smart.Version}
	fail := func(state, msg string) *agentv1.SmartReport {
		rep.State, rep.Message = state, msg
		return rep
	}
	role, nodeConfig := "agent", "/etc/regulus/agent.yaml"
	if o.Role == "hub" {
		role, nodeConfig = "hub", "/etc/regulus/config.yaml"
	}
	optIn := "set `smart: true` in " + nodeConfig
	id := smart.NewID()
	var res smart.Result
	// Made by the agent before anything else: a directory the root helper made
	// would be root's, and the path unit's request could not be written in it.
	if o.Dir != "" {
		if err := os.MkdirAll(o.Dir, 0o700); err != nil {
			return fail(smartHelperFailed, "the directory shared with the helper cannot be made")
		}
	}
	// The unified helper is used where the node's opt-in allows it. When it
	// refuses, or is an older one still running that does not know the
	// operation, the request goes to the path unit as before (UPD-1, UPD-6).
	done, refused := false, false
	if roothelper.Available(o.HelperSocket) {
		client := roothelper.NewClient(o.HelperSocket)
		client.Timeout = durOr(o.ResultTimeout, 10*time.Minute)
		client.MaxResponseBytes = smart.MaxResponseBytes
		resp, err := client.Call(ctx, smart.OpDiskSmartRead, id, smart.HelperArgs{Role: role})
		switch {
		case err != nil:
			return fail(smartHelperFailed, clipText(err.Error(), 200))
		case resp.OK:
			if err := json.Unmarshal(resp.Data, &res); err != nil {
				return fail(smartHelperFailed, "the helper returned an unreadable result")
			}
			done = true
		case resp.Code != roothelper.CodeRefused && resp.Code != roothelper.CodeUnknownOperation:
			return fail(smartHelperFailed, clipText(resp.Message, 200))
		default:
			refused = true
		}
	}
	if !done {
		if o.Dir == "" || !a.smartUnitInstalled() {
			if refused {
				return fail(smartNotGranted, "reading disk health is not turned on on this server: "+optIn)
			}
			return fail(smartNoHelper, "the helper that reads disk health is not installed on this server: run `sudo regulus host-sync`, or install the package again")
		}
		// A request left from an earlier read the helper did not take: the helper
		// was off then. Take it back and ask again.
		smart.RemoveRequest(o.Dir)
		if err := smart.WriteRequest(o.Dir, smart.Request{ID: id, Op: smart.OpRead, RequestedAt: time.Now().UTC()}); err != nil {
			return fail(smartHelperFailed, "the request for the helper cannot be written")
		}
		poll := durOr(o.Poll, 500*time.Millisecond)
		if !waitFor(ctx, durOr(o.PickupTimeout, 20*time.Second), poll, func() bool { return !smart.RequestPending(o.Dir) }) {
			smart.RemoveRequest(o.Dir)
			return fail(smartNotGranted, "reading disk health is not turned on on this server: an administrator turns it on with `sudo systemctl enable --now "+o.Unit+"`, or "+optIn)
		}
		if !waitFor(ctx, durOr(o.ResultTimeout, 10*time.Minute), poll, func() bool {
			r, ok := smart.ReadResult(o.Dir)
			if ok && r.ID == id {
				res = r
				return true
			}
			return false
		}) {
			return fail(smartHelperFailed, "the helper took the request but wrote no result in time")
		}
	}
	if res.Outcome != smart.OutcomeDone {
		rep.State, rep.Message = smartHelperFailed, clipText(res.Message, 200)
		if res.Code == smart.CodeNoSmartctl {
			rep.State = smartSmartctlMissing
		}
		return rep
	}
	rep.State = smartOK
	rep.ReadAt = timestamppb.New(res.At)
	rep.Disks = smartDisks(res.Devices, readPhysicalDisks(orDefault(o.SysBlock, sysBlockDir), orDefault(o.UdevData, udevDataDir)))
	return rep
}

// smartDisks pairs what the helper read with what the agent read of each disk
// in /sys, by device name, and parses the output.
func smartDisks(devices []smart.DeviceOutput, physical []*agentv1.PhysicalDisk) []*agentv1.SmartDisk {
	byName := map[string]*agentv1.PhysicalDisk{}
	for _, p := range physical {
		byName[p.GetDevice()] = p
	}
	var out []*agentv1.SmartDisk
	for i, dev := range devices {
		if i >= smart.MaxDevices || !smart.ValidDevice(dev.Name) {
			continue
		}
		phys, ok := byName[dev.Name]
		if !ok {
			phys = &agentv1.PhysicalDisk{Device: dev.Name}
		}
		d := &agentv1.SmartDisk{Disk: phys}
		switch {
		case dev.Error != "":
			d.Status, d.Message = smart.StatusError, "smartctl could not be run for this disk"
		case dev.Truncated:
			d.Status, d.Message = smart.StatusError, "the output of smartctl for this disk is larger than the limit"
		default:
			p := smart.Parse([]byte(dev.Output))
			d.Status, d.Protocol, d.Verdict, d.Message, d.LogicalBlockSize = p.Status, p.Protocol, p.Verdict, p.Message, p.LogicalBlockSize
			if p.Status == smart.StatusOK && !smart.SameSerial(phys.GetSerial(), p.Serial) {
				// The name now belongs to another disk than the one read from
				// /sys: a value must not go into the wrong history.
				d.Status, d.Verdict, d.Message = smart.StatusError, "", "the disk changed while it was read"
				break
			}
			for _, v := range p.Values {
				d.Values = append(d.Values, &agentv1.SmartValue{Metric: v.Metric, Source: v.Source, Raw: v.Raw, Normalized: v.Normalized})
			}
		}
		out = append(out, d)
	}
	return out
}

// sendSmart sends the last report read, if there is one.
func (a *agent) sendSmart(stream agentv1.AgentService_ConnectClient) error {
	rep := a.smartSnapshot()
	if rep == nil {
		return nil
	}
	return stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Smart{Smart: rep}})
}

// waitFor polls cond until it holds (true), the timeout passes or ctx ends.
func waitFor(ctx context.Context, timeout, poll time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	tick := time.NewTicker(poll)
	defer tick.Stop()
	for {
		if cond() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-tick.C:
		}
	}
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func clipText(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}
