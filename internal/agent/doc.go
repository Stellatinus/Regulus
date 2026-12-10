// Package agent is the client side of the agent-hub contract defined in
// proto/regulus/agent/v1. It reports the machine (system information,
// heartbeat, metrics, the identifiers of its physical disks, the inventory of
// the machine that package inventory reads (inventory.go, #62), and the state
// of the plugins it is given) to a hub and
// executes the commands the hub sends, such as applying an update. It does not
// run plugins itself: `regulus agent` hands it the supervisor's status. It
// reads the identifiers of a disk (physdisks.go) but does not decide its
// identity: that is the hub's, through internal/diskid.
//
// The same code runs in two places:
//
//   - inside the hub, as the built-in agent, over the in-process transport of
//     package inproc (see Run in agent.go);
//   - on a remote server, as `regulus agent`, which connects outbound to the hub
//     over gRPC with TLS 1.3 and a client certificate (remote.go: Enroll
//     exchanges a single-use token for credentials, Credentials.Dial opens the
//     connection).
//
// It also serves SSH access for the dashboard's terminal when the node turned
// it on locally (ssh.go): it reports the state in every heartbeat, passes the
// key that `regulus node-access enable` left in the handoff file on to the hub
// (and deletes the file when the hub confirms), and relays the bytes of one
// tunnel to the node's sshd on 127.0.0.1. It never turns the access on or off
// and never keeps or logs the private key.
//
// It checks its own Regulus units (internal/hostsync CheckAgent) and reports
// them with the heartbeat when they change (units.go), and hands a repair
// request that the hub sends (HostRepair) to its own update helper; it never
// repairs anything itself and never takes a path or a command from the hub.
//
// Reading order: agent.go (Run and Options), collector.go and sysinfo.go (what is
// measured), update.go (applying an update), remote.go (enrollment, and the remote
// connection with its keepalive), replay.go (the reports kept while the hub is
// away, sent again when it is back, only to a hub that offers it). The
// certificates are issued by package pki through the hub, and the hub side of
// the protocol lives in package hub.
package agent
