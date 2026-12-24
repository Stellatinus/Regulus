package alerts

import "time"

// Snapshot is what the hub knows at one moment. The hub builds it, so the
// engine reads no registry, report or certificate itself and can be tested
// with a made-up one.
type Snapshot struct {
	Now time.Time
	// Only, when not empty, limits the evaluation to these conditions; the
	// alerts of the others are left as they are. The hub uses it to say at
	// once that it lost the active-hub lock.
	Only []Condition

	// Agents are the servers the hub knows: the enrolled ones that are not
	// revoked, and the connected ones. An alert about a server that is not in
	// the list is resolved with the reason subject_gone.
	Agents []Agent
	// Certificates are the end dates of the CA, the listener and the agents.
	Certificates []Certificate
	// UpdateFailures are the servers whose update failed or was rolled back
	// and that are still behind.
	UpdateFailures []UpdateFailure
	// HubLockLost is true while another hub holds the active-hub lock.
	HubLockLost bool
	// Units are the machines whose units are known now. A machine that is not
	// listed keeps its alert: unknown is not "they match".
	Units []UnitsCheck
	// RestoreFailures are the things an automation started and could not stop.
	RestoreFailures []RestoreFailure
}

// RestoreFailure is one of them. AgentID is empty on the hub's own machine.
type RestoreFailure struct {
	ID         string
	Automation string
	AgentID    string
	Server     string
	Kind       string
	Name       string
}

// UnitsCheck is what is known about the units of one machine.
type UnitsCheck struct {
	// AgentID is empty for the hub's own units.
	AgentID string
	Name    string
	// Units are the names of the units that are not this version's, separated
	// by ", "; empty when they all are.
	Units string
	// Command is what an administrator runs on that machine; one per line.
	Command string
	Version string
}

func (u UnitsCheck) subject() string {
	if u.AgentID == "" {
		return "hub:units"
	}
	return "agent:" + u.AgentID + ":units"
}

// Agent is one server.
type Agent struct {
	ID   string
	Name string
	// Connected says whether the server has a connection now; LastSeen is when
	// it last had one (zero if never).
	Connected bool
	LastSeen  time.Time
	// PlannedStop is true while the server is down because an administrator
	// restarted or shut it down from Regulus (#705): it is not a lost server,
	// so the agent_offline rule does not fire for it. The hub clears it when the
	// server connects again, and a restart that does not come back clears it
	// after a limit.
	PlannedStop bool
	// Reporting is true when Connected and a recent report is the source of
	// the numbers below. A server that is not reporting is not evaluated for
	// disks, memory or CPU: one outage is one alert.
	Reporting bool
	// CPUPercent is nil when the server could not read it.
	CPUPercent    *float64
	MemoryPercent *float64 // in use, without cache
	Disks         []Disk
}

// Disk is a mounted file system of a server.
type Disk struct {
	Mount      string
	TotalBytes uint64
	UsedBytes  uint64
}

// Certificate is a certificate with its end date. Subject is stable: "ca",
// "listener" or "agent:<id>"; AgentID is set for an agent's certificate.
type Certificate struct {
	Subject  string
	AgentID  string
	Name     string
	NotAfter time.Time
}

// UpdateFailure is a server whose update did not work.
type UpdateFailure struct {
	AgentID string
	Name    string
	Version string
	Message string
}
