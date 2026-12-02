package auth

// The audit events of the SSH terminal (docs/node-access.md, "Revision of
// 2026-12-02"). None carries what was typed or shown.
const (
	// EventTerminalOpened: a terminal session started on a node (the target).
	EventTerminalOpened = "terminal_opened"
	// EventTerminalClosed: it ended; the detail says why, how long and how many bytes.
	EventTerminalClosed = "terminal_closed"
	// EventTerminalDenied: a session was refused; the detail says why
	// (permission, step-up, node state, limit, host key, connection).
	EventTerminalDenied = "terminal_denied"
	// EventNodeSSHEnabled: a node handed its SSH access over and the hub stored it.
	// The actor is the node.
	EventNodeSSHEnabled = "node_ssh_enabled"
	// EventNodeSSHDisabled: a node reported its SSH access off and the hub
	// dropped the key, or the node was revoked.
	EventNodeSSHDisabled = "node_ssh_disabled"
)
