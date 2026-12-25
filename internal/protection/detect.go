// Package protection detects the security protection managers on a node
// (posture, intrusion, malware, integrity, hardening) and parses their
// backend observation data for the agent protocol (#762). It does not
// evaluate posture findings or run privileged mutating operations.
package protection

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/managers"
)

// Protection manager IDs (#762, #759).
const (
	ManagerPosture   = "posture"
	ManagerIntrusion = "intrusion"
	ManagerMalware   = "malware"
	ManagerIntegrity = "integrity"
	ManagerHardening = "hardening"
)

const (
	maxObservationBytes = 16 << 10 // ENG-6
	maxJails            = 64       // ENG-6
	maxJailName         = 128      // ENG-6
)

// Probe abstracts host command execution, systemd service status, and file
// stat so detectors can be unit tested with real tool output fixtures.
type Probe interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
	ServiceActive(ctx context.Context, unit string) bool
	// StatModTime returns fs.ErrNotExist for a missing file; any other error
	// means that the agent cannot tell (for example permission denied).
	StatModTime(path string) (time.Time, error)
	Now() time.Time
}

// OSProbe is the default unprivileged Probe running on the local host.
type OSProbe struct{}

func (OSProbe) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return exec.CommandContext(cctx, name, args...).Output()
}

func (OSProbe) ServiceActive(ctx context.Context, unit string) bool {
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "systemctl", "is-active", unit).Output()
	return err == nil && strings.TrimSpace(string(out)) == "active"
}

func (OSProbe) StatModTime(path string) (time.Time, error) {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}, err
	}
	return info.ModTime().UTC(), nil
}

func (OSProbe) Now() time.Time { return time.Now().UTC() }

func marshalObservation(v any) string {
	b, err := json.Marshal(v)
	if err != nil || len(b) > maxObservationBytes {
		return ""
	}
	return string(b)
}

// NewRegistry returns a managers.Registry with all five protection managers
// registered and any previously confirmed backends applied (#762).
func NewRegistry(probe Probe, confirmed map[string]string) *managers.Registry {
	if probe == nil {
		probe = OSProbe{}
	}
	reg := managers.NewRegistry()
	reg.Register(&PostureDetector{})
	reg.Register(&IntrusionDetector{Probe: probe})
	reg.Register(&MalwareDetector{Probe: probe})
	reg.Register(&IntegrityDetector{Probe: probe})
	reg.Register(&HardeningDetector{Probe: probe})
	for mgr, backend := range confirmed {
		if mgr != "" && backend != "" {
			reg.SetConfirmed(mgr, backend)
		}
	}
	return reg
}

// DetectAll runs all five protection detectors and returns their Reports sorted
// deterministically by manager ID.
func DetectAll(ctx context.Context, probe Probe, confirmed map[string]string) ([]managers.Report, error) {
	reps, err := NewRegistry(probe, confirmed).DetectAll(ctx)
	if err != nil {
		return nil, err
	}
	sort.Slice(reps, func(i, j int) bool { return reps[i].Manager < reps[j].Manager })
	return reps, nil
}

// installed tells a tool that is not on the machine from one that is but did
// not answer (a timeout, a refusal): only the first is "absent" (UX-2).
func installed(err error) bool { return !errors.Is(err, exec.ErrNotFound) }

// NewPrivilegedRegistry holds the detectors the root helper answers for when
// the agent's own user cannot read the data: fail2ban's socket and AIDE's
// database directory belong to root (#762, ARCH-4). allowed is asked on every
// call: the node's local opt-in, which the hub cannot change.
func NewPrivilegedRegistry(probe Probe, allowed func() bool) *managers.Registry {
	if probe == nil {
		probe = OSProbe{}
	}
	reg := managers.NewRegistry()
	reg.Register(gated{&IntrusionDetector{Probe: probe}, allowed})
	reg.Register(gated{&IntegrityDetector{Probe: probe}, allowed})
	return reg
}

type gated struct {
	managers.Detector
	allowed func() bool
}

func (g gated) Detect(ctx context.Context) (managers.Report, error) {
	if g.allowed == nil || !g.allowed() {
		return managers.Report{}, errors.New("protection detection is not turned on for this node")
	}
	return g.Detector.Detect(ctx)
}

// PostureDetector reports the built-in posture manager (#762). No check
// exists yet (#763), so it reports absent rather than claim one runs (UX-2).
type PostureDetector struct{}

func (*PostureDetector) ManagerID() string { return ManagerPosture }

func (*PostureDetector) Detect(_ context.Context) (managers.Report, error) {
	return managers.Report{Manager: ManagerPosture, State: managers.StateAbsent}, nil
}

// IntrusionDetector detects fail2ban (#762).
type IntrusionDetector struct{ Probe Probe }

func (*IntrusionDetector) ManagerID() string { return ManagerIntrusion }

func (d *IntrusionDetector) Detect(ctx context.Context) (managers.Report, error) {
	out, err := d.Probe.Run(ctx, "fail2ban-client", "--version")
	if err != nil && !installed(err) {
		return managers.Report{Manager: ManagerIntrusion, State: managers.StateAbsent}, nil
	}
	ver := parseFirstVersion(string(out))
	rep := managers.Report{
		Manager: ManagerIntrusion,
		Backend: "fail2ban",
		Version: ver,
		State:   managers.StateInactive,
	}
	if !d.Probe.ServiceActive(ctx, "fail2ban") {
		return rep, nil
	}
	rep.State = managers.StateActive
	// fail2ban's socket is root's: without it the jails are not reported
	// (never reported as none).
	statusOut, err := d.Probe.Run(ctx, "fail2ban-client", "status")
	if err != nil {
		return rep, nil
	}
	jails, truncated := parseFail2banJails(string(statusOut))
	obs := map[string]any{"jails": jails}
	if truncated {
		obs["truncated"] = true
	}
	total, complete := 0, !truncated
	for _, j := range jails {
		jOut, jErr := d.Probe.Run(ctx, "fail2ban-client", "status", j)
		n, ok := parseFail2banCurrentBans(string(jOut))
		if jErr != nil || !ok {
			complete = false
			continue
		}
		total += n
	}
	// A partial sum is not the number of bans (UX-2).
	if complete {
		obs["current_bans"] = total
	}
	rep.ObservationJSON = marshalObservation(obs)
	return rep, nil
}

// parseFail2banJails returns at most maxJails jail names and whether some
// were left out (ENG-6). A name that looks like a flag is never passed on.
func parseFail2banJails(out string) ([]string, bool) {
	for _, line := range strings.Split(out, "\n") {
		_, rest, ok := strings.Cut(line, "Jail list:")
		if !ok {
			continue
		}
		jails, truncated := []string{}, false
		for _, p := range strings.Split(rest, ",") {
			p = strings.TrimSpace(p)
			switch {
			case p == "":
			case strings.HasPrefix(p, "-") || len(p) > maxJailName || len(jails) >= maxJails:
				truncated = true
			default:
				jails = append(jails, p)
			}
		}
		return jails, truncated
	}
	return []string{}, false
}

func parseFail2banCurrentBans(out string) (int, bool) {
	for _, line := range strings.Split(out, "\n") {
		_, rest, ok := strings.Cut(line, "Currently banned:")
		if !ok {
			continue
		}
		if n, err := strconv.Atoi(strings.TrimSpace(rest)); err == nil && n >= 0 {
			return n, true
		}
	}
	return 0, false
}

// MalwareDetector detects ClamAV (clamd / freshclam) (#762).
type MalwareDetector struct{ Probe Probe }

func (*MalwareDetector) ManagerID() string { return ManagerMalware }

func (d *MalwareDetector) Detect(ctx context.Context) (managers.Report, error) {
	out, err := d.Probe.Run(ctx, "clamscan", "--version")
	if err != nil && !installed(err) {
		out, err = d.Probe.Run(ctx, "clamd", "--version")
		if err != nil && !installed(err) {
			return managers.Report{Manager: ManagerMalware, State: managers.StateAbsent}, nil
		}
	}
	rep := managers.Report{
		Manager: ManagerMalware,
		Backend: "clamav",
		Version: parseFirstVersion(string(out)),
		State:   managers.StateInactive,
	}
	if d.Probe.ServiceActive(ctx, "clamav-daemon") || d.Probe.ServiceActive(ctx, "clamav-freshclam") {
		rep.State = managers.StateActive
	}
	obs := map[string]any{}
	for _, p := range []string{"/var/lib/clamav/daily.cvd", "/var/lib/clamav/daily.cld"} {
		if mt, err := d.Probe.StatModTime(p); err == nil {
			age := int(d.Probe.Now().Sub(mt).Hours())
			if age < 0 {
				age = 0
			}
			obs["signatures_age_hours"] = age
			break
		}
	}
	if len(obs) > 0 {
		rep.ObservationJSON = marshalObservation(obs)
	}
	return rep, nil
}

// IntegrityDetector detects AIDE (#762).
type IntegrityDetector struct{ Probe Probe }

func (*IntegrityDetector) ManagerID() string { return ManagerIntegrity }

func (d *IntegrityDetector) Detect(ctx context.Context) (managers.Report, error) {
	out, err := d.Probe.Run(ctx, "aide", "--version")
	if err != nil && !installed(err) {
		return managers.Report{Manager: ManagerIntegrity, State: managers.StateAbsent}, nil
	}
	dbPresent, unknown := false, false
	for _, p := range []string{"/var/lib/aide/aide.db", "/var/lib/aide/aide.db.gz"} {
		_, err := d.Probe.StatModTime(p)
		if err == nil {
			dbPresent = true
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			unknown = true
		}
	}
	rep := managers.Report{
		Manager: ManagerIntegrity,
		Backend: "aide",
		Version: parseFirstVersion(string(out)),
		State:   managers.StateInactive,
	}
	if dbPresent {
		rep.State = managers.StateActive
	}
	// A database the agent cannot look for is not a missing one (UX-2).
	if dbPresent || !unknown {
		rep.ObservationJSON = marshalObservation(map[string]any{"database_present": dbPresent})
	}
	return rep, nil
}

// HardeningDetector detects Lynis (#762).
type HardeningDetector struct{ Probe Probe }

func (*HardeningDetector) ManagerID() string { return ManagerHardening }

func (d *HardeningDetector) Detect(ctx context.Context) (managers.Report, error) {
	out, err := d.Probe.Run(ctx, "lynis", "--version")
	if err != nil && !installed(err) {
		return managers.Report{Manager: ManagerHardening, State: managers.StateAbsent}, nil
	}
	obs := map[string]any{}
	state := managers.StateInactive
	if mt, err := d.Probe.StatModTime("/var/log/lynis-report.dat"); err == nil {
		state = managers.StateActive
		obs["last_report"] = mt.Format(time.RFC3339)
	}
	var obsJSON string
	if len(obs) > 0 {
		obsJSON = marshalObservation(obs)
	}
	return managers.Report{
		Manager:         ManagerHardening,
		Backend:         "lynis",
		Version:         parseFirstVersion(string(out)),
		State:           state,
		ObservationJSON: obsJSON,
	}, nil
}

func parseFirstVersion(s string) string {
	for _, tok := range strings.Fields(s) {
		tok = strings.TrimPrefix(tok, "v")
		tok = strings.TrimRight(tok, ",;")
		if len(tok) > 0 && tok[0] >= '0' && tok[0] <= '9' {
			if i := strings.IndexByte(tok, '/'); i > 0 {
				tok = tok[:i]
			}
			return tok
		}
	}
	return ""
}
