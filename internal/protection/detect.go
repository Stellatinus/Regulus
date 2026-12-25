// Package protection detects the security protection managers on a node
// (posture, intrusion, malware, integrity, hardening) and parses their
// backend observation data for the agent protocol (#762). It does not
// evaluate posture findings or run privileged mutating operations.
package protection

import (
	"context"
	"encoding/json"
	"errors"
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
)

// Probe abstracts host command execution, systemd service status, and file
// stat so detectors can be unit tested with real tool output fixtures.
type Probe interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
	ServiceActive(ctx context.Context, unit string) bool
	StatModTime(path string) (time.Time, bool)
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

func (OSProbe) StatModTime(path string) (time.Time, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}, false
	}
	return info.ModTime().UTC(), true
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

// PostureDetector reports the built-in posture manager (#762).
type PostureDetector struct{}

func (*PostureDetector) ManagerID() string { return ManagerPosture }

func (*PostureDetector) Detect(_ context.Context) (managers.Report, error) {
	return managers.Report{
		Manager: ManagerPosture,
		Backend: "builtin",
		State:   managers.StateActive,
	}, nil
}

// IntrusionDetector detects fail2ban (#762).
type IntrusionDetector struct{ Probe Probe }

func (*IntrusionDetector) ManagerID() string { return ManagerIntrusion }

func (d *IntrusionDetector) Detect(ctx context.Context) (managers.Report, error) {
	out, err := d.Probe.Run(ctx, "fail2ban-client", "--version")
	if err != nil {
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
	statusOut, err := d.Probe.Run(ctx, "fail2ban-client", "status")
	if err == nil {
		jails := parseFail2banJails(string(statusOut))
		totalBans := 0
		for _, j := range jails {
			jOut, jErr := d.Probe.Run(ctx, "fail2ban-client", "status", j)
			if jErr == nil {
				totalBans += parseFail2banCurrentBans(string(jOut))
			}
		}
		rep.ObservationJSON = marshalObservation(map[string]any{
			"jails":        jails,
			"current_bans": totalBans,
		})
	}
	return rep, nil
}

func parseFail2banJails(out string) []string {
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, "Jail list:") {
			continue
		}
		_, rest, ok := strings.Cut(line, "Jail list:")
		if !ok {
			continue
		}
		parts := strings.Split(rest, ",")
		var jails []string
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p != "" {
				jails = append(jails, p)
				if len(jails) >= maxJails {
					break
				}
			}
		}
		return jails
	}
	return nil
}

func parseFail2banCurrentBans(out string) int {
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, "Currently banned:") {
			continue
		}
		_, rest, ok := strings.Cut(line, "Currently banned:")
		if !ok {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(rest))
		if err == nil && n >= 0 {
			return n
		}
	}
	return 0
}

// MalwareDetector detects ClamAV (clamd / freshclam) (#762).
type MalwareDetector struct{ Probe Probe }

func (*MalwareDetector) ManagerID() string { return ManagerMalware }

func (d *MalwareDetector) Detect(ctx context.Context) (managers.Report, error) {
	out, err := d.Probe.Run(ctx, "clamscan", "--version")
	if err != nil {
		out, err = d.Probe.Run(ctx, "clamd", "--version")
		if err != nil {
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
		if mt, ok := d.Probe.StatModTime(p); ok {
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
	if err != nil {
		return managers.Report{Manager: ManagerIntegrity, State: managers.StateAbsent}, nil
	}
	dbPresent := false
	for _, p := range []string{"/var/lib/aide/aide.db", "/var/lib/aide/aide.db.gz"} {
		if _, ok := d.Probe.StatModTime(p); ok {
			dbPresent = true
			break
		}
	}
	state := managers.StateInactive
	if dbPresent {
		state = managers.StateActive
	}
	return managers.Report{
		Manager:         ManagerIntegrity,
		Backend:         "aide",
		Version:         parseFirstVersion(string(out)),
		State:           state,
		ObservationJSON: marshalObservation(map[string]any{"database_present": dbPresent}),
	}, nil
}

// HardeningDetector detects Lynis (#762).
type HardeningDetector struct{ Probe Probe }

func (*HardeningDetector) ManagerID() string { return ManagerHardening }

func (d *HardeningDetector) Detect(ctx context.Context) (managers.Report, error) {
	out, err := d.Probe.Run(ctx, "lynis", "--version")
	if err != nil {
		return managers.Report{Manager: ManagerHardening, State: managers.StateAbsent}, nil
	}
	obs := map[string]any{}
	state := managers.StateInactive
	if mt, ok := d.Probe.StatModTime("/var/log/lynis-report.dat"); ok {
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

var errNotInstalled = errors.New("tool not installed")
