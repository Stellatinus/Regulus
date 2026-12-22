package plugin

import (
	"errors"
	"strings"
)

var (
	// ErrPermissionNotRequested is returned when a plugin calls an operation
	// whose permission its manifest does not request.
	ErrPermissionNotRequested = errors.New("plugin permission not requested")
	// ErrPermissionNotApproved is returned when a plugin calls an operation
	// whose permission an administrator has not approved (ECO-4, #1019).
	ErrPermissionNotApproved = errors.New("plugin permission not approved")
)

// Op is one thing a plugin's page may ask the hub for through the bridge
// (POST /api/plugins/{id}/call, #261). The list is fixed in the core: a plugin
// cannot add an operation, and every operation is read-only.
type Op struct {
	// Name is what the page sends: "<area>.<what>".
	Name string
	// Permission is the plugin permission it needs, without the plugin id:
	// the plugin's manifest must request "<id>.<Permission>".
	Permission string
	// Core is the permission the logged-in person needs (internal/auth). The
	// narrower of the two wins: both are required.
	Core string
}

// Ops is the whole allowlist. A test in internal/hub checks that Core names
// real permissions (this package does not import internal/auth).
var Ops = []Op{
	{Name: "inventory.disks", Permission: "read", Core: "inventory.read"},
	{Name: "inventory.disk_moves", Permission: "read", Core: "inventory.read"},
	{Name: "inventory.disk_layers", Permission: "read", Core: "inventory.read"},
	{Name: "inventory.disk_health", Permission: "read", Core: "inventory.read"},
	{Name: "inventory.disk_health_history", Permission: "read", Core: "inventory.read"},
}

// LookupOp finds an operation by name.
func LookupOp(name string) (Op, bool) {
	for _, o := range Ops {
		if o.Name == name {
			return o, true
		}
	}
	return Op{}, false
}

// PluginPermission is the id of the permission the plugin must request.
func (o Op) PluginPermission(pluginID string) string { return pluginID + "." + o.Permission }

// Requests reports whether the manifest asks for the permission.
func (m Manifest) Requests(permission string) bool {
	for _, p := range m.Permissions {
		if strings.EqualFold(p.ID, permission) {
			return true
		}
	}
	return false
}

// Allows reports whether the manifest requests permission AND permission is in
// the administrator's approved list (ECO-4, SEC-1).
func (m Manifest) Allows(permission string, approved []string) bool {
	if !m.Requests(permission) {
		return false
	}
	for _, a := range approved {
		if strings.EqualFold(a, permission) {
			return true
		}
	}
	return false
}

// CheckPermission enforces that m requests permission and, when source.json
// records approved_permissions, that the administrator approved it (#1019,
// ECO-2, ECO-4, SEC-11).
func CheckPermission(pluginsDir string, m Manifest, permission string) error {
	if !m.Requests(permission) {
		return ErrPermissionNotRequested
	}
	if approved, hasApproval := ApprovedPermissionsFor(pluginsDir, m.ID); hasApproval {
		if !m.Allows(permission, approved) {
			return ErrPermissionNotApproved
		}
	}
	return nil
}

// BridgeNeeds is the permission of the core that a person needs to use what the
// plugin asks the bridge for: the Core permission shared by every operation
// whose plugin permission the manifest requests. It is empty when the plugin
// requests no operation, or when the operations need different permissions (the
// manifest then names one in node_tab.permission, or the tab shows to everyone).
func (m Manifest) BridgeNeeds() string {
	need := ""
	for _, o := range Ops {
		if !m.Requests(o.PluginPermission(m.ID)) {
			continue
		}
		switch {
		case need == "":
			need = o.Core
		case need != o.Core:
			return ""
		}
	}
	return need
}
