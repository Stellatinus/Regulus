package auth

// The audit events of the power commands (#705): restarting and shutting down a
// server from the node window. The actor is the user; the target is the node.
const (
	// EventNodeRestartRequested: an administrator asked a node to restart and the
	// hub sent the command.
	EventNodeRestartRequested = "node_restart_requested"
	// EventNodeShutdownRequested: the same for a shut down.
	EventNodeShutdownRequested = "node_shutdown_requested"
	// EventNodeWakeRequested: the same for switching an off node on with
	// Wake-on-LAN (#706).
	EventNodeWakeRequested = "node_wake_requested"
	// EventNodePowerResult: how the command ended (accepted by the node's root
	// helper, refused by it, or the connection went away after it was sent).
	EventNodePowerResult = "node_power_result"
	// EventNodePowerDenied: a request was refused; the detail says why
	// (permission, step_up, offline, capability, confirmation, busy, update).
	EventNodePowerDenied = "node_power_denied"
)
