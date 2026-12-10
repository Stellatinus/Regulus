package dbmigrate

import "time"

// What the running hub says about a migration it runs (the dashboard's
// /api/database/migration and the console's local socket share these).

// Phases of a migration in a running hub.
const (
	// PhaseIdle: nothing is running; the hub is not in maintenance.
	PhaseIdle = "idle"
	// PhaseRunning: the hub is in maintenance and copies.
	PhaseRunning = "running"
	// PhaseVerified: the copy is complete and verified; the hub stays in
	// maintenance until the switch is prepared or the move cancelled.
	PhaseVerified = "verified"
	// PhaseFailed: the copy failed; the target is as it was and the hub left
	// maintenance.
	PhaseFailed = "failed"
	// PhaseSwitchPrepared: the switch waits for `regulus db switch` (root)
	// and a restart; the hub stays in maintenance.
	PhaseSwitchPrepared = "switch_prepared"
)

// SwitchCommand is what an administrator runs to make a prepared switch: it
// writes the settings and restarts the hub.
const SwitchCommand = "sudo regulus db switch"

// Request asks the hub to check or start a migration. The password of a
// PostgreSQL target travels in it once and stays in the hub's memory until
// the switch is prepared or the move cancelled.
type Request struct {
	Target    Target `json:"target"`
	MoveAside bool   `json:"move_aside,omitempty"`
}

// Status is the state of the migration in a running hub. It never carries
// the password.
type Status struct {
	Phase       string `json:"phase"`
	Maintenance bool   `json:"maintenance"`
	// Current is the database the hub runs on (Describe), CurrentType its
	// kind: the target of a move is the other one.
	Current     string          `json:"current"`
	CurrentType string          `json:"current_type"`
	Target      string          `json:"target,omitempty"`
	Actor       string          `json:"actor,omitempty"`
	StartedAt   *time.Time      `json:"started_at,omitempty"`
	Checks      []Check         `json:"checks,omitempty"`
	Progress    *StatusProgress `json:"progress,omitempty"`
	Result      *StatusResult   `json:"result,omitempty"`
	// Error is why the move failed (the database's words, never a password).
	Error string `json:"error,omitempty"`
	// SwitchCommand is set once the switch is prepared.
	SwitchCommand string `json:"switch_command,omitempty"`
}

// StatusProgress is the progress of a running copy.
type StatusProgress struct {
	Table  string `json:"table"`
	Index  int    `json:"index"`
	Tables int    `json:"tables"`
	Rows   int64  `json:"rows"`
}

// StatusResult is the report of a verified copy.
type StatusResult struct {
	Schema     int        `json:"schema"`
	Rows       int64      `json:"rows"`
	Tables     []TableSum `json:"tables"`
	MovedAside string     `json:"moved_aside,omitempty"`
	Seconds    float64    `json:"seconds"`
}

// TableSum is one table of the report.
type TableSum struct {
	Name     string `json:"name"`
	Rows     int64  `json:"rows"`
	Checksum string `json:"checksum"`
}

// ResultStatus is the report of res.
func ResultStatus(res Result) *StatusResult {
	out := &StatusResult{Schema: res.Report.Schema, Rows: res.Report.Rows(), MovedAside: res.Report.MovedAside,
		Seconds: res.Finished.Sub(res.Started).Seconds()}
	for _, t := range res.Report.Tables {
		out.Tables = append(out.Tables, TableSum{Name: t.Name, Rows: t.Rows, Checksum: t.Checksum})
	}
	return out
}
