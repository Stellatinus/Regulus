// Package nodeaccess turns SSH access for the dashboard's terminal on and off
// on this machine, and reports its state. "Enable" creates the dedicated local
// account regulus-ssh (password locked, key login only, no sudo), generates an
// ed25519 key pair in process, keeps the public half in
// /etc/regulus/ssh/authorized_keys, writes the sshd drop-in, checks sshd's
// configuration (rolling every change back if it fails or sshd cannot reload),
// and leaves the private key in a one-time handoff file for the agent to pass
// to the hub. "Disable" removes all of it. Reassert is what host-sync runs after
// an update: it rewrites the sshd drop-in on a node where the feature is already
// on. All three remove the /etc/sudoers.d file an earlier version wrote, and
// only that one: a file without Regulus' marker stays.
//
// It does not run an SSH client or server, relay any bytes (the agent does,
// internal/agent), store the private key anywhere but the handoff file, touch
// the administrator's own sshd settings or accounts, or turn anything on by
// itself: only Enable creates what the feature needs. Every action on the
// machine goes through Host, so the tests run in a temporary directory with a
// fake command runner and never touch the real system.
package nodeaccess
