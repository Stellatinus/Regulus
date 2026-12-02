// Package nodessh is the hub's side of the SSH terminal (docs/node-access.md,
// "Revision of 2026-12-02"): the key a node handed over, kept in the database,
// and the SSH client that logs in with it.
//
// What it does: checks what a node hands over (the account name, an ed25519
// key pair that matches, the node's host key; Check); keeps one row per node in
// the table node_ssh, with the private key encrypted under a key derived from
// the hub secret like the two-factor secrets (Store; the key never leaves it
// except through Get, and never through a log or a String); and runs an SSH
// client over any net.Conn, pinned to the stored host key, with a PTY and a
// shell and nothing else (Connect: no agent, port or X11 forwarding).
//
// What it does not do: carry the bytes to the node (internal/hub opens a
// tunnel through the agent and gives its end as a net.Conn), decide who may
// open a terminal or how many (internal/hub), write audit entries, or manage
// the node's side (the agent and `regulus node-access` do).
package nodessh
