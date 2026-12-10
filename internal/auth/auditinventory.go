package auth

// The audit events of the inventory of a server (#62). The actor is the user;
// the target is the server. Every read is recorded, not only the changes:
// the inventory shows the attack surface of a machine.
const (
	// EventInventoryRead: a user read the inventory of a server.
	EventInventoryRead = "inventory_read"
	// EventInventoryRefresh: a user asked the agent for a new inventory; the
	// detail says how it ended.
	EventInventoryRefresh = "inventory_refresh"
)
