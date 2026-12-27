package auth

import (
	"sort"
	"strings"
)

// Permission is something a role can allow. The API checks permissions, never
// role names.
type Permission struct {
	ID          string `json:"id"`
	Description string `json:"description"`
}

// The permissions known to the hub. Features add theirs here (restarting
// services, package updates, logs, plugins) together with the endpoints that
// check them.
const (
	PermServersRead   = "servers.read"
	PermServersManage = "servers.manage"
	PermLayoutEdit    = "layout.edit"
	PermUsersManage   = "users.manage"
	PermRolesManage   = "roles.manage"
	PermAuditRead     = "audit.read"
	PermCoreUpdate    = "core.update"
	// PermCoreConfigure: change hub-wide settings and feature switches
	// (#474, #1138). Admin only by default; every change needs step-up.
	PermCoreConfigure = "core.configure"
	// PermInventoryRead: what identifies hardware (serial numbers, WWNs).
	PermInventoryRead = "inventory.read"
	// PermInventoryManage: edit disk lifecycle status (retired, failed),
	// purchase date, price, warranty and notes (#150).
	PermInventoryManage = "inventory.manage"
	// PermInventorySystem: the full inventory of a server (#62): its network
	// with the listening ports, hardware and serial numbers, drivers, local
	// accounts and groups, packages, services and settings. It shows the
	// attack surface of the machine, so it is for administrators: the built-in
	// admin has it, operator and viewer do not (the operator keeps
	// inventory.read for the disks), and a custom role may be given it alone.
	PermInventorySystem = "inventory.system"
	// PermTokensCreate lets a user make, list and revoke their own API tokens;
	// PermTokensManage lists and revokes anyone's (#406).
	PermTokensCreate = "tokens.create"
	PermTokensManage = "tokens.manage"
	// PermPluginsManage: the plugin store. Installing a plugin puts code on the
	// servers, so it is not given to roles by default (admin has everything).
	PermPluginsManage = "plugins.manage"
	// PermBackupCreate: make and download a backup of the hub (#418). A backup
	// holds the CA key and the key that opens the two-factor secrets, so it is
	// not given to roles by default (admin has everything) and needs the proof
	// of the password.
	PermBackupCreate = "backup.create"
	// PermBackupRestore: restore a backup kept on the hub from the dashboard
	// (#651). It replaces every user, key and setting of the hub and restarts
	// it, so it is for administrators: the built-in admin has it, operator and
	// viewer do not, and a custom role may be given it. Every request also
	// needs a recent proof of the password.
	PermBackupRestore = "backup.restore"
	// The alerts (#415, docs/alerts.md): see them and the rules; acknowledge one;
	// change the rules.
	PermAlertsRead        = "alerts.read"
	PermAlertsAcknowledge = "alerts.acknowledge"
	PermAlertsManage      = "alerts.manage"
	// PermSettingsView: the system categories of Settings (Features, Network,
	// Database, Metrics) and the Automations section (#621). They show what the
	// hub reads from its configuration, so they are for administrators; no
	// endpoint sits behind them, the permission decides what the dashboard
	// shows, except for the endpoints that read the system state: GET
	// /api/settings/terminal-http and POST /api/database/check (#884). A viewer
	// and an operator see only Account and Appearance.
	PermSettingsView = "settings.view"
	// PermTerminalOpen: open a shell on a server from the browser (the SSH
	// terminal, docs/node-access.md "Revision of 2026-12-02"). It is a root
	// shell on every server that turned the feature on, so it is for
	// administrators: the built-in admin has it, operator and viewer do not,
	// and a custom role may be given it. Every session also needs a recent
	// proof of the password.
	PermTerminalOpen = "terminal.open"
	// PermServersPower: restart or shut down a server from the node window
	// (#705). It takes a machine away, and a shut down one cannot be switched on
	// again from Regulus, so it is for administrators: the built-in admin has it,
	// operator and viewer do not, and a custom role may be given it. Every
	// request also needs a recent proof of the password.
	PermServersPower = "servers.power"
	// PermServersForget: forget a revoked server (#652, #1203). It permanently
	// deletes the server's record, metrics, alerts and inventory while keeping
	// detached disk history, so it is for administrators: the built-in admin has
	// it, operator and viewer do not, and a custom role may be given it. Every
	// request also needs a recent proof of the password.
	PermServersForget = "servers.forget"
	// PermAppsManage: the Apps page (#737 to #740). Installing Docker and
	// running an app (or a Compose file of one's own) puts software on the hub's
	// machine and runs it, so it is for administrators: the built-in admin has
	// it, operator and viewer do not, and a custom role may be given it. Every
	// change also needs a recent proof of the password.
	PermAppsManage = "apps.manage"
	// PermStorageMigrate: move the hub's data to the other database backend
	// (#124). It puts the hub in maintenance and prepares a change of the
	// database the whole hub runs on, so it is for administrators: the
	// built-in admin has it, operator and viewer do not. Starting a move and
	// preparing the switch also need a recent proof of the password.
	PermStorageMigrate = "storage.migrate"
	// PermAutomationsRead and PermAutomationsManage govern automation definitions (#1167).
	PermAutomationsRead   = "automations.read"
	PermAutomationsManage = "automations.manage"
	// PermHubFailover executes out-of-band failover and status commands (#1151).
	PermHubFailover = "hub.failover"
	// PermHubPromote approves or cancels hub promotion requests and demotes hubs (#105).
	PermHubPromote = "hub.promote"
)

var catalogue = []Permission{
	{PermServersRead, "See the servers, their state and their metrics"},
	{PermServersManage, "Add, rename and revoke servers"},
	{PermLayoutEdit, "Customize and save their own dashboard layout"},
	{PermUsersManage, "Manage accounts: create, disable, delete, reset passwords and two-factor, and the two-factor policy"},
	{PermRolesManage, "Create, change and delete roles"},
	{PermAuditRead, "Read the audit log"},
	{PermInventoryRead, "See the hardware inventory: the disks of the servers with their serial numbers, and where a disk moved"},
	{PermInventoryManage, "Edit disk lifecycle status (retired, failed), purchase date, price, warranty and notes"},
	{PermInventorySystem, "See the full inventory of a server: network and listening ports, hardware, drivers, local accounts and groups, packages, services and settings; and ask for a new one"},
	{PermTokensCreate, "Make, list and revoke their own API tokens"},
	{PermTokensManage, "List and revoke anybody's API tokens, and make tokens that never expire"},
	{PermPluginsManage, "See the plugin store, and install, update and remove plugins"},
	{PermBackupCreate, "Make and download an encrypted backup of the hub: its database, its keys and its certificate authority"},
	{PermBackupRestore, "Restore a backup kept on the hub from the dashboard: it replaces the hub's data and restarts it"},
	{PermAlertsRead, "See the alerts and the rules that raise them"},
	{PermAlertsAcknowledge, "Acknowledge an alert: say that someone has seen it"},
	{PermAlertsManage, "Change the alert rules: what raises an alert, from which level and for how long"},
	{PermSettingsView, "See the system settings of the hub: features, network, database and metrics"},
	{PermTerminalOpen, "Open a terminal on a server from the browser, on the servers that turned SSH access on"},
	{PermServersPower, "Restart or shut down a server from its node window"},
	{PermServersForget, "Forget a revoked server: delete its record, metrics, alerts and inventory while keeping detached disk history"},
	{PermAppsManage, "See the apps, install Docker, add an app from a Compose file, and start, stop and remove apps on the hub's machine"},
	{PermStorageMigrate, "Move the hub's data between SQLite and PostgreSQL: check a target, copy and verify, and prepare the switch"},
	{PermCoreUpdate, "See the updates of Regulus, check for them, download them and choose the update mode and channel"},
	{PermCoreConfigure, "Change hub-wide settings and feature switches"},
	{PermAutomationsRead, "See automation definitions and their run plan"},
	{PermAutomationsManage, "Create, edit and delete automation drafts"},
	{PermHubFailover, "Execute out-of-band failover and status commands"},
	{PermHubPromote, "Approve or cancel hub promotion requests and demote hubs (not available yet)"},
}

// Permissions returns every permission the hub knows, in a stable order.
func Permissions() []Permission {
	return append([]Permission(nil), catalogue...)
}

func validPermission(id string) bool {
	for _, p := range catalogue {
		if p.ID == id {
			return true
		}
	}
	return false
}

// The built-in roles. They live in the code, not in the database, so a new
// version can give them the permissions of its new features, and nobody can
// edit them by mistake; custom roles cover the variations.
const (
	RoleAdmin    Role = "admin"
	RoleOperator Role = "operator"
	RoleViewer   Role = "viewer"
)

type builtinRole struct {
	name        Role
	description string
	// all means every permission, including those added later.
	all   bool
	perms []string
}

var builtinRoles = []builtinRole{
	{name: RoleAdmin, description: "Everything, including accounts and roles", all: true},
	{name: RoleOperator, description: "Works with the servers; does not manage accounts", perms: []string{PermServersRead, PermServersManage, PermLayoutEdit, PermInventoryRead, PermAlertsRead, PermAlertsAcknowledge}},
	{name: RoleViewer, description: "Read only", perms: []string{PermServersRead, PermLayoutEdit, PermAlertsRead}},
}

func builtin(name Role) (builtinRole, bool) {
	for _, b := range builtinRoles {
		if strings.EqualFold(string(b.name), string(name)) {
			return b, true
		}
	}
	return builtinRole{}, false
}

// permSet is the permissions of a role.
type permSet struct {
	all bool
	ids map[string]bool
}

func newPermSet(ids []string) permSet {
	p := permSet{ids: map[string]bool{}}
	for _, id := range ids {
		if validPermission(id) {
			p.ids[id] = true
		}
	}
	return p
}

func (p permSet) has(id string) bool { return p.all || p.ids[id] }

// covers reports whether p allows everything o allows.
func (p permSet) covers(o permSet) bool {
	if p.all {
		return true
	}
	if o.all {
		return false
	}
	for id := range o.ids {
		if !p.ids[id] {
			return false
		}
	}
	return true
}

// list returns the permission ids, sorted; a role with everything lists every
// permission there is.
func (p permSet) list() []string {
	var out []string
	if p.all {
		for _, c := range catalogue {
			out = append(out, c.ID)
		}
	} else {
		for id := range p.ids {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	if out == nil {
		out = []string{}
	}
	return out
}

// Can reports whether the user has the permission. Users from Authenticate
// carry their permissions.
func (u User) Can(permission string) bool {
	for _, p := range u.Permissions {
		if p == permission {
			return true
		}
	}
	return false
}
