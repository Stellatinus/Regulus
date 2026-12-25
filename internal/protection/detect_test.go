package protection

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/managers"
)

type fixtureProbe struct {
	now      time.Time
	commands map[string]string
	services map[string]bool
	files    map[string]time.Time
}

func (f *fixtureProbe) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	out, ok := f.commands[key]
	if !ok {
		return nil, errNotInstalled
	}
	return []byte(out), nil
}

func (f *fixtureProbe) ServiceActive(_ context.Context, unit string) bool {
	return f.services[unit]
}

func (f *fixtureProbe) StatModTime(path string) (time.Time, bool) {
	t, ok := f.files[path]
	return t, ok
}

func (f *fixtureProbe) Now() time.Time { return f.now }

func TestDetectAllAbsentWhenNoToolsInstalled(t *testing.T) {
	probe := &fixtureProbe{now: time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)}
	reps, err := DetectAll(context.Background(), probe, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(reps) != 5 {
		t.Fatalf("expected 5 protection managers, got %d", len(reps))
	}
	for _, r := range reps {
		if r.Manager == ManagerPosture {
			if r.State != managers.StateActive || r.Backend != "builtin" {
				t.Fatalf("posture = %+v", r)
			}
			continue
		}
		if r.State != managers.StateAbsent || r.Backend != "" || r.ObservationJSON != "" {
			t.Fatalf("expected absent with nothing else for %s, got %+v", r.Manager, r)
		}
	}
}

func TestDetectAllWithFixturesAndBackendChanged(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	probe := &fixtureProbe{
		now: now,
		commands: map[string]string{
			"fail2ban-client --version": "Fail2Ban v1.0.2\n",
			"fail2ban-client status":    "Status\n|- Number of jail:\t2\n`- Jail list:\tsshd, nginx-http-auth\n",
			"fail2ban-client status sshd": "Status for the jail: sshd\n|- Filter\n|  |- Currently failed:\t3\n`- Actions\n   |- Currently banned:\t4\n",
			"fail2ban-client status nginx-http-auth": "Status for the jail: nginx-http-auth\n`- Actions\n   |- Currently banned:\t2\n",
			"clamscan --version": "ClamAV 1.0.7/27480/Wed Dec 24 09:00:00 2026\n",
			"aide --version":     "Aide 0.18.6\n",
			"lynis --version":    "3.1.1\n",
		},
		services: map[string]bool{
			"fail2ban":      true,
			"clamav-daemon": true,
		},
		files: map[string]time.Time{
			"/var/lib/clamav/daily.cld": now.Add(-6 * time.Hour),
			"/var/lib/aide/aide.db.gz":  now.Add(-48 * time.Hour),
			"/var/log/lynis-report.dat": now.Add(-24 * time.Hour),
		},
	}

	// Simulate administrator previously confirming "crowdsec" for intrusion.
	confirmed := map[string]string{
		ManagerIntrusion: "crowdsec",
	}
	reps, err := DetectAll(context.Background(), probe, confirmed)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]managers.Report{}
	for _, r := range reps {
		byID[r.Manager] = r
	}

	intr := byID[ManagerIntrusion]
	if intr.State != managers.StateActive || intr.Backend != "fail2ban" || intr.Version != "1.0.2" {
		t.Fatalf("unexpected intrusion report: %+v", intr)
	}
	if !intr.BackendChanged || intr.PreviousBackend != "crowdsec" {
		t.Fatalf("expected backend_changed from crowdsec, got %+v", intr)
	}
	var intrObs struct {
		Jails       []string `json:"jails"`
		CurrentBans int      `json:"current_bans"`
	}
	if err := json.Unmarshal([]byte(intr.ObservationJSON), &intrObs); err != nil {
		t.Fatal(err)
	}
	if len(intrObs.Jails) != 2 || intrObs.CurrentBans != 6 {
		t.Fatalf("unexpected fail2ban obs: %+v", intrObs)
	}

	mal := byID[ManagerMalware]
	if mal.State != managers.StateActive || mal.Backend != "clamav" || mal.Version != "1.0.7" {
		t.Fatalf("unexpected malware report: %+v", mal)
	}
	if !strings.Contains(mal.ObservationJSON, `"signatures_age_hours":6`) {
		t.Fatalf("unexpected malware obs: %s", mal.ObservationJSON)
	}

	integ := byID[ManagerIntegrity]
	if integ.State != managers.StateActive || integ.Backend != "aide" || !strings.Contains(integ.ObservationJSON, `"database_present":true`) {
		t.Fatalf("unexpected integrity report: %+v", integ)
	}

	hard := byID[ManagerHardening]
	if hard.State != managers.StateActive || hard.Backend != "lynis" || hard.Version != "3.1.1" || !strings.Contains(hard.ObservationJSON, `"last_report"`) {
		t.Fatalf("unexpected hardening report: %+v", hard)
	}
}

func TestDetectErrorsNeverLeak(t *testing.T) {
	probe := &fixtureProbe{
		commands: map[string]string{
			"aide --version": "Aide 0.18.6\n",
		},
	}
	d := &IntegrityDetector{Probe: probe}
	rep, err := d.Detect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rep.State != managers.StateInactive || !strings.Contains(rep.ObservationJSON, `"database_present":false`) {
		t.Fatalf("expected inactive aide without db, got %+v", rep)
	}
	_ = errors.New("unused")
}
