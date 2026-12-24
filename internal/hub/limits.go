package hub

import (
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CodexCircle/Regulus/internal/apt"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/update"
)

// What one agent can make the hub receive, keep and broadcast. An agent is a
// remote machine, so anything it sends is untrusted: a compromised or buggy
// one must not be able to exhaust the memory of the hub.
const (
	// maxAgentMessageBytes is the largest message the agent port accepts. A
	// Hello or a metrics report with the lists below is a few kilobytes, and
	// an enrollment request carries one certificate request.
	maxAgentMessageBytes = 256 << 10
	// maxAgentStreams bounds the streams of one connection; an agent uses one.
	maxAgentStreams = 8
	// maxListEntries bounds the disks, the network interfaces and the plugins
	// of a report.
	maxListEntries = 64
	// maxGPUsPerAgent bounds the dedicated GPUs of one report (#1205).
	maxGPUsPerAgent = 16
	// maxTextBytes bounds every text an agent reports (host name, version,
	// mount point, interface name…).
	maxTextBytes = 256
	// minReportGapFraction: a report that comes sooner than this fraction of the
	// metrics interval after the previous one is dropped.
	minReportGapFraction = 2
)

// cleanText cuts s to maxTextBytes (on a character boundary) and removes
// control characters, so that nothing an agent says can disturb logs, the
// terminal console or the dashboard.
func cleanText(s string) string {
	if len(s) > maxTextBytes {
		s = s[:maxTextBytes]
		for !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
	}
	if strings.IndexFunc(s, unicode.IsControl) < 0 && utf8.ValidString(s) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
}

// sanitizeHello limits the texts of Hello in place.
func sanitizeHello(h *agentv1.Hello) {
	h.AgentVersion = cleanText(h.GetAgentVersion())
	h.AgentId = cleanText(h.GetAgentId())
	if !sanitizeUpdateResult(h.GetUpdateResult()) {
		h.UpdateResult = nil
	}
	if sys := h.GetSystem(); sys != nil {
		sys.Hostname = cleanText(sys.GetHostname())
		sys.Os = cleanText(sys.GetOs())
		sys.OsVersion = cleanText(sys.GetOsVersion())
		sys.Kernel = cleanText(sys.GetKernel())
		sys.Arch = cleanText(sys.GetArch())
		sys.Container = cleanText(sys.GetContainer())
	}
}

// sanitizeUpdateResult limits the update helper's result that an agent sends in
// Hello (#337) or in a heartbeat (#411): the texts are cut and cleaned, a few
// arguments are kept. It reports false for nil and for an outcome that is not
// one the helper writes: the caller then drops the whole result.
func sanitizeUpdateResult(r *agentv1.UpdateResult) bool {
	if r == nil {
		return false
	}
	switch r.GetOutcome() {
	case update.OutcomeInstalling, update.OutcomeApplied, update.OutcomeRolledBack, update.OutcomeFailed:
	default:
		return false
	}
	r.Version = cleanText(r.GetVersion())
	r.From = cleanText(r.GetFrom())
	r.Message = cleanText(r.GetMessage())
	r.Code = cleanText(r.GetCode())
	if len(r.Args) > maxListEntries {
		kept := make(map[string]string, maxListEntries)
		for k, v := range r.Args {
			if len(kept) == maxListEntries {
				break
			}
			kept[k] = v
		}
		r.Args = kept
	}
	for k, v := range r.Args {
		r.Args[k] = cleanText(v)
	}
	return true
}

// sanitizeReport limits the lists and the texts of a report in place and
// reports whether it had to cut something.
func sanitizeReport(r *agentv1.MetricsReport) (cut bool) {
	if len(r.Disks) > maxListEntries {
		r.Disks, cut = r.Disks[:maxListEntries], true
	}
	if len(r.Networks) > maxListEntries {
		r.Networks, cut = r.Networks[:maxListEntries], true
	}
	if len(r.Unavailable) > maxListEntries {
		r.Unavailable, cut = r.Unavailable[:maxListEntries], true
	}
	if len(r.PhysicalDisks) > maxDisksPerAgent {
		r.PhysicalDisks, cut = r.PhysicalDisks[:maxDisksPerAgent], true
	}
	for _, d := range r.PhysicalDisks {
		d.Device, d.Vendor, d.Model, d.Serial = cleanText(d.GetDevice()), cleanText(d.GetVendor()), cleanText(d.GetModel()), cleanText(d.GetSerial())
		d.Wwn, d.WwnKind, d.Transport = cleanText(d.GetWwn()), cleanText(d.GetWwnKind()), cleanText(d.GetTransport())
	}
	if len(r.DiskLayers) > maxListEntries {
		r.DiskLayers, cut = r.DiskLayers[:maxListEntries], true
	}
	for _, b := range r.DiskLayers {
		b.Name, b.Kind, b.Parent, b.DmName = cleanText(b.GetName()), cleanText(b.GetKind()), cleanText(b.GetParent()), cleanText(b.GetDmName())
		b.RaidLevel, b.RaidState = cleanText(b.GetRaidLevel()), cleanText(b.GetRaidState())
		b.FsType, b.MountPoint = cleanText(b.GetFsType()), cleanText(b.GetMountPoint())
		for i, s := range b.Slaves {
			b.Slaves[i] = cleanText(s)
		}
		for i, h := range b.Holders {
			b.Holders[i] = cleanText(h)
		}
	}
	r.Collector = cleanText(r.GetCollector())
	for i, u := range r.Unavailable {
		r.Unavailable[i] = cleanText(u)
	}
	for _, d := range r.Disks {
		d.MountPoint, d.Filesystem = cleanText(d.GetMountPoint()), cleanText(d.GetFilesystem())
	}
	for _, n := range r.Networks {
		n.Interface = cleanText(n.GetInterface())
	}
	if len(r.Gpus) > maxGPUsPerAgent {
		r.Gpus, cut = r.Gpus[:maxGPUsPerAgent], true
	}
	// A value that is not a number cannot be written in JSON and would break
	// every answer that carries the report: such a card is left out.
	gpus := r.Gpus[:0]
	for _, g := range r.Gpus {
		if u := g.GetUsagePercent(); math.IsNaN(u) || math.IsInf(u, 0) {
			cut = true
			continue
		}
		g.UsagePercent = max(0, min(100, g.GetUsagePercent()))
		g.Name, g.Vendor = cleanText(g.GetName()), cleanText(g.GetVendor())
		gpus = append(gpus, g)
	}
	r.Gpus = gpus
	return cut
}

// reportTooSoon tells whether a report arrived before the allowed gap since
// the previous one. The agent sends one every metricsInterval, so half of it
// leaves room for jitter and for the report sent right after a reconnect.
func reportTooSoon(last, now time.Time, interval time.Duration) bool {
	if last.IsZero() || interval <= 0 {
		return false
	}
	return now.Sub(last) < interval/minReportGapFraction
}

// sanitizeAptProgress limits what an agent says about the package it is working
// on (#871), in place: only names that can be package names are kept, and the
// list of finished ones is cut. It reports false for nil.
func sanitizeAptProgress(p *agentv1.AptProgress) bool {
	if p == nil {
		return false
	}
	if !apt.ValidName(p.GetCurrent()) {
		p.Current = ""
	}
	done := p.Done[:0]
	for _, n := range p.GetDone() {
		if apt.ValidName(n) && len(done) < apt.MaxProgressDone {
			done = append(done, n)
		}
	}
	p.Done = done
	p.Total = min(p.GetTotal(), 1<<20)
	return true
}

// maxAptPackages bounds the packages of an apt state, as the protocol says (the
// agent cuts at 200 as well).
const maxAptPackages = 200

// sanitizeApt limits what an agent says about its packages (#451), in place:
// the list is cut, the texts are cleaned, and a state of a machine without apt
// carries nothing else. It reports false for nil.
func sanitizeApt(a *agentv1.AptState) bool {
	if a == nil {
		return false
	}
	if !a.GetSupported() {
		a.RefreshedAt, a.Upgradable, a.Security, a.Held, a.RebootRequired, a.Packages = nil, 0, 0, 0, false, nil
		return true
	}
	if len(a.Packages) > maxAptPackages {
		a.Packages = a.Packages[:maxAptPackages]
	}
	for _, p := range a.Packages {
		p.Name = cleanText(p.GetName())
		p.OldVersion = cleanText(p.GetOldVersion())
		p.NewVersion = cleanText(p.GetNewVersion())
	}
	// The counts cannot be below what is listed.
	a.Upgradable = max(a.GetUpgradable(), uint32(len(a.Packages))) //nolint:gosec // bounded by maxAptPackages
	a.Security = min(a.GetSecurity(), a.GetUpgradable())
	return true
}
