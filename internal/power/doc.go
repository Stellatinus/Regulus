// Package power restarts or switches off the machine Regulus runs on, through
// a root helper with two fixed operations (#705). It does what an administrator
// would do with `systemctl reboot` and `systemctl poweroff`, and nothing else:
// no argument, path or command line comes from a request.
//
// Two halves, like the system packages' helper (internal/apt) and the update of
// Regulus itself (internal/update):
//
//   - The agent (unprivileged, with NoNewPrivileges) leaves a request that names
//     one of two operations, system.reboot or system.poweroff, and nothing else
//     (WriteRequest); systemd starts `regulus power-apply` when the file exists.
//   - Helper (helper.go) is the root half: it takes the request, checks the name
//     against that fixed list, writes a result saying it accepted, and then runs
//     the one command that belongs to the operation. The result comes first
//     because the machine is going away.
//
// It does not switch a machine back on (nothing here can: that is the machine's
// own power button, or Wake-on-LAN, which is a different feature), does not
// schedule anything, and does not stop services or containers first: the
// machine's own shutdown does. Whether the person may ask, and the
// confirmations, are decided by the hub (internal/hub/power.go); the agent side
// is internal/agent/power.go.
package power
